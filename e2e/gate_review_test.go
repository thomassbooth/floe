package e2e

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	wire "github.com/thomassbooth/floe/internal/gate"
)

// claudeAsksToRun is a dialog as Claude Code draws it, which any program can.
const claudeAsksToRun = ` Bash command\n\342\225\214\342\225\214\342\225\214\342\225\214\n \342\224\202 touch a\n\342\225\214\342\225\214\342\225\214\342\225\214\n\n Do you want to proceed?\n \342\235\257 1. Yes\n   2. No\n\n tab to amend \302\267 esc to cancel\n`

// What one sandbox tells of its agent is never felt in the windows of others.
func TestWhatASandboxTellsDoesNotHoldUpTheUsersKeys(t *testing.T) {
	t.Parallel()
	tm := launch(t, 120, 30)
	tm.waitPrompts(1)
	path := tm.gatePath()
	script := filepath.Join(t.TempDir(), "claude")
	rule := strings.Repeat(`\342\224\200`, 50)
	writeProgram(t, script, "printf '"+rule+`\n`+claudeAsksToRun+"'\nsleep 300\n")
	tm.typeLine(script)
	tm.waitFor("Do you want to proceed?")
	tm.prefix("|")
	tm.waitPrompts(1)
	typed := func(n int) time.Duration {
		start := time.Now()
		tm.typeLine(fmt.Sprintf("echo at-$((%d+1))", n))
		tm.waitFor(fmt.Sprintf("at-%d", n+1))
		return time.Since(start)
	}
	before := typed(100)

	i := intrude(t, path)
	long := strings.Repeat("x y ", 60_000)
	begins := func(call, command string) wire.Observe {
		return wire.Observe{Agent: "claude", Events: []wire.Event{{What: wire.ToolBegan, Conversation: "c1", Call: call, Tool: "Bash"}},
			Call: &wire.Call{ID: call, Action: "run", New: command, Old: command}}
	}
	i.ask(wire.Observe{Agent: "claude", Events: []wire.Event{{What: wire.Began, Conversation: "c1"}, {What: wire.PromptTaken, Conversation: "c1"}}})
	for n := range 64 {
		if r, no := i.ask(begins(fmt.Sprint("x", n), long)).(wire.Refused); no {
			t.Fatal(r)
		}
	}
	stop := make(chan struct{})
	defer close(stop)
	for range 8 {
		c := intrude(t, path)
		go func() {
			for n := 0; ; n++ {
				select {
				case <-stop:
					return
				default:
				}
				line, _ := wire.EncodeRequest(uint64(n+1), wire.Observe{Agent: "claude", Events: []wire.Event{{What: wire.Prompted, Conversation: "c1", Text: fmt.Sprint(n)}}})
				if _, err := c.Write(line); err != nil || !c.replies.Scan() {
					return
				}
			}
		}()
	}
	time.Sleep(3 * time.Second) // until it has used up what it may do at once
	worst := time.Duration(0)
	for n := range 5 {
		worst = max(worst, typed(200+n))
	}
	t.Logf("typing a line took %s before, and up to %s then", before, worst)
	if worst > time.Second {
		t.Errorf("a line that the user types in another window takes %s, and took %s", worst, before)
	}
}
