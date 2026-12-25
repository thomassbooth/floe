package agentscreen

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// claudeIdle is the bottom of Claude Code 2.1.332's screen at its prompt,
// as captured in a floe pane.
const claudeIdle = `
 ▐▛███▛█   Claude Code v2.1.332
▝▜██████▀  Opus 5.5 · API Usage Billing
 ▝▝   ▝▝   ~/src/project




                      Not logged in · run /login · Update available · run brew upgrade claude-code
────────────────────────────────────────────────────────────────────────────────────────────────────
❯
────────────────────────────────────────────────────────────────────────────────────────────────────
  Opus 5.5 · ctx 0%
  ⏵⏵ auto mode on (shift+tab to cycle) · install gh for PR status · ← for agents
`

func TestClaudeScreen(t *testing.T) {
	checkScreens(t, harness.Claude, []screenCase{
		// Claude Code 2.1.355 at its very first start, as captured in a floe pane.
		{name: "claude asks for a theme", want: domain.AgentBlocked, screen: `
 Let's get started.
 Choose the text style that looks best with your terminal
 To change this later, run /theme
 ❯ ✔ Auto (match terminal)
     Dark mode
     Light mode
     Dark mode (colorblind-friendly)
     Light mode (colorblind-friendly)
     Dark mode (ANSI colors only)
     Light mode (ANSI colors only)
 ╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌
  1  function greet() {
  2 -  console.log("Hello, World!");
  2 +  console.log("Hello, Claude!");
  3  }
 ╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌
 ↑/↓ to navigate · enter to continue · ctrl+t to disable highlighting
`},
		{name: "claude at its prompt", title: "✳ Claude Code", want: domain.AgentIdle, screen: claudeIdle},
		{name: "claude asks to trust a folder", want: domain.AgentBlocked, screen: `
────────────────────────────────────────────────────────────────────────────────────────────────────
 Accessing workspace:

 /private/var/folders/qw/T/TestZZCapture3797617633/001

 Quick safety check: Is this a project you created or one you trust? (Like your own code, a
 well-known open source project, or work from your team). If not, take a moment to review what's in
 this folder first.

 Claude Code'll be able to read, edit, and execute files here.

 Security guide

 ❯ No, exit
   Yes, I trust this folder

 Enter to confirm · Esc to cancel
`},
		{name: "claude asks to run a command", want: domain.AgentBlocked, screen: `
⏺ I'll list the files first.

────────────────────────────────────────────────────────────────────────────
 Bash command

   ls -la

   List the files in the project

 Do you want to proceed?
 ❯ 1. Yes
   2. Yes, and don't ask again for ls commands in /Users/me/src/project
   3. No, and tell Claude what to do differently (esc)

 Esc to cancel · Tab to amend · ctrl+e to explain
`},
		{name: "claude asks to edit a file, boxed", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────────────╮
│ Edit file                                                        │
│ ╭──────────────────────────────────────────────────────────────╮ │
│ │ main.go                                                      │ │
│ │                                                              │ │
│ │  3 -   fmt.Println("hi")                                     │ │
│ │  3 +   fmt.Println("hello")                                  │ │
│ ╰──────────────────────────────────────────────────────────────╯ │
│ Do you want to make this edit to main.go?                        │
│   1. Yes                                                         │
│ ❯ 2. Yes, and don't ask again this session (shift+tab)           │
│   3. No, and tell Claude what to do differently (esc)            │
╰──────────────────────────────────────────────────────────────────╯
`},
		{name: "claude asks to leave plan mode, wrapped", want: domain.AgentBlocked, screen: `
 Claude has written up a plan and is ready to execute. Would you like
 to proceed?

 ❯ 1. Yes, and auto-accept edits
   2. Yes, and manually approve edits
   3. No, keep planning
`},
		{name: "claude asks the user a question", want: domain.AgentBlocked, screen: `
 ☐ Database

 Which database should the service use?

 ❯ 1. Postgres
      Relational, what the rest of the stack uses
   2. SQLite
      A single file, simplest to run
   3. Type something.

 Enter to select · ↑/↓ to navigate · Esc to cancel
`},
		{name: "claude asks one of several questions, small", title: "✳ Pick a library", want: domain.AgentBlocked, screen: `
  Ask  Library   Features   Submit

  │ Which library should we use?
  ❯ 1. Alpha
  +2 more options
  ←/→ to switch · enter to select · esc to cancel
`},
		{name: "claude has a plan, since 2.1.337", title: "✳ Plan the change", want: domain.AgentBlocked, screen: `
 Ready to code?

 Would you like to proceed?

 ❯ 1. Yes, clear context (12% used) and auto-accept edits
   2. Yes, auto-accept edits
   3. No, keep planning
`},
		{name: "claude asks to plan first", want: domain.AgentBlocked, screen: `
 Enter plan mode?

 ❯ 1. Yes, enter plan mode
   2. No
`},
		{name: "claude asks to run a workflow", want: domain.AgentBlocked, screen: `
 Run a dynamic workflow?

 This dynamic workflow will spin up multiple subagents across the following phases:

 ❯ 1. Yes, run it
   2. View workflow summary
   3. No
`},
		{name: "claude has a question that waits for a draft", title: "✳ Change the API", want: domain.AgentBlocked, screen: `
⏺ I will ask first.

      Claude has a question for you. It shows once you send or clear what you're typing.
────────────────────────────────────────────────────────────────────────────
❯ half typed
────────────────────────────────────────────────────────────────────────────
  ⏸ manual mode on
`},
		{name: "claude asks to trust a folder, newer", want: domain.AgentBlocked, screen: `
 /tmp/project

 Quick safety check: is this a project you created or one you trust?

 ❯ No, exit
   Yes, I trust this folder
`},
		{name: "claude's answer ends in a question", title: "✳ Change the API", want: domain.AgentIdle, screen: `
⏺ That is the plan. Would you like to go on?

  1. Yes, with tests
  2. No

────────────────────────────────────────────────────────────────────────────
❯
────────────────────────────────────────────────────────────────────────────
  ? for shortcuts
`},
		{name: "claude thinking", want: domain.AgentWorking, screen: `
> fix the failing test

✻ Thinking… (12s · ↑ 1.2k tokens · esc to interrupt)

────────────────────────────────────────────────────────────────────────────
❯
────────────────────────────────────────────────────────────────────────────
  ? for shortcuts
`},
		{name: "claude working, hint in the footer", want: domain.AgentWorking, screen: `
⏺ Bash(go test ./...)
  ⎿  Running…

✶ Testing… (3s · ↓ 210 tokens)

────────────────────────────────────────────────────────────────────────────
❯
────────────────────────────────────────────────────────────────────────────
  ⏵⏵ auto mode on (shift+tab to cycle) · esc to interrupt
`},
		{name: "claude working, spinner only", want: domain.AgentWorking, screen: `
✢ Pondering… (41s)

────────────────────────────────────────────────────────────────────────────
❯
────────────────────────────────────────────────────────────────────────────
`},
		{name: "claude working by its title", title: "⠂ Claude Code", want: domain.AgentWorking, screen: claudeIdle},
		{name: "claude working by its newer title", title: "◐ Fix the test", want: domain.AgentWorking, screen: claudeIdle},
		{name: "claude asks a question in its answer", want: domain.AgentIdle, screen: `
⏺ Before I change the API, do you want to keep the old endpoint?

  1. Yes - keep it, marked deprecated
  2. No - remove it now

────────────────────────────────────────────────────────────────────────────
❯
────────────────────────────────────────────────────────────────────────────
  ? for shortcuts
`},
		{name: "claude after a prompt was answered", want: domain.AgentIdle, screen: `
⏺ Bash(ls -la)
  ⎿  total 8
     drwxr-xr-x  3 me  staff   96 Dec 21 10:00 .
     -rw-r--r--  1 me  staff  120 Dec 21 10:00 main.go

⏺ There is one file, main.go.

────────────────────────────────────────────────────────────────────────────
❯ do you want to proceed?
────────────────────────────────────────────────────────────────────────────
  ? for shortcuts
`},
		{name: "an empty screen", want: domain.AgentIdle, screen: ``},
	})
}

// claudeInterrupted is the bottom of Claude Code 2.1.332's screen after
// escape cut a turn short, as captured in a floe pane.
const claudeInterrupted = `
  sixty-five
  sixty-six
  sixty-
  ⎿  Interrupted · What should Claude do instead?
                                                     Update available · run brew upgrade claude-code
────────────────────────────────────────────────────────────────────────────────────────────────────
❯
────────────────────────────────────────────────────────────────────────────────────────────────────
  Opus 5.5 · ctx 4% · 5h 98% · 7d 75%
  ⏸ manual mode on
`

// claudeAsksToRun is Claude Code 2.1.332 asking to run a command, as
// captured in a floe pane. It titles itself idle meanwhile.
const claudeAsksToRun = `
  ⎿  $ rm -rf /tmp/build
────────────────────────────────────────────────────────────────────────────────────────────────────
 Bash command
 Delete the build directory
╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌
 rm -rf /tmp/build
╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌
 Do you want to proceed?
 ❯ 1. Yes
   2. Yes, and always allow access to /tmp from this project
   3. Yes, and switch to auto mode · auto mode handles these prompts for you
   4. No
 Esc to cancel · Tab to amend
`

// A matched state overrides what the agent reported, so Claude Code must
// never be surely idle while it asks, even in an unknown dialog.
func TestClaudeIsSurelyIdleOnlyAtRest(t *testing.T) {
	cases := []struct {
		name, title, screen string
		want                domain.AgentState
		sure                bool
	}{
		{"at its prompt", "✳ Claude Code", claudeIdle, domain.AgentIdle, true},
		{"interrupted", "✳ Count to 3000", claudeInterrupted, domain.AgentIdle, true},
		{"its answer asks a question", "✳ Change the API", "⏺ Do you want to keep the old endpoint?\n❯\n  ? for shortcuts", domain.AgentIdle, true},
		{"asking to run a command", "✳ Count to 3000", claudeAsksToRun, domain.AgentBlocked, true},
		{"in a dialog floe does not know", "✳ Claude Code", " Pick a colour\n ❯ Red\n   Blue\n Esc to cancel", domain.AgentIdle, false},
		{"working", "◐ Count to 3000", claudeIdle, domain.AgentWorking, true},
		{"a question waits for a draft", "✳ Change the API", "      Claude has a question for you. It shows once you send or clear what you're typing.\n❯ half typed\n", domain.AgentBlocked, true},
		{"without a title", "", claudeInterrupted, domain.AgentIdle, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rows := strings.Split(strings.TrimPrefix(c.screen, "\n"), "\n")
			if got, sure := agentState("claude", rows, c.title); got != c.want || sure != c.sure {
				t.Errorf("state = %v, sure = %v; want %v, %v", got, sure, c.want, c.sure)
			}
		})
	}
}
