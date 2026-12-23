package terminal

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
	})
}
