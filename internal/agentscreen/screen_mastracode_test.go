package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

const mastraCodePrompt = `
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 →
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · anthropic/claude-opus-4-6 12s ✓ · 12.3k/200k 6% · ~/project (main)
`

func TestMastraCodeScreen(t *testing.T) {
	checkScreens(t, harness.MastraCode, []screenCase{
		{name: "at its prompt", want: domain.AgentIdle, screen: `
  Done. The tests pass.

  5m idle` + mastraCodePrompt},
		{name: "half typed", want: domain.AgentNone, screen: `
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 → fix the
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · claude-opus-4-6
`},
		{name: "works", want: domain.AgentWorking, screen: `
 • working   1m 12s · 40 tok/s · esc to interrupt` + mastraCodePrompt},
		{name: "thinks, in a narrow window", want: domain.AgentWorking, screen: `
 • thinking 12s · e` + mastraCodePrompt},
		{name: "judges a goal", want: domain.AgentWorking, screen: `
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 →
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 judge · openai/gpt-5 · ~/project
`},
		{name: "asks for approval", want: domain.AgentBlocked, screen: `
  $ rm -rf dist

 • working   12s · esc to interrupt
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 Allow?   y yes  ·  a always allow Execute  ·  Y YOLO  ·  n no
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · claude-opus-4-6
`},
		{name: "asks for approval in a narrow window", want: domain.AgentBlocked, screen: `
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 Allow?
 y yes
 a always allow Execute
 Y YOLO  ·  n no
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
`},
		{name: "asks for approval, in version 0.44", want: domain.AgentBlocked, screen: `
  ⚠ Tool Approval Required

  Tool: execute_command
  Category: Execute

  Arguments:
    command: rm -rf dist

  Allow? yes  no  always allow execute  Yolo
`},
		{name: "asks to approve a plan", want: domain.AgentBlocked, screen: `
▎   1. Write the tests
▎
▎   Approve the plan or request changes below
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 → Approve          switch to Build mode and implement
   Request changes  reject and give feedback in chat

 Esc to reject
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
`},
		{name: "asks to approve a plan, in version 0.44", want: domain.AgentBlocked, screen: `
│ →   Approve — switch to Build mode and implement               │
│     Use as /goal — switch to Build mode and pursue this plan   │
│     Request changes — reject and provide feedback via chat     │
│                                                                │
│ Up/Down navigate  Enter select  Esc reject                     │
`},
		{name: "asks a question", want: domain.AgentBlocked, screen: `
▎ Which database should the service use?
▎ Pick an answer below
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 → Postgres  What the rest of the stack uses
   SQLite
   ✎ Custom response...

 Enter to select · Esc to skip
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
`},
		{name: "asks a question to type an answer to", want: domain.AgentBlocked, screen: `
▎ Which name should it have?
▎ Type your answer below · Esc to skip
` + mastraCodePrompt},
		{name: "asks a question, in version 0.44", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────────╮
│ Which name should it have?                                   │
│ >                                                            │
│ Enter to submit · Shift+Enter/\+Enter for new line · Esc to skip │
╰──────────────────────────────────────────────────────────────╯
`},
		{name: "asks to trust a folder", want: domain.AgentBlocked, screen: `
  Trust project?
  This folder can load the following:

  MCP servers  ·  .mastracode/mcp.json
    docs  →  npx docs-mcp

  ────────────────────────────────────────
  → Trust this folder
    Don't load

  Enter saves your choice. Run /trust to change it.
  ↑↓ Select   Enter Confirm   Esc Skip once
`},
		{name: "asks to sign in", want: domain.AgentBlocked, screen: `
  Authentication

  Log in with an AI provider to use your subscription,
  or skip if you have API keys configured as environment variables.

  → Anthropic
    OpenAI

  ↑↓ navigate · Enter select · Esc skip
`},
		{name: "a menu is open", want: domain.AgentNone, screen: `
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 › select model

 → anthropic/claude-opus-4-6
   openai/gpt-5
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 build · claude-opus-4-6
`},
		{name: "an answer with a question, after a plan", want: domain.AgentIdle, screen: `
▎   ✗ Changes requested · Send a message with your revision feedback

  Do you want me to go on?

  1. Yes, always allow it
  2. No` + mastraCodePrompt},
	})
}
