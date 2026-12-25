package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// Drawn from the components of Kimi Code 2.11.
func TestKimiScreen(t *testing.T) {
	checkScreens(t, harness.Kimi, []screenCase{
		{name: "kimi asks to run a command", want: domain.AgentBlocked, screen: `
────────────────────────────────────────────────────────────
  ▶ Run this command?

  $ go test ./...

  ▶ 1. Approve once
    2. Approve for this session
    3. Reject
    4. Reject with feedback

  ↑/↓ select · 1/2/3/4 choose · ↵ confirm
────────────────────────────────────────────────────────────
`},
		{name: "kimi asks to run a command, narrow", want: domain.AgentBlocked, screen: `
────────────────────────
  ▶ Run this command?

  $ go test ./...

  ▶ 1. Approve once
    2. Reject

  ↑/↓ select ·
  1/2 choose ·
  ↵ confirm
────────────────────────
`},
		{name: "kimi asks about a plan longer than the screen", want: domain.AgentBlocked, screen: `
  7. Seven
  8. Eight
  9. Nine
  10. Ten
  11. Eleven
  12. Twelve

  ▶ 1. Approve
    2. Reject
    3. Revise

  ↑/↓ select · 1/2/3 choose · ↵ confirm · ctrl+e preview · shift+↑/↓ scroll
────────────────────────────────────────────────────────────
`},
		{name: "kimi waits for why not", want: domain.AgentBlocked, screen: `
  ▶ Apply these edits?

    1. Approve once
  ▶ 2. Reject with feedback  use tabs

  Type feedback · ↵ submit.
────────────────────────────────────────────────────────────
`},
		{name: "kimi asks a question", want: domain.AgentBlocked, screen: `
────────────────────────────────────────────────────────────
 question

  Database    Submit

 ? Which database should it use?

   → [1] Postgres
     [2] SQLite
     [3] Other

  ↑↓ select  1-3 / ↵ choose  ←/→/tab switch  esc cancel
────────────────────────────────────────────────────────────
`},
		{name: "kimi asks for an answer in words", want: domain.AgentBlocked, screen: `
 ? Which database should it use?
   Type your answer, then press Enter to save.

   → [3] Other: duck

  type answer  ↵ save  tab switch  esc cancel
────────────────────────────────────────────────────────────
`},
		{name: "kimi asks to submit the answers", want: domain.AgentBlocked, screen: `
 Review your answer before submit

  Q  Which database should it use?
  →  Postgres

 Ready to submit your answers?

   → [1] Submit
     [2] Cancel

  ↑↓ select  1/2 choose  ↵ confirm  ←/→/tab switch  esc cancel
────────────────────────────────────────────────────────────
`},
		{name: "kimi asks to trust a folder", want: domain.AgentBlocked, screen: `
────────────────────────────────────────────────────────────
 Trust this project?
 ↑↓ navigate · Enter select · Esc exit

 /home/me/project

 Load project instructions
 Check: AGENTS.md

 Trust is remembered for this project, including future project config changes.
 Tool approvals follow your permission settings.

  ❯ Trust and continue
    Exit
────────────────────────────────────────────────────────────
`},
		{name: "kimi asks to sign in", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────╮
│                                                          │
│  Sign in to Kimi Code                                    │
│                                                          │
│  Visit the URL below in your browser to authorize:       │
│  https://example.com/device                              │
│                                                          │
│  Verification code:  ABCD-1234                           │
│                                                          │
│  Press Ctrl-C to cancel                                  │
│                                                          │
╰──────────────────────────────────────────────────────────╯

 ⠹ Waiting for authorization…
`},
		{name: "kimi waits for the model", want: domain.AgentWorking, screen: `
 ❯ fix the test

 🌒 · Tip: @: mention files
 ╭─────────────────────────────────────────────────────────╮
 │ >                                                       │
 ╰─────────────────────────────────────────────────────────╯
 kimi-k3  ~/project                       /help: show commands
                                    context: 3% (8.1k/262.1k)
`},
		{name: "kimi working, narrow", want: domain.AgentWorking, screen: `
 🌕
 ╭──────────────────╮
 │ >                │
 ╰──────────────────╯
`},
		{name: "kimi writes its answer", want: domain.AgentWorking, screen: `
 ● The test fails because

 ⠹ Working for 1m 12s · Tip: ! to run a shell command
 ╭─────────────────────────────────────────────────────────╮
 │ >                                                       │
 ╰─────────────────────────────────────────────────────────╯
`},
		{name: "kimi at its prompt", want: domain.AgentIdle, screen: `
 ● Done. The tests pass.

 Worked for 12s · done 3:04 PM
 ╭─────────────────────────────────────────────────────────╮
 │ >                                                       │
 ╰─────────────────────────────────────────────────────────╯
 kimi-k3  ~/project                       /help: show commands
                                    context: 3% (8.1k/262.1k)
`},
		{name: "kimi suggests a prompt", want: domain.AgentIdle, screen: `
 Worked for 12s · done 3:04` + "\u202f" + `PM
 ╭─────────────────────────────────────────────────────────╮
 │ > Now commit it                                         │
 ╰─────────────────────────────────────────────────────────╯
`},
		{name: "kimi just started", want: domain.AgentIdle, screen: `
╭──────────────────────────────────────────────────────────╮
│                                                          │
│  ▐█▛█▛█▌  Welcome to Kimi Code!                          │
│  ▐█████▌  Send /help for help information.               │
│                                                          │
│  Directory: ~/project                                    │
│  Session:   0f1e2d3c                                     │
│  Model:     kimi-k3                                      │
│  Version:   2.11.0                                       │
│                                                          │
╰──────────────────────────────────────────────────────────╯

 ╭─────────────────────────────────────────────────────────╮
 │ >                                                       │
 ╰─────────────────────────────────────────────────────────╯
 kimi-k3  ~/project
                                    context: 0% (0/262.1k)
`},
		// Captured from 2.11.0 in a floe window.
		{name: "kimi just started for the first time", want: domain.AgentIdle, screen: `
 ╭────────────────────────────────────────────────────────────────────────────╮
 │                                                                            │
 │  ▐█▛█▛█▌  Welcome to Kimi Code!                                            │
 │  ▐█████▌  Send /help for help information.                                 │
 │                                                                            │
 │  Directory: ~/project                                                      │
 │  Session:                                                                  │
 │  Model:     stand-in                                                       │
 │  Version:   2.11.0                                                         │
 │                                                                            │
 ╰────────────────────────────────────────────────────────────────────────────╯

   No session yet — one will be created on your first message.

   Kimi Code now starts in fullscreen by default.
   To keep the conversation in your terminal's scrollback, choose Regular in
 /settings → TUI mode.

 ╭────────────────────────────────────────────────────────────────────────────╮
 │ >                                                                          │
 ╰────────────────────────────────────────────────────────────────────────────╯
 stand-in  ~/project  main
                                                                    context: 0%
`},
		{name: "kimi shows all of a file it asks to write", want: domain.AgentBlocked, screen: `
 Preview /srv/repo/hello.go
┌──────────────────────────────────────────────────────────────────────────────┐
│    1  package main                                                           │
│    2                                                                         │
└──────────────────────────────────────────────────────────────────────────────┘
 ↑↓ line  PgUp/PgDn page  g/G top/bot  Q/Esc/Ctrl+E cancel        1-2 / 2 (100%)
`},
		{name: "kimi not signed in", want: domain.AgentNone, screen: `
│  Model:     not set, run /login or /provider             │
│  Version:   2.11.0                                       │
│                                                          │
╰──────────────────────────────────────────────────────────╯
 ╭─────────────────────────────────────────────────────────╮
 │ >                                                       │
 ╰─────────────────────────────────────────────────────────╯
`},
		{name: "kimi with its model picker open", want: domain.AgentNone, screen: `
 Worked for 12s · done 3:04 PM
────────────────────────────────────────────────────────────
 Select a model  (type to search)
 ↑↓ navigate · Enter select · Esc cancel

  ❯ kimi-k3
    kimi-k2.5
────────────────────────────────────────────────────────────
`},
		{name: "kimi with its command menu open", want: domain.AgentNone, screen: `
 Worked for 12s · done 3:04 PM
 ╭─────────────────────────────────────────────────────────╮
 │ > /mo                                                   │
 ╰─────────────────────────────────────────────────────────╯
   model   Switch model
`},
		{name: "kimi asks a question in its answer", want: domain.AgentIdle, screen: `
 ● Run this command?

   1. Approve once
   2. Reject

   Then ↑/↓ select · 1/2 choose · ↵ confirm.

 Worked for 12s · done 3:04 PM
 ╭─────────────────────────────────────────────────────────╮
 │ >                                                       │
 ╰─────────────────────────────────────────────────────────╯
`},
		{name: "kimi was interrupted", want: domain.AgentNone, screen: `
 Interrupted by user
 ╭─────────────────────────────────────────────────────────╮
 │ >                                                       │
 ╰─────────────────────────────────────────────────────────╯
`},
	})
}

// Drawn from the source of the Python program, kimi-cli 1.52.
func TestKimiPythonScreen(t *testing.T) {
	checkScreens(t, harness.Kimi, []screenCase{
		{name: "old kimi asks to run a command", want: domain.AgentBlocked, screen: `
╭─ approval ───────────────────────────────────────────────╮
│  Shell is requesting approval to run command:            │
│                                                          │
│  go test ./...                                           │
│                                                          │
│ → [1] Approve once                                       │
│   [2] Approve for this session                           │
│   [3] Reject                                             │
│   [4] Reject, tell the model what to do instead          │
│                                                          │
│   ▲/▼ select  1/2/3/4 choose  ↵ confirm                  │
╰──────────────────────────────────────────────────────────╯
────────────────────────────────────────────────────────────
agent (kimi-k2.5 ●)  ~/project
`},
		{name: "old kimi asks a question", want: domain.AgentBlocked, screen: `
╭─ question ───────────────────────────────────────────────╮
│ ? Which database should it use?                          │
│                                                          │
│ → [1] Postgres                                           │
│   [2] SQLite                                             │
│   [3] Other                                              │
╰──────────────────────────────────────────────────────────╯
`},
		{name: "old kimi writes its answer", want: domain.AgentWorking, screen: `
⠹ Composing... 3s · 80 tokens

── input ───────────────────────────────────────────────────
`},
		{name: "old kimi thinking", want: domain.AgentWorking, screen: `
Thinking  ..  3s · 120 tokens · 40 tok/s

── input ───────────────────────────────────────────────────
`},
		{name: "old kimi runs a tool", want: domain.AgentWorking, screen: `
⠼ Using Shell (go test ./...)

── input ───────────────────────────────────────────────────
`},
		{name: "old kimi after a turn", want: domain.AgentNone, screen: `
Thought for 3s · 120 tokens
• Used Shell (go test ./...)
• The tests pass. Shall I
  [1] Approve once
  [2] Leave it

── input ───────────────────────────────────────────────────


────────────────────────────────────────────────────────────
agent (kimi-k2.5 ●)  ~/project  ctrl-x: toggle mode
                                              context: 3.0%
`},
	})
}
