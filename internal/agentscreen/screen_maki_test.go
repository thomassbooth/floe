package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// Drawn after the source of Maki 0.8.2.
func TestMakiScreen(t *testing.T) {
	checkScreens(t, harness.Maki, []screenCase{
		{name: "maki asks to run a command", want: domain.AgentBlocked, screen: `
╭ Permission Required ───────────────────────────────────────────────────────╮
│                                                                            │
│  tool  bash                                                                │
│  scope rm -rf build                                                        │
│                                                                            │
│  y Allow  a Always (project)       A Always (all projects)  s Session      │
│  n Deny   d Deny-always (project)  D Deny-always (all)                     │
│                                                                            │
╰────────────────────────────────────────────────────────────────────────────╯
 ⠹ [BUILD]                      ~/project:main  claude-opus  12k/200k (6%) $0.100
`},
		{name: "maki asks in a folder it does not trust, narrow", want: domain.AgentBlocked, screen: `
╭ Permission Required ───────────────╮
│                                    │
│  tool  bash                        │
│  scope rm -rf build                │
│  folder not trusted, project       │
│answers last for this session only  │
│                                    │
│  y Allow  a Project (this session) │
│      A Always (all projects,       │
│saved)  s Session                   │
│  n Deny   d Deny project (this     │
│session)  D Deny-always (all, saved)│
│                                    │
╰────────────────────────────────────╯
 ⠹ [BUILD]    12k/200k (6%) $0.100
`},
		{name: "maki asks about more commands than fit", want: domain.AgentBlocked, screen: `
│    + make a                                                                │
│    + make b                                                                │
│    + make c                                                                │
│    + make d                                                                │
│    + make e                                                                │
│    + make f                                                                │
│    + make g                                                                │
│    + make h                                                                │
│    + make i                                                                │
│                                                                            │
│  y Allow  a Always (project)       A Always (all projects)  s Session      │
│  n Deny   d Deny-always (project)  D Deny-always (all)                     │
│                                                                            │
╰────────────────────────────────────────────────────────────────────────────╯
 ⠹ [BUILD]                      ~/project:main  claude-opus  12k/200k (6%) $0.100
`},
		{name: "maki asks to confirm that answer", want: domain.AgentBlocked, screen: `
╭ Permission Required ───────────────────────────────────────────────────────╮
│                                                                            │
│  tool  bash                                                                │
│  scope rm -rf build                                                        │
│                                                                            │
│  Enter / y Confirm allow-always (project)  any Cancel                      │
│                                                                            │
╰────────────────────────────────────────────────────────────────────────────╯
 ⠹ [BUILD]                      ~/project:main  claude-opus  12k/200k (6%) $0.100
`},
		{name: "maki asks why not", want: domain.AgentBlocked, screen: `
╭ Permission Required ───────────────────────────────────────────────────────╮
│                                                                            │
│  tool  bash                                                                │
│  scope rm -rf build                                                        │
│  guide use make clean                                                      │
│                                                                            │
│  Enter Deny  Esc Cancel                                                    │
│                                                                            │
╰────────────────────────────────────────────────────────────────────────────╯
 ⠹ [BUILD]                      ~/project:main  claude-opus  12k/200k (6%) $0.100
`},
		{name: "maki asks the user a question", want: domain.AgentBlocked, screen: `
╭ Question ──────────────────────────────────────────────────────────────────╮
│ Which database should the service use?                                     │
│  (single answer)                                                           │
│                                                                            │
│▸ ○ Postgres - what the rest of the stack uses                              │
│  ○ SQLite - a single file                                                  │
│  ○ Type your own answer                                                    │
│                                                                            │
╰──────────────────────────────────────── Enter submit Tab next Esc dismiss ╯
 ⠹ [BUILD]                      ~/project:main  claude-opus  12k/200k (6%) $0.100
`},
		// After the source of the version that follows 0.8.2.
		{name: "maki asks a question that can be hidden", want: domain.AgentBlocked, screen: `
╭ Question ──────────────────────────────────────────────────────────────────╮
│ Which database should the service use?                                     │
│  (single answer)                                                           │
│                                                                            │
│▸ ○ Postgres - what the rest of the stack uses                              │
│  ○ Type your own answer                                                    │
│                                                                            │
╰───────────────────────────── Enter submit Tab next Esc dismiss Alt+Q hide ╯
 ⠹ [BUILD]                      ~/project:main  claude-opus  12k/200k (6%) $0.100
`},
		{name: "maki has a plan", want: domain.AgentBlocked, screen: `
╭ Plan complete ─────────────────────────────────────────────────────────────╮
│▸ Refine plan  Dismiss and keep editing the plan                            │
│  Clear context and implement  Start fresh session, then implement the plan │
│  Implement plan  Keep current context, implement the plan                  │
│                                                                            │
│  ↑↓ select  Space toggle parallel  Enter confirm  ⌃O edit plan  ⌃T/Esc di… │
╰────────────────────────────────────────────────────────────────────────────╯
 [PLAN]                         ~/project:main  claude-opus  12k/200k (6%) $0.100
`},
		{name: "maki asks to trust a folder", want: domain.AgentBlocked, screen: `
╭ Folder Trust ──────────────────────────────────────────────────────────────╮
│                                                                            │
│  Maki can load shared project configuration from /tmp/project.             │
│                                                                            │
│  Learn more: https://maki.sh/docs/folder-trust/                            │
│                                                                            │
│    Trust this folder: load its shared config now and on every later start  │
│  > Not now: stay restricted this run, ask again next start                 │
│    Never: remember the no and stop asking                                  │
│                                                                            │
│  t/y Trust  n Not now  ↑/↓ Select  Enter Confirm                           │
╰────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "maki asks to change its packages", want: domain.AgentBlocked, screen: `
╭ Package Changes ───────────────────────────────────────────────────────────╮
│                                                                            │
│  install example/plugin                                                    │
│                                                                            │
│  Enter / y Apply  Esc / n Decline                                          │
│                                                                            │
╰────────────────────────────────────────────────────────────────────────────╯
 [BUILD]                        ~/project:main  claude-opus  12k/200k (6%) $0.100
`},
		{name: "maki working", want: domain.AgentWorking, screen: `
I will run the tests first.

──────────────────────────────────────────────────────────────────────────────
❯ half typed
──────────────────────────────────────────────────────────────────────────────
 ⠹ [BUILD]                      ~/project:main  claude-opus  12k/200k (6%) $0.100
`},
		{name: "maki working in a window too narrow for its spinner", want: domain.AgentWorking, screen: `
────────────────────────────
❯ Queue another prompt...
────────────────────────────
  12k/200k (6%) $0.100
`},
		{name: "maki at its prompt", want: domain.AgentNone, screen: `
The tests pass.

──────────────────────────────────────────────────────────────────────────────
❯
──────────────────────────────────────────────────────────────────────────────
 [BUILD]                        ~/project:main  claude-opus  12k/200k (6%) $0.100
`},
		{name: "maki's answer asks a question", want: domain.AgentNone, screen: `
Permission required: do you want to keep the old endpoint?

  1. Yes, allow it
  2. No, deny it

──────────────────────────────────────────────────────────────────────────────
❯ y allow
──────────────────────────────────────────────────────────────────────────────
 [BUILD]                        ~/project:main  claude-opus  12k/200k (6%) $0.100
`},
		{name: "maki with a menu open", want: domain.AgentNone, screen: `
        ╭ Models ──────────────────────────────────────────────────╮
        │ / opus                                                   │
        │ claude-opus                                              │
        ╰──────────────────────────────────────────────────────────╯
──────────────────────────────────────────────────────────────────────────────
❯
──────────────────────────────────────────────────────────────────────────────
 [BUILD]                        ~/project:main  claude-opus  12k/200k (6%) $0.100
`},
	})
}
