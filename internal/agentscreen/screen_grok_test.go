package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// Drawn from the source of Grok Build 1.0.45.
func TestGrokScreen(t *testing.T) {
	checkScreens(t, harness.Grok, []screenCase{
		{name: "grok asks to run a command", title: "⠋ - Running: go test - grok", want: domain.AgentBlocked, screen: `
 ◆ Run go test ./...                                    12s [stop]
 ┃ Allow this command?
 ┃ go test ./...
 ┃
 ┃ 1 (●) Yes, proceed
 ┃ 2 (○) Always allow: go test
 ┃ 3 (○) No, reject (type to add feedback)

 1/3:select  │  Tab:next option  │  ←/→:scope  │  Ctrl+o:always-approve  │  Ctrl+c:cancel
`},
		{name: "older grok asks to run a command", want: domain.AgentBlocked, screen: `
 ┃ 1 (●) Yes, proceed
 ┃ 2 (○) No

 1/2:select  │  Ctrl+o:yolo  │  Ctrl+c:cancel
`},
		{name: "grok asks, narrow", want: domain.AgentBlocked, screen: `
 ┃ 1 (○) Yes, proceed
 ┃ 2 (●) No, reject (type to add feedback)

 1/2:select
`},
		{name: "grok asks, by its title", title: "⚠ Action Required - ⠋ - Waiting - grok", want: domain.AgentBlocked, screen: `
 half a dialog
`},
		{name: "grok waits for why not", want: domain.AgentBlocked, screen: `
 ┃ 3 (●) ❯ use tabs

 Enter:send  │  Esc:back
`},
		{name: "grok asks a question", title: "⠋ - Ask - grok", want: domain.AgentBlocked, screen: `
 ◆ Waiting on answers for Database                      12s [stop]
 ┃ Which database should it use?
 ┃
 ┃ 1 (○) Postgres
 ┃ 2 (○) SQLite
 ┃ z (○) Type your answer here

 Tab:next answer  │  Esc:scrollback  │  Shift+x:dismiss
`},
		{name: "older grok asks a question", want: domain.AgentBlocked, screen: `
 ┃ 1 (●) Postgres
 ┃ z (○) ❯ duck

 Esc:unselect  │  Tab:scrollback  │  Shift+x:dismiss
`},
		{name: "grok asks a question while its conversation is read", want: domain.AgentBlocked, screen: `
 ┃ 1 (○) Postgres
 ┃ 2 (○) SQLite

 Tab/Space:question  │  e:fold  │  Ctrl+.:shortcuts
`},
		{name: "grok shows the form of an MCP server", want: domain.AgentBlocked, screen: `
 ┃ 1 Name (required)

 Enter:accept / toggle  │  d:decline  │  Ctrl+c:cancel  │  Tab:next field  │  Esc:scrollback
`},
		{name: "grok asks about its plan", want: domain.AgentBlocked, screen: `
 ◆ Waiting on plan approval
 ╭────────────────────────────────────────────────────────╮
 │ ❯                                                      │
 ╰────────────────────────────────────────────────────────╯

 a:approve  │  Tab:plan  │  Esc:back
`},
		{name: "grok asks to trust a folder", want: domain.AgentBlocked, screen: `
          Do you trust the contents of this directory?
                      /home/me/project

    Grok Build may run or modify contents in this directory,
                     posing security risks.

              Yes, proceed                 y
              No, quit                     n

                                                     1.0.45
`},
		{name: "grok asks to log in", want: domain.AgentBlocked, screen: `
              Login with grok.com          l
              Quit                         q

                                                     1.0.45
`},
		{name: "grok waits for the browser", want: domain.AgentBlocked, screen: `
          Approve in your browser to finish signing in.

                          ABCD-1234

              Make sure your browser shows this code.

                     Waiting for approval...
`},
		{name: "grok thinking", want: domain.AgentWorking, screen: `
 ⠧ Thinking… 2.8s                       13s ⇣29.7k [stop]
 ╭────────────────────────────────────────────────────────╮
 │ ❯                                                      │
 ╰─────────────────────────────────────────────── grok-5 ─╯

 Shift+Tab:mode  │  Ctrl+.:shortcuts
`},
		{name: "grok working, by its title", title: "⠹ - Responding - Fix the test - grok", want: domain.AgentWorking, screen: `
 Shift+Tab:mode  │  Ctrl+.:shortcuts
`},
		{name: "grok at its prompt", title: "Fix the test - grok", want: domain.AgentIdle, screen: `
 The tests pass.

 Worked for 42s
 ╭────────────────────────────────────────────────────────╮
 │ ❯                                                      │
 ╰─────────────────────────────────────────────── grok-5 ─╯

 Shift+Tab:mode  │  Ctrl+.:shortcuts
`},
		{name: "grok suggests a prompt", title: "grok", want: domain.AgentIdle, screen: `
 │ ❯ Now commit it                                        │
 ╰─────────────────────────────────────────────── grok-5 ─╯

 Tab/→:accept suggestion  │  Shift+Tab:mode  │  Ctrl+.:shortcuts
`},
		{name: "grok asked a question in its answer", title: "grok", want: domain.AgentIdle, screen: `
 Do you want to proceed? Press 1/2:select, then
   1. Yes, proceed
   2. No, reject
 ╭────────────────────────────────────────────────────────╮
 │ ❯                                                      │
 ╰─────────────────────────────────────────────── grok-5 ─╯

 Shift+Tab:mode  │  Ctrl+.:shortcuts
`},
		{name: "grok waits for its own tasks", title: "grok", want: domain.AgentNone, screen: `
 ◎ 1 command still running · send a message to interrupt
 ╭────────────────────────────────────────────────────────╮
 │ ❯                                                      │
 ╰─────────────────────────────────────────────── grok-5 ─╯

 Shift+Tab:mode  │  Ctrl+.:shortcuts
`},
		{name: "grok with a command being typed", title: "grok", want: domain.AgentNone, screen: `
   /model   Switch model
 │ ❯ /mo                                                  │
 ╰─────────────────────────────────────────────── grok-5 ─╯

 Enter:send  │  Shift/Alt+Enter:newline  │  Shift+Tab:mode  │  Ctrl+.:shortcuts
`},
		{name: "grok's menu to cancel a turn", want: domain.AgentNone, screen: `
 ┃ 1 (●) Keep running

 1/4:select  │  Tab:next choice  │  Enter:confirm  │  Esc:keep running
`},
		{name: "grok quotes a plan's status", want: domain.AgentNone, screen: `
 It said "Waiting on plan approval" and "a:approve  │  Tab:plan".
`},
	})
}

// Drawn from the source of grok-dev 1.1.7.
func TestGrokDevScreen(t *testing.T) {
	checkScreens(t, harness.Grok, []screenCase{
		{name: "grok-dev asks about its plan", want: domain.AgentBlocked, screen: `
  ┃
  ┃  Which database should it use?
  ┃
  ┃  1. Postgres
  ┃  2. Type your own answer
  ┃
  ┃  ↑↓ select   enter submit   esc dismiss
  ┃
`},
		{name: "grok-dev asks to pay", want: domain.AgentBlocked, screen: `
  ┃  Payment required
  ┃  Price: 0.01 USDC on base
  ┃  Approve payment
  ┃  Reject
  ┃  ↑↓ select   enter confirm   esc reject
`},
		{name: "grok-dev working", want: domain.AgentWorking, screen: `
  Agent  Queue a follow-up... (esc to interrupt)

  Grok 5  98% 250K                   enter queue esc interrupt
`},
		{name: "grok-dev at its prompt", want: domain.AgentNone, screen: `
  Agent  Message Grok...

  Grok 5  98% 250K       @ files shift+enter new line tab modes
`},
	})
}
