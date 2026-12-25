package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

func TestDroidScreen(t *testing.T) {
	checkScreens(t, harness.Droid, []screenCase{
		{name: "droid at its prompt", want: domain.AgentIdle, screen: `
⛬  The tests pass.

 Auto (High) · allow all commands                Sonnet 5.5 (High)
╭─────────────────────────────────────────────────────────────────╮
│ >                                                               │
╰─────────────────────────────────────────────────────────────────╯
[⏱ 12s, context: 5%] ? for help                     MCP ✓ | IDE ◌
~/code/shop   main
`},
		{name: "droid with a half typed prompt", want: domain.AgentNone, screen: `
 Auto (High) · allow all commands                Sonnet 5.5 (High)
╭─────────────────────────────────────────────────────────────────╮
│ > Now fix the                                                   │
╰─────────────────────────────────────────────────────────────────╯
[⏱ 12s, context: 5%]                                MCP ✓ | IDE ◌
`},
		{name: "droid working", want: domain.AgentWorking, screen: `
   Execute go test ./...

 ⢰ Executing...  (Press ESC to stop)

 Auto (Low) · allow edits                        Sonnet 5.5 (High)
╭─────────────────────────────────────────────────────────────────╮
│ > Enter to steer · Ctrl+Enter to queue                          │
╰─────────────────────────────────────────────────────────────────╯
[⏱ 12s, context: 5%]                                MCP ✓ | IDE ◌
`},
		{name: "droid working in a narrow window", want: domain.AgentWorking, screen: `
 ⡆ Streaming...  (Press
 ESC to stop)

 Auto (Low)
╭──────────────────────╮
│ > Enter to steer     │
╰──────────────────────╯
`},
		{name: "droid prepares its actions", want: domain.AgentWorking, screen: `
 ⠆ Planning 2 actions  (Please wait)

 Auto (Low) · allow edits                        Sonnet 5.5 (High)
╭─────────────────────────────────────────────────────────────────╮
│ >                                                               │
╰─────────────────────────────────────────────────────────────────╯
`},
		{name: "droid asks to run a command", want: domain.AgentBlocked, screen: `
  Command to approve · medium risk
  ↳ npm install left-pad
╭─────────────────────────────────────────────────────────────────╮
│  Yes, allow                                                     │
│  Yes, and always allow medium impact commands                   │
│  No, cancel                                                     │
╰─────────────────────────────────────────────────────────────────╯
  ↑↓ navigate   Enter select   Esc cancel   Alt/Option+E to inspect
  approval details
`},
		{name: "an older droid asks to run a command", want: domain.AgentBlocked, screen: `
  EXECUTE  (npm install left-pad)
│ > Yes, allow                                                    │
│   No, cancel                                                    │
  Use ↑↓ to navigate, Enter to select, Esc to cancel
`},
		{name: "droid asks to approve a plan", want: domain.AgentBlocked, screen: `
╭─────────────────────────────────────────────────────────────────╮
│  Proceed with implementation                                    │
│  Proceed, and allow file edits (Low)                            │
│  No, keep iterating                                             │
╰─────────────────────────────────────────────────────────────────╯
  ↑↓ navigate   Enter select   Esc cancel
`},
		{name: "droid asks a question", want: domain.AgentBlocked, screen: `
   Ask User
   Which database?

   1. SQLite
   2. Postgres
   Or type your own answer...

   ↑/↓ Navigate • Space/Enter/1–9 Select • ESC stop agent
`},
		{name: "droid asks to submit the answers", want: domain.AgentBlocked, screen: `
   Review your answers

   Which database?
   → SQLite

   ❯ Submit answers

   Enter submit   ⇧Tab edit   Esc stop Droid
`},
		{name: "droid asks to trust a folder", want: domain.AgentBlocked, screen: `
╭─────────────────────────────────────────────────────────────────╮
│ Trust this folder?                                              │
│                                                                 │
│ Droid will read, edit, and run files in this folder.            │
╰─────────────────────────────────────────────────────────────────╯

> 1. Trust this folder
  2. Exit without trusting

Enter to confirm · Esc to exit
`},
		{name: "droid's answer quotes a dialog", want: domain.AgentIdle, screen: `
⛬  Do you want me to go on?
   1. Yes, allow it
   2. No, cancel
   You can press ESC to stop, or click "inspect approval details".

 Auto (Off) · all actions require approval       Sonnet 5.5 (High)
╭─────────────────────────────────────────────────────────────────╮
│ >                                                               │
╰─────────────────────────────────────────────────────────────────╯
[⏱ 12s, context: 5%] ? for help                     MCP ✓ | IDE ◌
`},
		{name: "an old dialog above droid's prompt", want: domain.AgentNone, screen: `
│  Yes, allow                                                     │
│  No, cancel                                                     │
  ↑↓ navigate   Enter select   Esc cancel

 Auto (Off) · all actions require approval       Sonnet 5.5 (High)
╭─────────────────────────────────────────────────────────────────╮
│ >                                                               │
╰─────────────────────────────────────────────────────────────────╯
`},
		{name: "droid's model picker", want: domain.AgentNone, screen: `
  Select a model
  > Sonnet 5.5
    GPT-6.2 Sol

  ↑↓ navigate   Enter select   Esc cancel
`},
	})
}
