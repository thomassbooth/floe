package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

const clineFooter = `
 claude-sonnet-5.5 ██████ (12,345) $0.04                    ○ Plan ● Act (Tab)
 project (main) | 2 files +10 -3
 ⏵⏵ Auto-approve all enabled (Shift+Tab)
`

const clineAtRest = `
────────────────────────────────────────────────────────────────────────────────
❯ Ask anything...
────────────────────────────────────────────────────────────────────────────────` + clineFooter

const clineHome = `
                             What can I do for you?

         Use / for slash commands, @ for file mentions, Ctrl+P for menu

      ────────────────────────────────────────────────────────────────────
      ❯ What can I do for you?
      ────────────────────────────────────────────────────────────────────

       claude-sonnet-5.5 (0)                          ○ Plan ● Act (Tab)
       project (main)
       ⏵⏵ Auto-approve all enabled (Shift+Tab)
`

// Drawn as the source of 3.0.77 has it, unless said otherwise.
func TestClineScreen(t *testing.T) {
	checkScreens(t, harness.Cline, []screenCase{
		{name: "cline asks to run a command", want: domain.AgentBlocked, screen: `
 Cline needs permission

 Approve tool call?

 run_commands

   $ rm -rf build

  [y] Approve   [n] Deny
` + clineFooter},
		{name: "cline asks to run a command, in a dialog", want: domain.AgentBlocked, screen: `
 Approve tool call?

 run_commands

   $ rm -rf build

 [y] approve  [n] deny
`},
		{name: "cline asks the user a question", want: domain.AgentBlocked, screen: `
 Cline is asking a question

 Which database should the service use?

  > Postgres
    SQLite
    Type a response...
` + clineFooter},
		{name: "cline asks a question too long for its title", want: domain.AgentBlocked, screen: `
 with everything that follows from it?

    Postgres
    SQLite
  > Type a response...
` + clineFooter},
		{name: "cline asks the user a question, older", want: domain.AgentBlocked, screen: `
 Which database should the service use?

  ❯ Postgres
    SQLite
    Type a response...

 ↑/↓ navigate, Enter to select, 1-2 to pick
`},
		{name: "cline 2 asks to run a command", want: domain.AgentBlocked, screen: `
             Run Command (1)                         Reject (2)
╭──────────────────────────────────────────────────────────────────────────────╮
│                                                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
 / for commands · @ for files                               ○ Plan ● Act (Tab)
`},
		{name: "cline 2 asks the user a question", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────────────────────────╮
│ (1-3 or type)                                                                │
╰──────────────────────────────────────────────────────────────────────────────╯
 / for commands · @ for files                               ○ Plan ● Act (Tab)
`},
		{name: "cline asks to trust a folder", want: domain.AgentBlocked, screen: `
┌  /Users/me/src/project
│
│  Cline automatically loads rules, skills, hooks, and plugins from this
│  folder, and can read, edit, and run its files. Only continue if you
│  trust where it came from.
│
◆  Do you trust the files in this folder?
│  ● Yes, I trust this folder
│  ○ No, exit
└
`},
		{name: "cline asks to sign in, narrow", want: domain.AgentBlocked, screen: `
  Welcome to Cline
  Connect a model provider to get started.
  ╭────────────────────────────────╮
  │ ◆ Sign in with Cline           │
  ╰────────────────────────────────╯
  ↑/↓ navigate, Enter to select,
  Ctrl+C to exit
`},
		{name: "cline waits for the browser", want: domain.AgentBlocked, screen: `
                          Signing in with Cline

                       ⠋ Waiting for browser sign-in...

                     Esc to cancel, Ctrl+C to exit
`},
		{name: "cline thinking", want: domain.AgentWorking, screen: `
 ❯ fix the failing test

 ⠋ Thinking... (esc to cancel)
` + clineAtRest},
		{name: "cline runs a tool", want: domain.AgentWorking, screen: `
 ⠹ run_commands(go test ./...)
` + clineAtRest},
		{name: "cline works on, with a prompt in line", want: domain.AgentWorking, screen: `
   and then the docs
 ↑/↓ navigate, Enter steer, Tab edit, Esc cancels turn
` + clineAtRest},
		{name: "cline 2 working", want: domain.AgentWorking, screen: `
 ⠋ Acting... (1m 5s · esc to interrupt)
╭──────────────────────────────────────────────────────────────────────────────╮
│                                                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "cline at its first prompt", want: domain.AgentIdle, screen: clineHome},
		{name: "cline at rest, or about to call a tool", want: domain.AgentNone, screen: `
 * I will look at the test first.
` + clineAtRest},
		{name: "cline quotes a question in its answer", want: domain.AgentNone, screen: `
 * The dialog says:

   Cline is asking a question
   [y] Approve   [n] Deny
   Type a response...
` + clineAtRest},
		{name: "cline's menu over the first prompt", want: domain.AgentNone, screen: `
         Use / for slash commands, @ for file mentions, Ctrl+P for menu
        Commands
        ❯ Change model
        Type to search, arrow keys navigate, Enter to run, Esc to close
      ────────────────────────────────────────────────────────────────────
      ❯ What can I do for you?
      ────────────────────────────────────────────────────────────────────
       ⏵⏵ Auto-approve all enabled (Shift+Tab)
`},
	})
}
