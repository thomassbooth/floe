package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

func TestAntigravityScreen(t *testing.T) {
	checkScreens(t, harness.Antigravity, []screenCase{
		{name: "antigravity at its prompt", want: domain.AgentNone, screen: `
  The tests pass.

──────────────────────────────────────────────────────────────────
>
──────────────────────────────────────────────────────────────────
? for shortcuts                       auto · Gemini 4 Argon · high
`},
		{name: "antigravity working", want: domain.AgentWorking, screen: `
⣾ Running command... 18s

──────────────────────────────────────────────────────────────────
>
──────────────────────────────────────────────────────────────────
esc to cancel                         auto · Gemini 4 Argon · high
`},
		{name: "antigravity working without its hint", want: domain.AgentWorking, screen: `
⣾ Weighing two ways to store tickets

──────────────────────────────────────────────────────────────────
>
──────────────────────────────────────────────────────────────────
? for shortcuts                       auto · Gemini 4 Argon · high
`},
		{name: "antigravity asks to run a command", want: domain.AgentBlocked, screen: `
Requesting permission for:
   df -h

Run this command?
  1. Yes, run command
  2. Yes, and always allow in this conversation for commands that start with 'df'
  3. Yes, and always allow for commands that start with 'df' (Persist to settings.json)
> 4. No, cancel

  ↑/↓ Navigate · tab Amend · ctrl+g edit/expand command
esc to cancel                         auto · Gemini 4 Argon · high
`},
		{name: "an older antigravity asks to run a command", want: domain.AgentBlocked, screen: `
Requesting permission for:
   npm test

Do you want to proceed?
> 1. Yes
  2. Yes, and always allow in this conversation for commands that start
  with 'npm test'
  3. Yes, and always allow for commands that start with 'npm test'
  (Persist to settings.json)
  4. No
`},
		{name: "antigravity asks to edit a file, only its footer in reach", want: domain.AgentBlocked, screen: `
  ↑/↓ Navigate · tab Amend · f full diff
esc to cancel
`},
		{name: "antigravity asks a question", want: domain.AgentBlocked, screen: `
Question
──────────────────────────────────────────────────────────────────

Question 1/1: Which database?

> 1. (Recommended) SQLite
  2. Postgres
  3. Write-in...

  ↑/↓ Navigate · enter Select · esc Skip
                                      auto · Gemini 4 Argon · high
`},
		{name: "antigravity asks for several answers", want: domain.AgentBlocked, screen: `
  1. [x] SQLite
  2. [ ] Postgres
  3. Write-in...

  ↑/↓ Navigate · space Toggle · enter Submit · esc Skip
`},
		{name: "antigravity asks to trust a folder", want: domain.AgentBlocked, screen: `
Accessing workspace:

/Users/me/shop

Do you trust the contents of this project?

Antigravity CLI requires permission to read, edit, and execute files here.

> Yes, I trust this folder
  No, exit

  ↑/↓ Navigate · enter Confirm
`},
		{name: "antigravity asks to sign in", want: domain.AgentBlocked, screen: `
Select login method:
> 1. Google OAuth
  2. Use a Google Cloud project

[Use arrow keys to navigate, Enter to select]
`},
		{name: "antigravity's subagent asks", want: domain.AgentBlocked, screen: `
┃ self needs approval for Bash
┃ ────────────────────────────────────────────────────────────────
┃ ● Bash(free -m)
┃
┃ ctrl+k approve · alt+j manage

──────────────────────────────────────────────────────────────────
>
──────────────────────────────────────────────────────────────────
? for shortcuts                       auto · Gemini 4 Argon · high
`},
		{name: "antigravity's answer quotes a question", want: domain.AgentNone, screen: `
  Do you want to proceed?
  1. Yes
  2. Yes, and always allow it
  3. No

──────────────────────────────────────────────────────────────────
>
──────────────────────────────────────────────────────────────────
? for shortcuts                       auto · Gemini 4 Argon · high
`},
		{name: "an old dialog above antigravity's prompt", want: domain.AgentNone, screen: `
> 1. (Recommended) SQLite
  2. Postgres
  ↑/↓ Navigate · enter Select · esc Skip

──────────────────────────────────────────────────────────────────
>
──────────────────────────────────────────────────────────────────
? for shortcuts                       auto · Gemini 4 Argon · high
`},
		{name: "antigravity's command menu", want: domain.AgentNone, screen: `
──────────────────────────────────────────────────────────────────
> /mo
──────────────────────────────────────────────────────────────────
> /model      Pick a model
  /mcp        Manage MCP servers
  ↑/↓ Navigate · enter Select · tab Complete
`},
		{name: "antigravity shows its context usage", want: domain.AgentNone, screen: `
──────────────────────────────────────────────────────────────────
>
──────────────────────────────────────────────────────────────────
└ Context Usage
  ↑/↓ Scroll · pgup/pgdown Page · esc Close
                                      auto · Gemini 4 Argon · high
`},
	})
}
