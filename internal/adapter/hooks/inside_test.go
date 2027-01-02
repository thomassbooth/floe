package hooks

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// program writes a stand-in for an agent that prints its arguments, and its help.
func program(t *testing.T, name, help string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	writeScript(t, path, `if [ "$1" = --help ]; then echo "`+help+`"; exit; fi; printf '<%s>' "$@"`)
	return path
}

func TestAnAgentGetsWhatItNeedsInASandbox(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, help, args string
		// mac is what it gets where a sandbox cannot be in another and shares ports.
		mac, linux string
	}{
		{"codex", "--no-daemon  Run without", "", "--no-daemon --sandbox danger-full-access", "--no-daemon"},
		{"codex", "--no-daemon  Run without", "resume x", "--no-daemon --sandbox danger-full-access resume x", "--no-daemon resume x"},
		{"codex", "an older one", "resume x", "--sandbox danger-full-access resume x", "resume x"},
		{"codex", "--no-daemon", "--no-daemon -s=read-only", "--no-daemon -s=read-only", "--no-daemon -s=read-only"},
		{"codex", "--no-daemon", "--remote ws://x --yolo", "--remote ws://x --yolo", "--remote ws://x --yolo"},
		{"codex", "--no-daemon", "-- --sandbox", "--no-daemon --sandbox danger-full-access -- --sandbox", "--no-daemon -- --sandbox"},
		{"cursor-agent", "", "-p hi", "--sandbox disabled -p hi", "-p hi"},
		{"cursor-agent", "", "--sandbox enabled", "--sandbox enabled", "--sandbox enabled"},
		{"opencode", "--standalone  Run with a private server", "--continue", "--standalone --continue", "--continue"},
		{"opencode", "version 1", "--continue", "--continue", "--continue"},
		{"opencode", "--standalone", "--server http://x", "--server http://x", "--server http://x"},
		{"claude", "", "--model opus", "--model opus", "--model opus"},
		{"make", "", "codex", "codex", "codex"},
	} {
		want := c.linux
		if noNesting {
			want = c.mac
		}
		path := program(t, c.name, c.help)
		given := append([]string{path}, strings.Fields(c.args)...)
		before := slices.Clone(given)
		command := InsideSandbox(given)
		if !slices.Equal(given, before) {
			t.Errorf("%s %s was changed in place", c.name, c.args)
		}
		out, err := exec.Command(command[0], command[1:]...).CombinedOutput()
		if want = "<" + strings.Join(strings.Fields(want), "><") + ">"; err != nil || string(out) != want {
			t.Errorf("%s %s gets %s, %v; want %s", c.name, c.args, out, err, want)
		}
	}
	if got := InsideSandbox(nil); len(got) != 0 {
		t.Errorf("no command becomes %q", got)
	}
}

// Who asks for a command can be in a sandbox, and this is called outside of it.
func TestFittingACommandRunsNothing(t *testing.T) {
	t.Parallel()
	for _, h := range harnesses {
		if h.Inside == nil {
			continue
		}
		dir := t.TempDir()
		path := filepath.Join(dir, h.Name)
		if h.Name == "cursor" {
			path = filepath.Join(dir, "cursor-agent")
		}
		writeScript(t, path, "touch "+filepath.Join(dir, "ran"))
		InsideSandbox([]string{path})
		if _, err := os.Stat(filepath.Join(dir, "ran")); err == nil {
			t.Errorf("%s was run outside of the sandbox", h.Name)
		}
	}
}
