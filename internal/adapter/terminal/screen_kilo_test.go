package terminal

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

const kiloPrompt = openCodePrompt + `
   ~/project                                                tab agents  ctrl+p commands
`

func TestKiloScreen(t *testing.T) {
	checkScreens(t, harness.Kilo, openCodeAsking)
	checkScreens(t, harness.Kilo, []screenCase{
		{name: "suggests what to do next", want: domain.AgentBlocked, screen: `
  ┃  Review the changes before you commit?
  ┃
  ┃  1. Start review
  ┃     Look at the uncommitted changes
  ┃
  ┃  ↑↓ select  enter choose  esc dismiss
`},
		{name: "needs someone, by its title", title: "⚠ Kilo CLI | Fix the login", want: domain.AgentBlocked, screen: kiloPrompt},
		{name: "works, by its title", title: "💭 Kilo CLI | Fix the login", want: domain.AgentWorking, screen: kiloPrompt},
		{name: "a subagent works", want: domain.AgentWorking, screen: `
  ┃  Explore (1 of 2)  12.3K (6%)          Interrupt esc  Parent up  Prev left  Next right
`},
		{name: "a subagent is done", want: domain.AgentNone, screen: `
  ┃  Explore (1 of 2)  12.3K (6%)                         Parent up  Prev left  Next right
`},
		{name: "has no network", title: "⚠ Kilo CLI | Fix the login", want: domain.AgentWorking, screen: `
  ┃  Network disconnected
  ┃
  ┃  fetch failed
  ┃
  ┃  Waiting for network...
  ┃
  ┃  Press Esc to stop this turn.
`},
		{name: "has its network back", want: domain.AgentWorking, screen: `
  ┃  Network reconnected
  ┃
  ┃  Connection restored. Retrying in 3s.
  ┃
  ┃  Press Enter to resume now.
  ┃
  ┃  Press Esc to stop.
`},
		{name: "at its prompt", title: "Kilo CLI | Fix the login", want: domain.AgentNone, screen: kiloPrompt},
		{name: "done, by its title", title: "✓ Kilo CLI | Fix the login", want: domain.AgentNone, screen: kiloPrompt},
		{name: "a menu is open", want: domain.AgentNone, screen: `
           Select model                                          esc

           Search

           Recent
           Claude Sonnet  Kilo Gateway

           Connect provider ctrl+a  Favorite ctrl+f
`},
		{name: "an answer with a question", want: domain.AgentNone, screen: `
     Permission required for the bucket. Do you want to go on?

     1. Yes
     2. No
` + kiloPrompt},
	})
}
