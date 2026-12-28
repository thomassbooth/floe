package hooks

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/observed"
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
			o.Who.Process, o.Who.Window = observed.Process{PID: 1, Started: 1}, "w1"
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
	t.Parallel()
	for _, tt := range []struct {
		args  []string
		named string
		want  bool
	}{
		{[]string{"claude"}, "", false},
		{[]string{"/opt/homebrew/bin/claude", "-p", "ask grok"}, "", false},
		{[]string{"node", "/usr/lib/node_modules/@anthropic-ai/claude-code/cli.js"}, "", false},
		{[]string{"/Users/me/.grok/bin/grok", "-c"}, "", true},
		{[]string{"devin"}, "", true},
		{[]string{"node", "/usr/local/bin/letta"}, "", true},
		{[]string{"node", "--no-warnings", "/usr/local/bin/letta", "-p", "x"}, "", true},
		{[]string{"/usr/bin/python3.12", "-u", "/home/me/.local/bin/aider"}, "", true},
		{[]string{"node", "--no-warnings", "/usr/lib/node_modules/@anthropic-ai/claude-code/cli.js"}, "", false},
		{[]string{"node", "--no-warnings", "server.js", "letta"}, "", false},
		{[]string{"node", "--no-warnings"}, "", false},
		{[]string{"node", "--input-type=commonjs", "--eval", "letta"}, "", false},
		{[]string{"something", "--model", "grok"}, "", false},
		// A wrapper says what it runs, and what an agent runs inherits that.
		{[]string{"bash", "my-wrapper"}, "grok", true},
		{[]string{"bash", "my-wrapper"}, "claude", false},
		{[]string{"bash", "my-wrapper"}, "my own name for it", false},
		{[]string{"claude"}, "grok", false},
		{nil, "grok", true},
		{[]string{"zsh", "-c", "grok"}, "", false},
		{[]string{"something"}, "", false},
		{nil, "", false},
	} {
		if got := RunByAnother("claude", tt.args, tt.named); got != tt.want {
			t.Errorf("%q, named %q: %v", tt.args, tt.named, got)
		}
	}
}

func TestAHookIsRunByTheAgentAboveItsShell(t *testing.T) {
	t.Parallel()
	shell, helper, qwenItself, outer := observed.Process{PID: 5}, observed.Process{PID: 4}, observed.Process{PID: 3}, observed.Process{PID: 2}
	args := func(pid int) []string {
		if pid == helper.PID {
			// Qwen Code has a process of its own see a StopFailure hook to its end.
			return []string{"node", "--input-type=commonjs", "--eval", "x", "sh"}
		}
		return []string{"qwen"}
	}
	claude, _ := HarnessNamed("claude")
	for _, tt := range []struct {
		h           Harness
		above, want []observed.Process
	}{
		{claude, nil, nil},
		{claude, []observed.Process{shell}, nil},
		{claude, []observed.Process{shell, qwenItself, outer}, []observed.Process{qwenItself, outer}},
		{claude, []observed.Process{shell, helper, qwenItself}, []observed.Process{helper, qwenItself}},
		{qwen, []observed.Process{shell, qwenItself, outer}, []observed.Process{qwenItself, outer}},
		{qwen, []observed.Process{shell, helper, qwenItself, outer}, []observed.Process{qwenItself, outer}},
		{Harness{}, []observed.Process{shell, outer}, []observed.Process{outer}},
	} {
		if got := tt.h.AgentOf(tt.above, args); !slices.Equal(got, tt.want) {
			t.Errorf("%s below %v: %v, want %v", tt.h.Name, tt.above, got, tt.want)
		}
	}
}

func TestReportCommandIsLikeClaudes(t *testing.T) {
	t.Parallel()
	handler := object()
	handler.set("command", &node{scalar: reportCommand("grok")})
	if command, ok := isOurs(handler); !ok || command != `[ -z "$FLOE_PANE" ] || "${FLOE_BIN:-floe}" agent report --hook --kind grok 2>/dev/null || true` {
		t.Errorf("%q, %v", command, ok)
	}
}
