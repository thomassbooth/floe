package terminal

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

func TestOpenCodeScreen(t *testing.T) {
	checkScreens(t, harness.OpenCode, []screenCase{
		{name: "opencode asks for permission", want: domain.AgentBlocked, screen: `
△ Permission required
  $ rm -rf dist

  Allow once   Allow always   Reject
`},
		{name: "opencode working", want: domain.AgentWorking, screen: `
  ┃  Build  claude-sonnet                                   esc interrupt
`},
	})
}
