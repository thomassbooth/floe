package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

const ompPrompt = `
 π claude-opus · high  ~/project  main  12%/200k
╰─
`

func TestOMPScreen(t *testing.T) {
	checkScreens(t, harness.OMP, []screenCase{
		{name: "needs someone, by its title", title: "π ! project", want: domain.AgentBlocked, screen: `
╭─ Ask ──────────────────────────────────────────────────────────╮
│ Which database should the service use?                         │
│ ❯ Postgres                                                     │
│   SQLite                                                       │
╰────────────────────────────────────────────────────────────────╯
`},
		{name: "needs someone, by a title with a prefix", title: "🔵 π !", want: domain.AgentBlocked, screen: ompPrompt},
		{name: "works, by its title", title: "π ⣠ Fix the login", want: domain.AgentWorking, screen: ompPrompt},
		{name: "works, by a title kept still", title: "π : project", want: domain.AgentWorking, screen: ompPrompt},
		{name: "rests, by its title", title: "π > project", want: domain.AgentNone, screen: ompPrompt},
		{name: "has a title without signs", title: "π: is it done ! or not", want: domain.AgentNone, screen: ompPrompt},
		{name: "asks for approval", title: "π: project", want: domain.AgentBlocked, screen: `
╭─ bash ─────────────────────────────────────────────────────────╮
│ rm -rf dist                                                    │
│ ❯ Approve once                                                 │
│   Approve for this session                                     │
│   Deny                                                         │
├────────────────────────────────────────────────────────────────┤
│ ↑/↓ choose · ⏎ select · ⌥A approve · ⎋ deny                    │
╰────────────────────────────────────────────────────────────────╯
`},
		{name: "asks for approval, before version 19", title: "π: project", want: domain.AgentBlocked, screen: `
────────────────────────────────────────────────────────────────

 Allow tool: bash
 Command: rm -rf dist

 → Approve
   Deny

 up/down navigate  enter select  esc cancel

────────────────────────────────────────────────────────────────
`},
		{name: "asks several questions", title: "π: project", want: domain.AgentBlocked, screen: `
 Which caches?

 → ☐ Redis
   ☐ Memcached

 up/down navigate  enter toggle  Next → continue  esc cancel
`},
		{name: "an extension asks", title: "π: project", want: domain.AgentBlocked, screen: `
╭─ Deploy now? ──────────────────────────────────────────────────╮
│ ❯ Yes                                                          │
│   No                                                           │
│                                                                │
│ ↑/↓ navigate  ⏎ select  ⎋ cancel                               │
╰────────────────────────────────────────────────────────────────╯
`},
		{name: "asks to approve a plan", title: "π: project", want: domain.AgentBlocked, screen: `
 Plan mode - next step

 → Approve and execute
   Approve and compact context
   Approve and keep context
   Refine plan

 esc cancel
`},
		{name: "signs in", title: "π: project", want: domain.AgentBlocked, screen: `
│ Paste the authorization code:                                  │
│ >                                                              │
│ (⎋ to cancel, ⏎ to submit)                                     │
`},
		{name: "works", title: "π: project", want: domain.AgentWorking, screen: `
 ⎋ Working…                                             42 tok/s
` + ompPrompt},
		{name: "works, before version 19", title: "π: project", want: domain.AgentWorking, screen: `
 ⠹ Reading the tests… ⟨esc⟩
` + ompPrompt},
		{name: "tries again", title: "π: project", want: domain.AgentWorking, screen: `
 ⠹ Retrying (1/3) in 4s · overloaded (⎋ to cancel)
` + ompPrompt},
		{name: "a menu is open", title: "π > project", want: domain.AgentNone, screen: `
╭─ Move ─────────────────────────────────────────────────────────╮
│ ~/other                                                        │
│ Type to filter · ↑/↓ navigate · ⇥ accept · ⏎ confirm · ⎋ cancel │
╰────────────────────────────────────────────────────────────────╯
`},
		{name: "an answer with a question", title: "π > project", want: domain.AgentNone, screen: `
 Do you approve? You can approve and execute it, or deny it:

 1. Yes
 2. No
` + ompPrompt},
		// From here on, screens of 19.8.14 as they were, but for the directory.
		{name: "asks for approval in a narrow window", title: "π: project", want: domain.AgentBlocked, screen: `
  ⎋ run it                                      ok
╭─ Allow tool: bash ─────────────────────────────╮
│ Command: echo hi                               │
│ ❯ Approve                                      │
│   Approve bash for this session                │
│   Deny                                         │
├────────────────────────────────────────────────┤
│ ↑/↓ choose · ⏎ select · ⌃⏎/⌃Q approve · ⎋ den… │
╰────────────────────────────────────────────────╯
 ⣄ 1s > ⬢ Fake > 🗑️ …proj ▶─0.0%────────╎─┃──128K─
╰─
`},
		{name: "asks for approval, with a message begun", title: "π: project", want: domain.AgentBlocked, screen: `
╭─ Allow tool: bash ─────────────────────────────╮
│ Command: echo hi                               │
│   Approve                                      │
│   Approve bash for this session                │
│ ❯ Deny and send message                        │
├────────────────────────────────────────────────┤
│ ⏎ deny and send · ⌃⏎/⌃Q approve · ⎋ deny · ⌃O… │
╰────────────────────────────────────────────────╯
 ⣠ 2s > ⬢ Fake > 🗑️ …proj > ⑂ main ▶─0.0%╎┃128K─
╰─ use printf
`},
		{name: "asks a question", title: "π: project", want: domain.AgentBlocked, screen: `
╭─ Ask ──────────────────────────────────────────╮
│ Which database should the service use?         │
│ ❯ ○ Postgres - What the rest of the stack uses │
│   ○ SQLite - A single file                     │
│   ○ Other: type your own                       │
│                                                │
│   Submit                                       │
╰────────────────────────────────────────────────╯

  ⎋ ask                                         ok
`},
		{name: "asks more than fits", title: "π: project", want: domain.AgentBlocked, screen: `
│   ○ Option 4 with a fairly long label that wraps 3 - Description 4 which   │ │
│     also goes on for quite a while so that it needs more than one row      │ │
╰──────────────────────────────────────────────────────────────────────────────╯

  ⎋ ask                                                                       ok
 ❓ 26s > ⬢ Fake > 🗑️ …proj > ⑂ main ?2 ▶─0.0%╎┃128K─
╰─
`},
		{name: "was answered", title: "π: project", want: domain.AgentNone, screen: `
╭─── ? Ask ──────────────────────────────────────╮
│  Which database should the service use?        │
│  ✓ Postgres - What the rest of the stack uses  │
╰────────────────────────────────────────────────╯

 done q1
 ⏱️ 1.7s · 20 tok this turn

                                                ok
 π > ⬢ Fake > 🗑️ …proj > ⑂ main ▶─0.0%╎┃128K─
╰─ ok
`},
		{name: "asks to approve a plan in a narrow window", title: "π: project", want: domain.AgentBlocked, screen: `
╭─ Plan Review ──────────────────────────────────╮
│  Greet                                       █ │
│                                              █ │
│  Steps                                       │ │
│                                              │ │
├────────────────────────────────────────────────┤
│ Plan mode - next step                          │
│ continue with  ◂  smol  ◀ default ▶  ▸         │
│   ↳ Fake                                       │
│ ❯ Approve and execute                          │
│   Approve and compact context                  │
│   Approve and keep context (~10 / 128k)        │
│   Save                                         │
├────────────────────────────────────────────────┤
│ ↑/↓ select · ⏎ confirm · ←/→ model · c copy ·… │
╰────────────────────────────────────────────────╯
`},
	})
}
