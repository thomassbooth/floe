package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

func TestAmpScreen(t *testing.T) {
	checkScreens(t, harness.Amp, []screenCase{
		{name: "amp waits for approval", want: domain.AgentBlocked, screen: `
  Run this command?
  $ npm publish
  Approve   Allow all for this session   Deny with feedback
`},
		{name: "amp working", want: domain.AgentWorking, screen: `
╰ smart  thinking ─────────────────────────────────────────────
`},
	})
}
