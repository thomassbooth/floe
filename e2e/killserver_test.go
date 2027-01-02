package e2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/thomassbooth/floe/internal/adapter/process"
)

// A server that takes a hangup for "read your settings again", as nginx does, or that was
// started with nohup would keep its port, and no window would show it any more.
func TestKillServerEndsProgramsThatIgnoreAHangup(t *testing.T) {
	t.Parallel()
	const deaf = `trap "" HUP; echo $$ > PID; while :; do sleep 0.1; done`
	for name, line := range map[string]string{
		"in front":             `sh -c 'DEAF'`,
		"in the background":    `nohup sh -c 'DEAF' > /dev/null 2>&1 &`,
		"in the shell's place": `exec sh -c 'DEAF'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			file := filepath.Join(t.TempDir(), "pid")
			tm := launch(t, 100, 30)
			tm.waitPrompts(1)
			tm.typeLine(strings.ReplaceAll(strings.ReplaceAll(line, "DEAF", deaf), "PID", file))
			pid := 0
			tm.waitUntil("the program to run", func(string) bool {
				raw, _ := os.ReadFile(file)
				pid, _ = strconv.Atoi(strings.TrimSpace(string(raw)))
				return pid != 0
			})
			t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
			tm.killServer()
			// The system can take a while to clear away one that has ended, which answers a
			// signal until then. By the time the command returns it may not run any more.
			if _, runs := process.Of(pid); runs {
				t.Error("it still runs after floe kill-server")
			}
		})
	}
}
