package hooks

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/observed"
)

// follows feeds hooks to a lifecycle a second apart, as if one process ran them,
// and returns what shows after each that changes it.
func follows(t *testing.T, h Harness, hooks ...string) []string {
	t.Helper()
	l := lifecycle.New()
	at := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	var out []string
	last := ""
	for _, in := range hooks {
		r, err := h.Read([]byte(in))
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		at = at.Add(time.Second)
		for i, o := range r.Observations {
			if o.Who.Harness != h.Name {
				t.Errorf("%s: it is of %q", in, o.Who.Harness)
			}
			o.At = at.Add(time.Duration(i))
			o.Who.Process, o.Who.Window = observed.Process{PID: 1, Started: 1}, "w1"
			if _, err := l.Observe(o); err != nil && !errors.Is(err, lifecycle.ErrLate) {
				t.Errorf("%s: %#v: %v", in, o, err)
			}
		}
		if now := shows(l); now != last {
			out = append(out, now)
			last = now
		}
	}
	return out
}

func wantFollows(t *testing.T, h Harness, hooks []string, want ...string) {
	t.Helper()
	if got := follows(t, h, hooks...); !slices.Equal(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}

// saysNothing checks hooks that must not be taken for more than they are.
func saysNothing(t *testing.T, h Harness, hooks ...string) {
	t.Helper()
	for _, in := range hooks {
		if r, err := h.Read([]byte(in)); err != nil || len(r.Observations) > 0 {
			t.Errorf("%s says %+v, %v", in, r.Observations, err)
		}
	}
}

// checkQuiet runs a hook's command with a floe that fails and talks, in a window
// and outside one.
func checkQuiet(t *testing.T, command, wantArgs string) {
	t.Helper()
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")
	writeScript(t, filepath.Join(dir, "floe"), "echo \"$@\" >>"+ran+"\necho loud; echo loud >&2; exit 3")
	for _, c := range []struct {
		name string
		env  []string
		want string
	}{
		{"outside", nil, ""},
		{"no floe to be found", []string{"FLOE_PANE=1", "FLOE_BIN=" + filepath.Join(dir, "gone")}, ""},
		{"in a window", []string{"FLOE_PANE=1", "FLOE_BIN=" + filepath.Join(dir, "floe")}, wantArgs + "\n"},
	} {
		cmd := exec.Command("/bin/sh", "-c", command)
		cmd.Env = append([]string{"PATH=/bin:/usr/bin"}, c.env...)
		cmd.Stdin = strings.NewReader("{}")
		if out, err := cmd.CombinedOutput(); err != nil || len(out) > 0 {
			t.Errorf("%s: it printed %q, %v", c.name, out, err)
		}
		if got, _ := os.ReadFile(ran); string(got) != c.want {
			t.Errorf("%s: floe ran with %q, want %q", c.name, got, c.want)
		}
	}
}

// checkHookFile installs hooks in what the user may have, updates and removes
// them. Have holds a hook of the user's for an event that floe listens to too.
func checkHookFile(t *testing.T, h Harness, f hookFile, have, event string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "hooks.json")
	if ch, err := h.Install(path); err != nil || !ch.Changed || ch.Backup != "" {
		t.Fatalf("install in no file: %+v, %v", ch, err)
	}
	if st, err := h.Status(path); err != nil || !st.Current() || !slices.Equal(st.Installed, f.events) {
		t.Errorf("status: %+v, %v", st, err)
	}
	for _, event := range f.events {
		_, hooks, err := parseSettings(read(t, path))
		if err != nil {
			t.Fatal(err)
		}
		if got := f.ours(mustGet(hooks, event)); !slices.Equal(got, []string{f.commandFor(event)}) {
			t.Errorf("%s runs %q", event, got)
		}
	}

	write := func(text string) {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(have)
	ch, err := h.Install(path)
	if err != nil || !ch.Changed || string(read(t, ch.Backup)) != have {
		t.Fatalf("install: %+v, %v", ch, err)
	}
	installed := string(read(t, path))
	if ch, err := h.Install(path); err != nil || ch.Changed {
		t.Errorf("a second install: %+v, %v", ch, err)
	}

	old := strings.Replace(installed, ">/dev/null 2>&1", "", 1)
	write(old)
	if st, err := h.Status(path); err != nil || st.Current() || st.Stale != 1 {
		t.Errorf("status of an older hook: %+v, %v", st, err)
	}
	if _, err := h.Install(path); err != nil || string(read(t, path)) != installed {
		t.Errorf("an update gave %v\n%s", err, read(t, path))
	}

	if ch, err := h.Uninstall(path); err != nil || ch.Removed != len(f.events) || string(read(t, path)) != have {
		t.Errorf("uninstall: %+v, %v, left\n%s\nwant\n%s", ch, err, read(t, path), have)
	}
	if ch, err := h.Uninstall(path); err != nil || ch.Changed {
		t.Errorf("a second uninstall: %+v, %v", ch, err)
	}

	for _, broken := range []string{`{"hooks": `, `[]`, `{"hooks": []}`, `{"hooks": {"` + event + `": 1}}`} {
		write(broken)
		if _, err := h.Install(path); err == nil || string(read(t, path)) != broken {
			t.Errorf("%s: %v, left\n%s", broken, err, read(t, path))
		}
	}
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func writeScript(t *testing.T, path, script string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}
