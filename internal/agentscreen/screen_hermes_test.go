package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// Drawn from the source of Hermes Agent 1.0.6, and of 0.19 for the classic
// layout.
func TestHermesScreen(t *testing.T) {
	checkScreens(t, harness.Hermes, []screenCase{
		{name: "hermes asks to run a command", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────╮
│ ⚠️  Dangerous Command                         │
│                                              │
│ rm -rf build                                 │
│                                              │
│ ❯ 1. Allow once                              │
│   2. Allow for this session                  │
│   3. Add to permanent allowlist              │
│   4. Deny                                    │
╰──────────────────────────────────────────────╯
  ↑/↓ to select, Enter to confirm  (42s)
── ⠹ Working… · 14s ───────────────────────────────────────
⚠ ❯
───────────────────────────────────────────────────────────
 ☤ hermes-5 · 12k/200k
`},
		{name: "hermes asks to run a command, small", want: domain.AgentBlocked, screen: `
╭────────────────────────────╮
│ ⚠️  Dangerous Command       │
│ rm -rf build               │
│ ❯ 1. Allow once            │
│   2. Allow for this        │
│      session               │
│   3. Deny                  │
╰────────────────────────────╯
⚠
`},
		{name: "hermes asks a question", want: domain.AgentBlocked, screen: `
╭─ Hermes needs your input ────────────────────╮
│ 1 question                                   │
│ ▸ Which database should it use?              │
│   ❯ 1. Postgres                              │
│     2. SQLite                                │
│     3. Other (type your answer)              │
╰──────────────────────────────────────────────╯
  ↑/↓ to select, Enter to lock, Tab next question
───────────────────────────────────────────────────────────
? ❯
───────────────────────────────────────────────────────────
`},
		{name: "hermes waits for an answer in words", want: domain.AgentBlocked, screen: `
  type your answer and press Enter  (90s)
───────────────────────────────────────────────────────────
✎ ❯ type your answer here and press Enter
`},
		{name: "hermes asks for the sudo password", want: domain.AgentBlocked, screen: `
╭─ 🔐 Sudo Password Required ──────────────────╮
│ Enter password below (hidden), or press Enter│
╰──────────────────────────────────────────────╯
  password hidden · Enter to skip  (42s)
`},
		{name: "hermes asks to confirm a command", want: domain.AgentBlocked, screen: `
│ Type 1/2/3 or use ↑/↓ then Enter. ESC/Ctrl+C cancels. │
  type 1/2/3, or ↑/↓ to select, Enter to confirm  (42s)
`},
		{name: "hermes working", want: domain.AgentWorking, screen: `
── ⠹ Running tests · 14s · ↓ 547 tok ───── Fix the test ─
☤ ❯ type to redirect this turn · Tab queues it for after
───────────────────────────────────────────────────────────
 ☤ hermes-5 · 12k/200k   enter interrupt · tab queue · ctrl+c stop
`},
		{name: "hermes working, classic", want: domain.AgentWorking, screen: `
  (◕‿◕) pondering...  ( 5.2s)
 ⚕ hermes-5 │ 12k/200k
───────────────────────────────────────────────────────────
⚕ ❯ msg=interrupt · /queue · /bg · /steer · Ctrl+C cancel
───────────────────────────────────────────────────────────
`},
		{name: "hermes at its prompt", want: domain.AgentIdle, screen: `
The tests pass.
────────────────────────────────────────

─ 12.4s · edited 1 file +4 -0 · 7:02 AM
─────────────────────────────────────────── Fix the test ─
❯ Plan a trip to Lisbon
───────────────────────────────────────────────────────────
 ☤ hermes-5 · 12k/200k · ~/project   / commands · @ files · ! shell
`},
		{name: "hermes with a command being typed", want: domain.AgentNone, screen: `
───────────────────────────────────────────────────────────
❯ /mo
───────────────────────────────────────────────────────────
 ☤ hermes-5 · 12k/200k · ~/project   / commands · @ files · ! shell
`},
		{name: "hermes with its model picker open", want: domain.AgentNone, screen: `
╭─ ⚙ Model Picker ─────────────────────────────╮
│ Current: hermes-5 on nous                    │
│ ❯ Nous (3 models)                            │
│   OpenRouter (200 models)                    │
╰──────────────────────────────────────────────╯
───────────────────────────────────────────────────────────
❯
───────────────────────────────────────────────────────────
`},
		{name: "hermes at its classic prompt", want: domain.AgentNone, screen: `
 ⚕ hermes-5 │ 12k/200k
───────────────────────────────────────────────────────────
❯
───────────────────────────────────────────────────────────
`},
		{name: "hermes asked a question in its answer", want: domain.AgentIdle, screen: `
That was a Dangerous Command. Shall I use ↑/↓ to select, Enter to confirm?
1. Allow once
2. Leave it
───────────────────────────────────────────────────────────
❯
───────────────────────────────────────────────────────────
 ☤ hermes-5 · 12k/200k · ~/project   / commands · @ files · ! shell
`},
	})
}

// Drawn from the source of "hermes --tui" 1.0.6.
func TestHermesTUIScreen(t *testing.T) {
	checkScreens(t, harness.Hermes, []screenCase{
		{name: "hermes --tui asks to run a command", want: domain.AgentBlocked, screen: `
╔══════════════════════════════════════════════════════════╗
║ ⚠ approval required · dangerous command                  ║
║  rm -rf build                                            ║
║                                                          ║
║ ▸ 1. Allow once                                          ║
║   2. Allow this session                                  ║
║   3. Always allow                                        ║
║   4. Deny                                                ║
║   5. No, and tell Hermes what to do instead              ║
║ ↑/↓ select · Enter confirm · 1-5 quick pick · Esc/Ctrl+C deny ║
╚══════════════════════════════════════════════════════════╝
─ approval needed │ hermes 5 │ 12k/200k
`},
		{name: "hermes --tui asks a question", want: domain.AgentBlocked, screen: `
ask 1 question
▸ Which database should it use?
  ▸ 1. Postgres
    2. SQLite
    3. Other (type your answer)
0/1 answered · ↑/↓ select · Enter confirm and continue · Esc/Ctrl+C cancel
`},
		{name: "hermes --tui asks, by its title", title: "⚠ Fix the test · hermes-5", want: domain.AgentBlocked, screen: `
🔑 Enter your API key
 for EXAMPLE_KEY
>
`},
		{name: "hermes --tui working", title: "⏳ Fix the test · hermes-5", want: domain.AgentWorking, screen: `
─ (◕‿◕) pondering…     · 14s │ hermes 5 │ 12k/200k
❯ Ctrl+C to interrupt…
`},
		{name: "hermes --tui at its prompt", title: "✓ Fix the test · hermes-5", want: domain.AgentIdle, screen: `
The tests pass.

─ ready │ hermes 5 │ 12k/200k ─ ~/project

❯
`},
		{name: "hermes --tui with a list open", title: "✓ Fix the test · hermes-5", want: domain.AgentNone, screen: `
─ ready │ hermes 5 │ 12k/200k ─ ~/project
╭──────────────────────────────╮
│ Select provider              │
│ ▸ Nous                       │
╰──────────────────────────────╯
`},
	})
}
