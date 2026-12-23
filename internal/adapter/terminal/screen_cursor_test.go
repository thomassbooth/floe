package terminal

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

func TestCursorScreen(t *testing.T) {
	checkScreens(t, harness.Cursor, []screenCase{
		{name: "cursor asks to run a command", want: domain.AgentBlocked, screen: `
  Waiting for approval...
  Run this command?
  $ make deploy
   → Run (once) (y)
     Skip (esc or n)
`},
		{name: "cursor working", want: domain.AgentWorking, screen: `
  ⬢ Generating  ctrl+c to stop
`},
	})
}
