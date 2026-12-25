package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// Drawn from the source of Letta Code 0.34.
func TestLettaScreen(t *testing.T) {
	checkScreens(t, harness.Letta, []screenCase{
		{name: "letta asks to run a command", want: domain.AgentBlocked, screen: `
────────────────────────────────────────────────────────────
Run this command?

  rm -rf build

  Removes the build directory

❯ 1. Yes
  2. Yes, and don't ask again for this project
  3. No, and tell Letta Code what to do differently

Enter to select · Esc to cancel
`},
		{name: "letta asks to run a command, answered in words", want: domain.AgentBlocked, screen: `
Write to main.go?

  1. Yes
  2. Yes, and don't ask again for this project
❯ 3. Use the other file█

Enter to submit · Esc to clear
`},
		{name: "letta asks a question", want: domain.AgentBlocked, screen: `
────────────────────────────────────────────────────────────
Database

Which database should it use?

❯ 1. Postgres
     Runs on a server
  2. SQLite
     Runs in a file
  3. Type something.

Enter to select · Arrow to navigate · Esc to cancel
`},
		{name: "letta asks whether to trust the folder", want: domain.AgentBlocked, screen: `
TrustWorkspace
/home/me/project
hooks: 1
y approve · n deny · Esc cancel
`},
		{name: "letta starts for the first time", want: domain.AgentBlocked, screen: `
Welcome to Letta Code
Sign in with Letta for remote access via chat.letta.com and other
devices, or continue locally with agent state stored on this device.

> Sign in with Letta (default)
  Access hosted agents remotely from chat.letta.com and connected
  devices.
  Proceed locally
  Store agent state on this device. Agents you create are local to
  this machine.
  Exit

Your choice is saved. Use --backend cloud or --backend local to override it.
Use ↑/↓ to navigate, Enter to select
`},
		{name: "letta waits for the sign-in", want: domain.AgentBlocked, screen: `
Your authorization code: ABCD-EFGH
If browser didn't open, visit: https://example.com/device

Waiting for you to authorize in the browser...
Press Esc to cancel
`},
		{name: "letta asks, by its title", title: "[ . ] Action Required | Memo", want: domain.AgentBlocked, screen: `
  1. Yes
`},
		{name: "letta working, by its title", title: "⠹ Memo", want: domain.AgentWorking, screen: `
────────────────────────────────────────
>
────────────────────────────────────────
                       Memo · Sonnet 5.6
`},
		{name: "letta working", title: "Memo", want: domain.AgentWorking, screen: `
⠶ Memo is thinking… (esc to interrupt · 12s · 1.2k ↓)
  └  Tip: use /help to list the commands

────────────────────────────────────────────────────────────
>
────────────────────────────────────────────────────────────
                                           Memo · Sonnet 5.6
`},
		{name: "letta at its prompt", title: "Memo", want: domain.AgentIdle, screen: `
• The tests pass.

────────────────────────────────────────────────────────────
>
────────────────────────────────────────────────────────────
                                           Memo · Sonnet 5.6
`},
		{name: "letta at its prompt, a suggestion in it", title: "Memo", want: domain.AgentIdle, screen: `
────────────────────────────────────────────────────────────
> Fix the failing test
────────────────────────────────────────────────────────────
                                           Memo · Sonnet 5.6
`},
		{name: "letta asked a question in its answer", title: "Memo", want: domain.AgentIdle, screen: `
• Run this command? Enter to select · Esc to cancel is what it says.
  1. Yes
  2. No, and tell Letta Code what to do differently

────────────────────────────────────────────────────────────
>
────────────────────────────────────────────────────────────
                                           Memo · Sonnet 5.6
`},
		{name: "letta with a command being typed", title: "Memo", want: domain.AgentNone, screen: `
────────────────────────────────────────────────────────────
> /mo
────────────────────────────────────────────────────────────
> /model        Switch model
  /mods         Manage mods
`},
		{name: "letta with its hooks open", title: "Memo", want: domain.AgentNone, screen: `
> /hooks
────────────────────────────────────────────────────────────
Hooks
❯ 1. PreToolUse
  2. PostToolUse
Enter to select · esc to cancel
`},
		{name: "letta with its model picker open", title: "Memo", want: domain.AgentNone, screen: `
> /model
────────────────────────────────────────────────────────────
Swap your agent's model
> Sonnet 5.6
  Opus 5.6
  Enter select · ↑↓ navigate · Tab switch · Esc cancel
`},
	})
}
