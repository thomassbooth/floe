package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

const copilotAtRest = `
 ~/project [main]                                               claude-sonnet-4.5
────────────────────────────────────────────────────────────────────────────────
❯
────────────────────────────────────────────────────────────────────────────────
 / commands · ? help · tab next tab
`

// Drawn as version 1.0.129 has it, unless said otherwise.
func TestCopilotScreen(t *testing.T) {
	checkScreens(t, harness.Copilot, []screenCase{
		{name: "copilot asks to run a command", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────────────────────────╮
│ Remove the build                                                             │
│ ──────────────────────────────────────────────────────────────────────────── │
│ ╭──────────────────────────────────────────────────────────────────────────╮ │
│ │ rm -rf build                                                             │ │
│ ╰──────────────────────────────────────────────────────────────────────────╯ │
│                                                                              │
│ Do you want to run this command?                                             │
│                                                                              │
│ ❯ 1. Yes                                                                     │
│   2. Yes, and don't ask again for ` + "`rm`" + ` in this session                          │
│   3. No, and tell Copilot what to do differently                             │
│                                                                              │
│ ↑/↓ to navigate · enter to select · esc to cancel                            │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "copilot asks to edit a file, with an explanation at hand", want: domain.AgentBlocked, screen: `
│ Do you want to edit main.go?                                                 │
│                                                                              │
│ ❯ 1. Yes                                                                     │
│   2. No                                                                      │
│                                                                              │
│ ↑/↓ navigate · tab add feedback · ctrl+e explain · enter select · esc cancel │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "copilot asks for a path in a low window", want: domain.AgentBlocked, screen: `
│ Do you want to allow this?                                                   │
│ ❯ 1. Yes                                                                     │
│ ↑/↓ to navigate · pgup/pgdn to scroll · enter to select · esc to cancel      │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "copilot asks to approve a plan", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────────────────────────╮
│ Plan Ready for Review                                                        │
│                                                                              │
│ - Move the parser to its own package                                         │
│                                                                              │
│ ❯ 1. Accept plan and continue in Interactive execution mode (recommended)    │
│   2. Exit to Interactive execution mode without running the plan             │
│   3. Suggest changes                                                         │
│                                                                              │
│ ↑/↓ to navigate · enter to select · ctrl+e to show full plan · esc to cancel │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "copilot asks a question", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────────────────────────╮
│ Question                                                                     │
│ ──────────────────────────────────────────────────────────────────────────── │
│ Which database should it use?                                                │
│                                                                              │
│ ❯ 1. Postgres                                                                │
│   2. SQLite                                                                  │
│   3. Other (type your answer)                                                │
│                                                                              │
│ ↑/↓ to select · enter to confirm · esc to cancel                             │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "copilot asks a question without choices", want: domain.AgentBlocked, screen: `
│ What should the package be called?                                           │
│                                                                              │
│ ❯ Type your answer...                                                        │
│                                                                              │
│ enter to add new line · ctrl+enter to submit · ctrl+s to submit (fallback) · │
│ ctrl+g to edit in editor · esc to cancel                                     │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "copilot shows a form", want: domain.AgentBlocked, screen: `
 Region*
 ❯ 1. eu-west
   2. us-east

 ↑/↓ select · enter accept · tab next · ctrl+d decline · esc cancel
`},
		{name: "copilot wants a page visited", want: domain.AgentBlocked, screen: `
┃ files wants you to visit
┃ Sign in to share files.
┃
┃ https://example.com/authorize
┃
┃ enter open · esc cancel
`},
		{name: "a command of copilot's needs a password", want: domain.AgentBlocked, screen: `
│ sudo needs a password                                                        │
│                                                                              │
│ Password:                                                                    │
│ $ sudo make install                                                          │
│                                                                              │
│ Only sudo gets this answer. Copilot doesn't see it.                          │
│                                                                              │
│ enter to submit · esc to cancel                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "a command of copilot's needs confirmation", want: domain.AgentBlocked, screen: `
│ ssh needs confirmation                                                       │
│                                                                              │
│ ❯ 1. Yes                                                                     │
│   2. No                                                                      │
│                                                                              │
│ ↑/↓ to navigate · enter to select · esc to cancel                            │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "copilot asks to launch an extension", want: domain.AgentBlocked, screen: `
│ Launch extension "files"?                                                    │
│                                                                              │
│ ❯ 1. Yes                                                                     │
│   2. No                                                                      │
│                                                                              │
│ ↑/↓ to navigate · enter to select · esc to cancel                            │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "copilot's autopilot ran out of credits", want: domain.AgentBlocked, screen: `
│ Autopilot credit limit reached                                               │
│                                                                              │
│ New limit: positive number                                                   │
│                                                                              │
│ enter resume · esc leave paused                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "copilot asks to trust a folder", want: domain.AgentBlocked, screen: `
│ Confirm folder trust                                                         │
│                                                                              │
│ Do you trust the files in this folder?                                       │
│                                                                              │
│ ❯ 1. Yes                                                                     │
│   2. Yes, and remember this folder for future sessions                       │
│   3. No (Esc)                                                                │
│                                                                              │
│ ↑/↓ to navigate · enter to select · esc to cancel                            │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "copilot's session is in use", want: domain.AgentBlocked, screen: `
│ Session in use                                                               │
│                                                                              │
│ ❯ 1. Resume anyway                                                           │
│   2. Go back                                                                 │
│                                                                              │
│ ↑/↓ to navigate · enter to select · esc to cancel                            │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "copilot offers its free plan", want: domain.AgentBlocked, screen: `
│ Sign up for Copilot Free                                                     │
│                                                                              │
│ ❯ 1. Yes, sign up for Copilot Free                                           │
│   2. No thanks                                                               │
│                                                                              │
│ ↑/↓ to navigate · enter to select · esc to cancel                            │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "copilot is signed out", want: domain.AgentBlocked, screen: `
Please use /login to sign in to use Copilot
` + copilotAtRest},
		{name: "copilot asks which account to use", want: domain.AgentBlocked, screen: `
 What account do you want to log into?

 ❯ 1. GitHub.com
   2. GitHub Enterprise Cloud with data residency (*.ghe.com)
`},
		{name: "copilot waits for a code to be entered", want: domain.AgentBlocked, screen: `
 ◉ Waiting for authorization...

 Enter one-time code: ABCD-1234 at https://github.com/login/device

 Press any key to copy to clipboard and open browser...
`},

		{name: "copilot is working", want: domain.AgentWorking, screen: `
 ◉ Reading the config · 1.2 KiB esc interrupt · ctrl+q enqueue
────────────────────────────────────────────────────────────────────────────────
❯
────────────────────────────────────────────────────────────────────────────────
 / commands · ? help
`},
		{name: "copilot is working while something is typed", want: domain.AgentWorking, screen: `
 ∙ Working esc clear input · ctrl+q enqueue
────────────────────────────────────────────────────────────────────────────────
❯ and then ru
────────────────────────────────────────────────────────────────────────────────
 @ files/sessions · # issues
`},
		{name: "copilot asks for esc a second time", want: domain.AgentWorking, screen: `
 ◎ Working esc again to interrupt
────────────────────────────────────────────────────────────────────────────────
❯
`},
		{name: "copilot is working in a version before 1.0", want: domain.AgentWorking, screen: `
◉ Thinking (Esc to cancel · 1.2 KiB)
────────────────────────────────────────────────────────────────────────────────
❯ Type @ to mention files, # for issues/PRs, / for commands, or ? for shortcuts
────────────────────────────────────────────────────────────────────────────────
`},
		{name: "copilot is cancelling", want: domain.AgentWorking, screen: `
 ◎ Cancelling
` + copilotAtRest},

		{name: "copilot rests", want: domain.AgentIdle, title: "Fix the parser - GitHub Copilot", screen: copilotAtRest},
		{name: "copilot rests in plan mode", want: domain.AgentIdle, screen: `
❯
────────────────────────────────────────────────────────────────────────────────
 plan mode · / commands · ? help
`},
		{name: "copilot rests in a version before 1.0", want: domain.AgentIdle, screen: `
────────────────────────────────────────────────────────────────────────────────
❯ Type @ to mention files, # for issues/PRs, / for commands, or ? for shortcuts
────────────────────────────────────────────────────────────────────────────────
`},
		{name: "copilot quotes a question", want: domain.AgentIdle, screen: `
● It then asks:

  Do you want to run this command?
  1. Yes
  2. No, and tell Copilot what to do differently
` + copilotAtRest},
		{name: "an old question of copilot's above the prompt", want: domain.AgentIdle, screen: `
│ Do you want to run this command?                                             │
│   1. Yes                                                                     │
│   3. No, and tell Copilot what to do differently                             │
╰──────────────────────────────────────────────────────────────────────────────╯
● Removed the build.
` + copilotAtRest},

		{name: "copilot's models are open", want: domain.AgentNone, screen: `
│ Select Model                                                                 │
│                                                                              │
│ ❯ 1. Claude Sonnet 4.5 (default)                                             │
│   2. GPT-5                                                                   │
│                                                                              │
│ ↑/↓ to navigate · enter to select · esc to cancel                            │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "copilot's commands are open", want: domain.AgentNone, screen: `
  /model    Switch the AI model
  /mcp      Manage MCP servers
────────────────────────────────────────────────────────────────────────────────
❯ /m
────────────────────────────────────────────────────────────────────────────────
 /help show help
`},
		{name: "something is typed at copilot's prompt", want: domain.AgentNone, screen: `
────────────────────────────────────────────────────────────────────────────────
❯ now add a te
────────────────────────────────────────────────────────────────────────────────
 @ files/sessions · # issues
`},
	})
}
