package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

func TestDevinScreen(t *testing.T) {
	checkScreens(t, harness.Devin, []screenCase{
		{name: "devin at its prompt", want: domain.AgentIdle, screen: `
 The tests pass.

──────────────────────────────────────────────────────────────────
❭ Ask Devin to build features, fix bugs, or work on your code
──────────────────────────────────────────────────────────────────
SWE-2 · Normal                                      Context: 4%
`},
		{name: "devin at its prompt in a narrow window", want: domain.AgentIdle, screen: `
──────────────────────
❭ Ask Devin to build
  features, fix bugs,
  or work on your code
──────────────────────
SWE-2 · Normal
`},
		{name: "devin with a half typed prompt", want: domain.AgentNone, screen: `
──────────────────────────────────────────────────────────────────
❭ now fix the
──────────────────────────────────────────────────────────────────
SWE-2 · Normal                                      Context: 4%
`},
		{name: "devin working", want: domain.AgentWorking, screen: `
⣄⠀ Running tools · 5m 52s (esc twice to interrupt)

──────────────────────────────────────────────────────────────────
❭ Guide Devin while it works
──────────────────────────────────────────────────────────────────
SWE-2 · Normal                                      Context: 4%
`},
		{name: "an older devin working with a draft", want: domain.AgentWorking, screen: `
⠀⡆ Thinking · 3s (esc to interrupt)

──────────────────────────────────────────────────────────────────
❭ and then
──────────────────────────────────────────────────────────────────
`},
		{name: "devin working without a hint", want: domain.AgentWorking, screen: `
──────────────────────────────────────────────────────────────────
❭ Guide Devin while it works
──────────────────────────────────────────────────────────────────
`},
		{name: "devin with queued messages", want: domain.AgentWorking, screen: `
──────────────────────────────────────────────────────────────────
❭ Press Enter to send queued messages now
──────────────────────────────────────────────────────────────────
`},
		{name: "devin asks to run a command", want: domain.AgentBlocked, screen: `
⏺ Running command
└ $ npm install left-pad

❭ 1 Yes  (Approve once)
  2 Yes, allow ` + "`npm install`" + ` commands
  3 Yes, always allow ` + "`npm install`" + ` commands in ` + "`shop`" + `
  4 Yes, always allow ` + "`npm install`" + ` commands in all projects
  5 Yes, switch to bypass mode
  6 Edit command
  7 Describe change to command
  8 No
↑↓ select · ↵ confirm · esc cancel
`},
		{name: "devin asks with a scope", want: domain.AgentBlocked, screen: `
⏺ Running command
└ $ npm install left-pad

❭ Allow
  Bypass mode
  Deny
↑↓ select · ←→ 1-4 scope · e edit · ↵ confirm · esc
cancel
`},
		{name: "devin asks to approve a plan", want: domain.AgentBlocked, screen: `
❭ 1 Yes, implement plan and accept edits
  2 Yes, implement plan and bypass permissions
  3 No, plan needs changes
↑↓ select · ↵ confirm · esc cancel
`},
		{name: "devin asks a question", want: domain.AgentBlocked, screen: `
── Database ──────────────────────────────────────────────────────
  Which database?
  ❭ 1 SQLite
      One file
    2 Postgres
      A server
      Other (type your own)
──────────────────────────────────────────────────────────────────
↑↓ navigate · ↵ select · ? help me out · esc cancel
? Not ready to answer, help me out!
`},
		{name: "devin asks to trust a folder", want: domain.AgentBlocked, screen: `
 ✱ Do you trust the authors of this directory?
   For security, devin should not be run in directories with untrusted content.

 ~/code/shop

 ❭ 1 Yes, trust
   2 No, exit
`},
		{name: "devin's answer quotes a question", want: domain.AgentIdle, screen: `
 Do you want me to go on?
 1 Yes  (Approve once)
 2 No
 Then pick one: ↵ confirm.

──────────────────────────────────────────────────────────────────
❭ Ask Devin to build features, fix bugs, or work on your code
──────────────────────────────────────────────────────────────────
SWE-2 · Normal                                      Context: 4%
`},
		{name: "an old dialog above devin's prompt", want: domain.AgentNone, screen: `
❭ 1 Yes  (Approve once)
  2 No
↑↓ select · ↵ confirm · esc cancel

──────────────────────────────────────────────────────────────────
❭ Ask Devin to build features, fix bugs, or work on your code
──────────────────────────────────────────────────────────────────
`},
		{name: "devin's model picker", want: domain.AgentNone, screen: `
  Select a model
❭ SWE-2
  GPT-6.2 Sol
↑↓ select · ↵ confirm · esc cancel
`},
	})
}
