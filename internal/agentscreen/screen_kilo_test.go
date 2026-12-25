package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

const kiloPrompt = openCodePrompt + `
   ~/project                                                tab agents  ctrl+p commands
`

// kiloCaptured are screens of Kilo Code 7.11.3, as it was run.
var kiloCaptured = []screenCase{
	{name: "asks more than fits", want: domain.AgentBlocked, screen: `
  ┃
  ┃  Which of these layouts reads best to you when a question is long
  ┃  enough that it has to wrap over several rows of a narrow window?
  ┃
  ┃  1. Option 1 with a fairly long label that wraps
  ┃     Description 1 which also goes on for quite a while so that it needs
  ┃     more than one row
  ┃  2. Option 2 with a fairly long label that wraps
  ┃     Description 2 which also goes on for quite a while so that it needs
  ┃     more than one row
  ┃  3. Option 3 with a fairly long label that wraps
  ┃     Description 3 which also goes on for quite a while so that it needs
  ┃     more than one row
  ┃  4. Option 4 with a fairly long label that wraps
  ┃     Description 4 which also goes on for quite a while so that it needs
  ┃     more than one row
  ┃  5. Option 5 with a fairly long label that wraps
  ┃     Description 5 which also goes on for quite a while so that it needs
  ┃     more than one row
  ┃  6. Option 6 with a fairly long label that wraps
  ┃     Description 6 which also goes on for quite a while so that it needs
  ┃     more than one row
  ┃  7. Option 7 with a fairly long label that wraps
`},
	{name: "asks more than fits a narrow window", want: domain.AgentBlocked, screen: `
  ┃
  ┃  Which of these layouts reads best to you
  ┃  when a question is long enough that it
  ┃  has to wrap over several rows of a
  ┃  narrow window?
  ┃
  ┃  1. Option 1 with a fairly long label that
  ┃     wraps
  ┃     Description 1 which also goes on for
  ┃     quite a while so that it needs more
  ┃     than one row
  ┃  2. Option 2 with a fairly long label that
  ┃     wraps
  ┃     Description 2 which also goes on for
  ┃     quite a while so that it needs more
`},
	{name: "asks several questions in a narrow window", want: domain.AgentBlocked, screen: `
  ┃
  ┃   Database   Caches   Confirm
  ┃
  ┃  Which database should the service use?
  ┃
  ┃  1. Postgres
  ┃     What the rest of the stack uses
  ┃  2. SQLite
  ┃     A single file
  ┃  3. Type your own answer
  ┃
  ┃  ⇆ tab ↑↓ select enter confirm esc
  ┃                                dismiss
  ┃
`},
	{name: "asks for some of several in a narrow window", want: domain.AgentBlocked, screen: `
  ┃
  ┃   Caches   Confirm
  ┃
  ┃  Which caches do you want? (select all
  ┃  that apply)
  ┃
  ┃  1. [ ] Redis
  ┃     In memory
  ┃  2. [ ] Valkey
  ┃     A fork of Redis
  ┃  3. [ ] None
  ┃     No cache at all
  ┃  4. [ ] Type your own answer
  ┃
  ┃  ⇆ tab ↑↓ select enter toggle esc dismiss
`},
	{name: "asks for permission in a short window", want: domain.AgentBlocked, screen: `
  ┃
  ┃  △ Permission required
  ┃    # Say hi
  ┃
  ┃  $ printf '%s\n' 'step number 1 of the
  ┃  command' 'step number 2 of the command'
  ┃  'step number 3 of the command' 'step
  ┃  number 4 of the command' 'step number 5
  ┃  of the command' 'step number 6 of the
  ┃
  ┃
  ┃   Allow once   Allow always   Reject
  ┃
  ┃  ctrl+f fullscreen  ⇆ select  enter confirm
  ┃
`},
	{name: "asks to allow always, as captured", want: domain.AgentBlocked, screen: `
  ┃
  ┃  S:short
  ┃

     $ echo hi

     ▣  Code · Fake





  ┃
  ┃  △ Always allow
  ┃
  ┃  This will allow the following patterns permanently
  ┃
  ┃  - echo *
  ┃
  ┃
  ┃   Confirm   Cancel                              ⇆ select  enter confirm
  ┃
`},
	{name: "asks why not, as captured", want: domain.AgentBlocked, screen: `
  ┃
  ┃  S:short
  ┃

     $ echo hi

     ▣  Code · Fake







  ┃
  ┃  △ Reject permission
  ┃
  ┃  Tell Kilo what to do differently
  ┃
  ┃
  ┃                                               enter confirm  esc cancel
  ┃
`},
	{name: "shows the answers to check, as captured", want: domain.AgentBlocked, screen: `
  ┃
  ┃  S:qs
  ┃

     → 2 questions

     ▣  Code · Fake




  ┃
  ┃   Database   Caches   Confirm
  ┃
  ┃  Review
  ┃
  ┃  Database: Postgres
  ┃
  ┃  Caches: Redis, None
  ┃
  ┃  ⇆ tab  enter submit  esc dismiss
  ┃
`},
	{name: "is done", want: domain.AgentNone, screen: `
  ┃
  ┃  S:qs
  ┃

     → 2 answered

     done qs

     ▣  Code · Fake · 2.4s







  ┃
  ┃
  ┃
  ┃  Code  · Fake Fake
  ╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
                                                      10 (0%)  ctrl+p commands
`},
}

func TestKiloScreen(t *testing.T) {
	checkScreens(t, harness.Kilo, openCodeAsking)
	checkScreens(t, harness.Kilo, kiloCaptured)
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
		{name: "its prompt has a list", want: domain.AgentNone, screen: `
  ┃
  ┃  Do these:
  ┃  1. Fix the login
  ┃  2. Commit
  ┃
  ┃  Code · Claude Sonnet Kilo Gateway
  ╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
`},
		{name: "a subagent that was given a list works", want: domain.AgentWorking, screen: `
  ┃
  ┃  1. Fix the login
  ┃  2. Commit
  ┃

     Working on it.

  ┃  Explore (1 of 2)  12.3K (6%)          Interrupt esc  Parent up  Prev left  Next right
`},
		{name: "an answer with a question", want: domain.AgentNone, screen: `
     Permission required for the bucket. Do you want to go on?

     1. Yes
     2. No
` + kiloPrompt},
	})
}
