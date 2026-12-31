package terminal

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/domain"
)

func TestCloseEndsAllButWhatDetachedItself(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	runs := func(name string) int {
		raw, _ := os.ReadFile(filepath.Join(dir, name))
		pid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
		return pid
	}
	// The first ends only when it is killed, and the second leaves the session but not its
	// parent. The last does what a daemon does: its parent ends too.
	const perl = `perl -MPOSIX -e '%s; open F, ">", "%s"; print F $$; close F; sleep 1 while 1' > /dev/null 2>&1 &`
	var script strings.Builder
	for name, does := range map[string]string{
		"deaf":     `$SIG{HUP} = $SIG{TERM} = "IGNORE"`,
		"apart":    `$SIG{HUP} = "IGNORE"; if (fork) { wait; exit } setsid`,
		"detached": `$SIG{HUP} = "IGNORE"; exit if fork; setsid`,
	} {
		fmt.Fprintf(&script, perl+"\n", does, filepath.Join(dir, name))
	}
	h := NewHost(Options{Shell: "/bin/sh"})
	h.Spawn(1, domain.Size{W: 80, H: 10}, "", 0, domain.Program{Args: []string{"/bin/sh", "-c", script.String() + "wait"}})
	eventually(t, "all three to run", func() bool { return runs("deaf") != 0 && runs("apart") != 0 && runs("detached") != 0 })
	t.Cleanup(func() {
		for _, name := range []string{"deaf", "apart", "detached"} {
			_ = syscall.Kill(runs(name), syscall.SIGKILL)
		}
	})

	h.Close()
	for name, want := range map[string]bool{"deaf": false, "apart": false, "detached": true} {
		if _, got := process.Of(runs(name)); got != want {
			t.Errorf("%s: runs is %v, want %v", name, got, want)
		}
	}
}
