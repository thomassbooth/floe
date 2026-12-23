package terminal

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// From its TUI's snapshot tests, unless said otherwise.
func TestCodexScreen(t *testing.T) {
	checkScreens(t, harness.Codex, []screenCase{
		{name: "codex at its prompt", want: domain.AgentIdle, screen: `
• Done. The tests pass.

› Ask Codex to do anything

  gpt-5 default · /tmp/project
  ? for shortcuts
`},
		{name: "codex working", want: domain.AgentWorking, screen: `
• 1

• Working (0s • esc to interrupt)


› Ask Codex to do anything

  gpt-5 default · /tmp/project
  ? for shortcuts
`},
		{name: "codex asks to run a command", want: domain.AgentBlocked, screen: `
  Would you like to run the following command?

  $ cargo test

› 1. Yes, proceed (y)
  2. Yes, and don't ask again for this command in this session (a)
  3. No, and tell Codex what to do differently (esc)

  Press enter to confirm or esc to cancel
`},
		{name: "codex asks for network access", want: domain.AgentBlocked, screen: `
  Do you want to approve network access to "example.com"?

  Reason: network request blocked



› 1. Yes, just this once (y)
  2. Yes, and allow this host for this conversation (a)
  3. Yes, and allow this host in the future (p)
  4. No, and tell Codex what to do differently (esc)
`},
		{name: "codex waits, by its title", title: "Action Required - project", want: domain.AgentBlocked, screen: `
› Ask Codex to do anything
`},
		{name: "codex after an approval", want: domain.AgentIdle, screen: `
✔ You approved codex to run echo hello world this time

• Ran echo hello world
  └ hello world

› Ask Codex to do anything
`},
		{name: "codex asks to sign in", want: domain.AgentBlocked, screen: `
  Welcome to Codex, OpenAI's
command-line coding agent

  Choose how you want to use Codex.

> 1. Sign in with ChatGPT
  2. Sign in with Device Code
  3. Sign in another way
  Press enter to continue
`},
		{name: "codex asks to trust a folder", want: domain.AgentBlocked, screen: `
  Folder access

  Trust this folder? Codex can read,
  edit, and run files here, subject
  to your permission settings.

  Folder settings can run code
  automatically, even without a
  model request. Continue only if
  you trust these files. Your trust
  decision will be saved.
`},
		{name: "codex asks to trust hooks", want: domain.AgentBlocked, screen: `
  Hooks need review
  10 hooks are new or changed.
  Hooks can run outside the sandbox
  after you trust them.
› 1. Review hooks
  2. Trust all and continue
  3. Continue without trusting (hooks
  enter confirm · esc skip
`},
	})
}

// Only a screen that is sure corrects what an agent reports, so floe must know
// Codex's prompt for what it is, and take no menu for it.
func TestCodexAtItsPromptIsSure(t *testing.T) {
	for screen, want := range map[string]bool{
		"› Ask Codex to do anything\n\n  gpt-5 default · /tmp/project\n  ? for shortcuts":                true,
		"› half typed\n\n  gpt-6.3-astra xhigh · ~/code\n":                                               true,
		"  Select Model and Effort\n\n› 1. GPT-6.3 Astra\n  2. GPT-6.2 Sol\n\n  enter select · esc back": false,
	} {
		if state, sure := agentState("codex", strings.Split(screen, "\n"), "project"); state != domain.AgentIdle || sure != want {
			t.Errorf("state = %v, sure = %v, want idle, %v, on:\n%s", state, sure, want, screen)
		}
	}
}
