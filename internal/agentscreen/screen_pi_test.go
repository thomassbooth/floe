package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

const piFooter = `
~/project (main)
↑12k ↓3.4k R80k CH87.0% $0.123 12.3%/200k (auto)             claude-opus • high
`

func TestPiScreen(t *testing.T) {
	checkScreens(t, harness.Pi, []screenCase{
		{name: "at its prompt", want: domain.AgentIdle, screen: `
 Done. The tests pass.


────────────────────────────────────────────────────────────────────────────────

────────────────────────────────────────────────────────────────────────────────` + piFooter},
		{name: "just compacted, with an extension's status", want: domain.AgentIdle, screen: `
────────────────────────────────────────────────────────────────────────────────

────────────────────────────────────────────────────────────────────────────────
~/project
?/200k (auto)                                                        claude-opus
plan mode off
`},
		{name: "half typed", want: domain.AgentNone, screen: `
────────────────────────────────────────────────────────────────────────────────
fix the
────────────────────────────────────────────────────────────────────────────────` + piFooter},
		{name: "works", want: domain.AgentWorking, screen: `
 I'll run the tests.

── ⠹ Working ───────────────────────────────────────────────────────────────────

────────────────────────────────────────────────────────────────────────────────` + piFooter},
		{name: "works in a tiny window", want: domain.AgentWorking, screen: `
───⠹────

────────
~/pro...
12.3%...
`},
		{name: "works, before version 1", want: domain.AgentWorking, screen: `
 ⠹ Working...

────────────────────────────────────────────────────────────────────────────────

────────────────────────────────────────────────────────────────────────────────` + piFooter},
		{name: "tries again", want: domain.AgentWorking, screen: `
 ⠹ Retrying (1/3) in 2s... (escape to cancel)

────────────────────────────────────────────────────────────────────────────────

────────────────────────────────────────────────────────────────────────────────` + piFooter},
		{name: "asks to trust a folder", want: domain.AgentBlocked, screen: `
────────────────────────────────────────────────────────────────────────────────

 Trust project folder?
 /Users/me/project

 This allows pi to load .pi settings and resources, install missing project
 packages, and execute project extensions.

 → Trust
   Trust (this session only)
   Do not trust

 ↑↓ navigate  enter select  escape/ctrl+c cancel

────────────────────────────────────────────────────────────────────────────────
`},
		{name: "an extension asks, in a narrow window", want: domain.AgentBlocked, screen: `
──────────────────────────────
 Dangerous command
 rm -rf dist

 → Yes
   No

 ↑↓ navigate  enter select
 escape/ctrl+c cancel

──────────────────────────────` + piFooter},
		{name: "an extension asks for a line", want: domain.AgentBlocked, screen: `
────────────────────────────────────────────────────────────────────────────────
 Name of the branch?

> 

 enter submit  escape/ctrl+c cancel

────────────────────────────────────────────────────────────────────────────────` + piFooter},
		{name: "an extension asks for a text", want: domain.AgentBlocked, screen: `
────────────────────────────────────────────────────────────────────────────────
 Edit the plan

 1. Write the tests

 enter submit  shift+enter/ctrl+j newline  escape/ctrl+c cancel  ctrl+g external editor

────────────────────────────────────────────────────────────────────────────────` + piFooter},
		{name: "sets up", want: domain.AgentBlocked, screen: `
 Share anonymous usage data?

 → Yes
   No

 ↑↓ navigate  enter finish  escape/ctrl+c skip setup

────────────────────────────────────────────────────────────────────────────────
`},
		{name: "signs in", want: domain.AgentBlocked, screen: `
────────────────────────────────────────────────────────────────────────────────
 Login to Anthropic

 Paste the authorization code:
>
 (escape/ctrl+c to cancel, enter to submit)
────────────────────────────────────────────────────────────────────────────────` + piFooter},
		{name: "a menu is open", want: domain.AgentNone, screen: `
────────────────────────────────────────────────────────────────────────────────

>

→ claude-opus [anthropic] ✓
  gpt-5 [openai]

  Enter to select · Ctrl+S to set as default · Escape/Ctrl+C to cancel

────────────────────────────────────────────────────────────────────────────────` + piFooter},
		{name: "an answer with a question", want: domain.AgentIdle, screen: `
 Trust project folder? Select one and press enter to submit:

 1. Yes
 2. No

 ────────────────────────────────────────────────────────────────────────────

────────────────────────────────────────────────────────────────────────────────

────────────────────────────────────────────────────────────────────────────────` + piFooter},
		{name: "two rules in an answer above a prompt half typed", want: domain.AgentNone, screen: `
 ────────────────────────────────────────────────────────────────────────────

 ────────────────────────────────────────────────────────────────────────────

────────────────────────────────────────────────────────────────────────────────
12%/3
────────────────────────────────────────────────────────────────────────────────` + piFooter},
	})
}
