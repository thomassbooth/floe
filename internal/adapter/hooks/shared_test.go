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
			o.Who.Process, o.Who.Window = lifecycle.Process{PID: 1, Started: 1}, "w1"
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
	if err := os.WriteFile(filepath.Join(dir, "floe"), []byte("#!/bin/sh\necho \"$@\" >>"+ran+"\necho loud; echo loud >&2; exit 3\n"), 0o755); err != nil {
		t.Fatal(err)
	}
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
