package agentscreen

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
		{name: "codex asks to trust a folder, up to 0.150", want: domain.AgentBlocked, screen: `
> You are in /tmp/project

  Do you trust the contents of this directory? Working with untrusted
  contents comes with higher risk of prompt injection.

› 1. Yes, continue
  2. No, quit

  Press enter to continue
`},
		{name: "codex asks the user a question", want: domain.AgentBlocked, screen: `
  Question 1/2 (2 unanswered)
  Which database should it use?

  › 1. Postgres  What the rest uses.
    2. SQLite    A single file.

  tab to add notes | enter to submit answer
  ←/→ to navigate questions | esc to interrupt
`},
		{name: "codex asks a question, with keys of the user's", want: domain.AgentBlocked, screen: `
  Question 1/1 (1 unanswered)
  Why?

  › Type your answer (optional)

  ⌃j to submit answer | f12 to interrupt
`},
		{name: "codex asks whether to skip questions", want: domain.AgentBlocked, screen: `
  Submit with unanswered questions?
  2 unanswered questions

  › 1. Proceed  Submit with 2 unanswered questions
    2. Go back  Return to the first unanswered question

  Press enter to confirm or esc to go back
`},
		{name: "codex passes on a server's question", want: domain.AgentBlocked, screen: `
  Field 1/1
  Allow this request?
  › 1. Allow                   Run the tool and continue
    2. Allow for this session  Run the tool and remember this choice for this session
    3. Cancel                  Cancel this tool call


  enter to submit | esc to cancel
`},
		{name: "codex passes on a server's form", want: domain.AgentBlocked, screen: `
  Field 1/1 (1 required unanswered)
  Server: deployments

  Confirm
  › 1. True
    2. False

  enter to submit | f6 to decline | esc to cancel
`},
		{name: "codex has a plan", want: domain.AgentBlocked, screen: `
  Implement this plan?


› 1. Yes, implement this plan          Switch to Default and start coding
  2. Yes, clear context and implement  Fresh thread with this plan
  3. No, stay in Plan mode             Continue planning with the model

  enter select · esc back
`},
		{name: "codex needs something done in the browser", want: domain.AgentBlocked, screen: `
  Google Calendar

  Reconnect Google Calendar on ChatGPT.

  URL
  https://example.com/apps/calendar

  Sign in to this app in your browser, then return here.


› 1. Open sign-in URL
  2. Back
  tab / ↑ ↓ move · enter select · esc close
`},
		{name: "codex waits for the user to verify", want: domain.AgentBlocked, screen: `
Waiting for verification…

Server: deployments

Approve deploying the release?

Press esc to cancel this request
`},
		{name: "codex offers another model", want: domain.AgentBlocked, screen: `
  Approaching rate limits
  Switch to gpt-6-luna for lower credit usage?


› 1. Switch to gpt-6-luna
  2. Keep current model
  3. Keep current model (never show again)

  enter select · esc back
`},
		{name: "codex offers an update", want: domain.AgentBlocked, screen: `
  Update available · 0.180.0 → 0.181.0
  Release notes: https://github.com/openai/codex/releases/latest

› 1. Update now (runs npm install -g @openai/codex)
  2. Skip
  3. Skip until next version

  enter continue · esc skip
`},
		{name: "codex asks where to resume", want: domain.AgentBlocked, screen: `
  Working directory · resume
  Session = latest cwd recorded in the resumed session
  Current = your current working directory

› 1. Use session directory (/tmp/one)
  2. Use current directory (/tmp/two)

  enter continue · esc use session · ⌃c quit
`},
		{name: "codex introduces a model", want: domain.AgentBlocked, screen: `
  Codex just got an upgrade. Introducing gpt-6-luna.

› 1. Try new model
  2. Use existing model

  enter/esc confirm · ⌃c quit
`},
		{name: "codex working in a narrow window", want: domain.AgentWorking, screen: `
• Working (esc to stop)

› Ask Codex to do anythin

  gpt-5 default · /…
`},
		{name: "codex working in its narrowest", want: domain.AgentWorking, screen: `
• Work… (esc: stop)

› Ask Codex
`},
		{name: "codex working, in Vim mode", want: domain.AgentWorking, screen: `
• Working (1m 02s • esc twice to interrupt)

› Ask Codex to do anything

  gpt-5 default · /tmp/project
`},
		{name: "codex working, with a key of the user's", want: domain.AgentWorking, screen: `
• Working (5s • f12 to interrupt)

› Ask Codex to do anything

  gpt-5 default · /tmp/project
`},
		{name: "codex asks a question in its answer", want: domain.AgentIdle, screen: `
• Shall I implement this plan?

  1. Yes, implement this plan as it is
  2. No, change the second step first

  Press enter to submit answers in the form.

› Ask Codex to do anything

  gpt-5 default · /tmp/project
`},
	})
}

// Only a rule that matches can correct what an agent reports, so floe must know
// Codex's prompt for what it is, and take no menu for it.
func TestCodexAtItsPromptIsSure(t *testing.T) {
	for screen, want := range map[string]bool{
		"› Ask Codex to do anything\n\n  gpt-5 default · /tmp/project\n  ? for shortcuts":                true,
		"› half typed\n\n  gpt-6.3-astra xhigh · ~/code\n":                                               true,
		"  Select Model and Effort\n\n› 1. GPT-6.3 Astra\n  2. GPT-6.2 Sol\n\n  enter select · esc back": false,
		// Setting up the line that tells it is at its prompt.
		"  Configure Status Line\n› [x] current-dir\n\n  gpt-5 default · /tmp/project\n  space toggle · enter save · esc cancel": false,
	} {
		if state, matched := rulesOf("codex").read(strings.Split(screen, "\n"), "project"); state != domain.AgentIdle || matched != want {
			t.Errorf("state = %v, matched = %v, want idle, %v, on:\n%s", state, matched, want, screen)
		}
	}
}
