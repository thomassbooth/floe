package hooks

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/lifecycle"
)

// happened is one run of a hook, and what floe then shows if that changes.
type happened struct{ input, shows string }

// follow feeds what an agent gives its hooks, a second apart, through a real
// lifecycle.
func follow(t *testing.T, read func([]byte) (Report, error), life []happened) {
	t.Helper()
	l := lifecycle.New()
	at := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	want := ""
	for i, h := range life {
		at = at.Add(time.Second)
		r, err := read([]byte(h.input))
		if err != nil {
			t.Fatalf("%d: %s: %v", i, h.input, err)
		}
		for _, o := range r.Observations {
			o.At = at
			o.Who.Process, o.Who.Window = lifecycle.Process{PID: 1, Started: 1}, "w1"
			if _, err := l.Observe(o); err != nil && !errors.Is(err, lifecycle.ErrLate) {
				t.Fatalf("%d: %#v: %v", i, o, err)
			}
		}
		if h.shows != "" {
			want = h.shows
		}
		if got := shows(l); got != want {
			t.Fatalf("%d: after %s\nit shows %q, want %q", i, h.input, got, want)
		}
	}
}

// comesAndGoes installs hooks into a file with these contents and takes them
// out again, which must leave it as it was.
func comesAndGoes(t *testing.T, h Harness, before string) (installed string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sub", "settings")
	if before != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if st, err := h.Status(path); err != nil || !st.None() || st.Current() {
		t.Fatalf("status before: %+v, %v", st, err)
	}
	ch, err := h.Install(path)
	if err != nil || !ch.Changed || (ch.Backup != "") != (before != "") {
		t.Fatalf("install: %+v, %v", ch, err)
	}
	if ch.Backup != "" {
		if kept, _ := os.ReadFile(ch.Backup); string(kept) != before {
			t.Errorf("the backup has %q", kept)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := h.Status(path); err != nil || !st.Current() || st.None() {
		t.Errorf("status after: %+v, %v", st, err)
	}
	if ch, err := h.Install(path); err != nil || ch.Changed {
		t.Errorf("a second install: %+v, %v", ch, err)
	}
	if ch, err := h.Uninstall(path); err != nil || !ch.Changed || ch.Removed == 0 {
		t.Errorf("uninstall: %+v, %v", ch, err)
	}
	if left, _ := os.ReadFile(path); before != "" && string(left) != before {
		t.Errorf("uninstall left\n%s\nwant\n%s", left, before)
	}
	return string(data)
}

func TestAHookRunByAnotherHarnessIsKnown(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want bool
	}{
		{[]string{"claude"}, false},
		{[]string{"/opt/homebrew/bin/claude", "-p", "ask grok"}, false},
		{[]string{"node", "/usr/lib/node_modules/@anthropic-ai/claude-code/cli.js"}, false},
		{[]string{"/Users/me/.grok/bin/grok", "-c"}, true},
		{[]string{"devin"}, true},
		{[]string{"node", "/usr/local/bin/letta"}, true},
		{[]string{"zsh", "-c", "grok"}, false},
		{[]string{"something"}, false},
		{nil, false},
	} {
		if got := RunByAnother("claude", tt.args); got != tt.want {
			t.Errorf("%q: %v", tt.args, got)
		}
	}
}

func TestReportCommandIsLikeClaudes(t *testing.T) {
	handler := object()
	handler.set("command", &node{scalar: reportCommand("grok")})
	if command, ok := isOurs(handler); !ok || command != `[ -z "$FLOE_PANE" ] || "${FLOE_BIN:-floe}" agent report --hook --kind grok 2>/dev/null || true` {
		t.Errorf("%q, %v", command, ok)
	}
}
