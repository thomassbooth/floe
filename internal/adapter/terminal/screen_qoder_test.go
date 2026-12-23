package terminal

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

const qoderAtRest = `
                                                               ? for shortcuts
────────────────────────────────────────────────────────────────────────────────
 >   Type your message or @path/to/file
────────────────────────────────────────────────────────────────────────────────
 ~/project (main)                                          Auto     ctx 4% used
`

// Drawn as version 1.2.4 has it.
func TestQoderScreen(t *testing.T) {
	checkScreens(t, harness.Qoder, []screenCase{
		{name: "qoder asks to run a command", want: domain.AgentBlocked, screen: `
 Permission Required
────────────────────────────────────────────────────────────────────────────────
 Tool:     Bash
 Command:  rm -rf build

 Allow this command to run?

 ❯ 1. Allow once
      Run this command for the current request only.
   2. Always allow "rm" for future sessions
      Save a permanent allow rule for this project.
   3. Reject and type something
      Deny and send a message back to the model.
   4. No
      Deny this command without feedback.

 ↑↓ navigate · Enter select · Esc close
`},
		{name: "qoder asks to run a command, suggesting no", want: domain.AgentBlocked, screen: `
 Allow this command to run?

 ❯ No
   Deny this command without feedback.
   Reject and type something
   Deny and send a message back to the model.
   Allow once
   Run this command for the current request only.
`},
		{name: "qoder's auto mode was denied too often", want: domain.AgentBlocked, screen: `
 Do you want to proceed?

 ❯ 1. Yes
      Reset the denial count and allow this action.
   2. No
      Deny this action.
`},
		{name: "qoder asks for consent", want: domain.AgentBlocked, screen: `
 Consent
────────────────────────────────────────────────────────────────────────────────
 Install the plugin "files"?

 ❯ 1. Yes
   2. No

 ↑↓ navigate · Enter select
`},
		{name: "qoder repeats a call", want: domain.AgentBlocked, screen: `
 Continue repeated Read call?

 ❯ 1. Continue once
      Allow this repeated tool call one time.
   2. Always continue this exact call
      Allow this exact tool input again during this session only.
   3. Stop
      Deny this repeated call and stop the current request.
`},
		{name: "qoder asks to approve a plan", want: domain.AgentBlocked, screen: `
 Qoder CLI has written up a plan and is ready to execute. Would you like to proceed?

 ❯ 1. Yes, auto-accept edits
      Start implementation and approve file edits automatically.
   2. Yes, manually approve edits
      Start coding, but review each file edit before it runs.
   3. Yes, use auto mode
      Let the model decide which approvals are required.
   4. Yes, switch to yolo
      Auto-approve all tool calls without asking.
   5. Yes, execute as Goal
      Keep iterating until the goal is met.
   6. Refuse and say something
      Reject the plan and provide feedback to the model.
   7. Reject plan
      Reject without providing additional feedback.

 ctrl+x to edit plan
`},
		{name: "qoder asks about yolo mode", want: domain.AgentBlocked, screen: `
 Switch to YOLO mode?
 Tool calls will be auto-approved.

 ❯ No, go back
   Yes, continue
`},
		{name: "qoder has no plan to show", want: domain.AgentBlocked, screen: `
 ❯ 1. Yes, exit plan mode
   2. No, stay in plan mode
`},
		{name: "qoder asks a question", want: domain.AgentBlocked, screen: `
 Asking User
────────────────────────────────────────────────────────────────────────────────
 Which database should it use?

 ❯ 1. Postgres
      The one in production.
   2. SQLite
      No server to run.
   3. Type something.

────────────────────────────────────────────────────────────────────────────────
   4. Chat about this

 ↑↓ navigate · Enter select · Esc cancel
`},
		{name: "qoder shows the answers for review", want: domain.AgentBlocked, screen: `
 Asking User · ☒ Database  > ☒ Port  > Submit
────────────────────────────────────────────────────────────────────────────────
 Review your answers:

  Which database should it use?
    → Postgres

 Ready to submit your answers?

 ❯ Submit answers
   Cancel

 Tab/←→ switch · Enter select · Esc cancel
`},
		{name: "qoder asks to trust a folder", want: domain.AgentBlocked, screen: `
 Do you trust the files in this folder?
────────────────────────────────────────────────────────────────────────────────
 /home/user/project

 ❯ 1. Trust folder
   2. Don't trust and exit

 ↑/↓ navigate · Enter select · Esc back
`},
		{name: "qoder asks about a project's MCP server", want: domain.AgentBlocked, screen: `
│  A project MCP server needs approval                                         │
│                                                                              │
│    files                                                                     │
│    npx files-server                                                          │
│                                                                              │
│  ❯ 1. Approve this server                                                    │
│    2. Always approve all project MCP servers                                 │
│    3. Reject this server                                                     │
│                                                                              │
│  Esc back                                                                    │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "qoder asks about an import from elsewhere", want: domain.AgentBlocked, screen: `
│  An AGENTS.md file imports a path outside the project                        │
│                                                                              │
│  ❯ 1. Allow for this session                                                 │
│    2. Always allow for this project                                          │
│    3. Reject                                                                 │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "qoder asks about another session's message", want: domain.AgentBlocked, screen: `
│  Another session sent this one a message                                     │
│                                                                              │
│  ❯ 1. Deliver it to this session                                             │
│    2. Decline - drop it and tell the sender                                  │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "qoder is signed out", want: domain.AgentBlocked, screen: `
 Welcome to Qoder CLI
────────────────────────────────────────────────────────────────────────────────
 Sign in to get started, or exit the application.

 ❯ 1. Sign in to continue
   2. Exit the application

 ↑/↓ navigate · Enter select · Esc back
`},
		{name: "qoder asks how to sign in", want: domain.AgentBlocked, screen: `
 How would you like to authenticate for this project?

 ❯ 1. Login with Qoder Platform (Browser)
      Opens a browser window to authenticate with your Qoder account.
   2. Use Qoder Personal Access Token (QODER_PERSONAL_ACCESS_TOKEN)
`},
		{name: "qoder waits for the browser", want: domain.AgentBlocked, screen: `
 Login > Browser Login
────────────────────────────────────────────────────────────────────────────────
 Open the following URL in your browser to sign in:

 https://example.com/device

 ⠋ Waiting for authorization...

 Esc back
`},
		{name: "qoder asks for a token", want: domain.AgentBlocked, screen: `
 Please enter your Qoder Personal Access Token (PAT).
 You can generate a PAT at https://example.com/account/integrations

 Paste your PAT here

 Enter select · Esc back
`},
		{name: "qoder could not use the sign-in it has", want: domain.AgentBlocked, screen: `
 ❯ 1. Retry
   2. Sign in again
   3. Change authentication
   4. Exit

 ↑/↓ navigate · Enter select · Esc back
`},
		{name: "qoder is out of quota", want: domain.AgentBlocked, screen: `
 Usage Limit
────────────────────────────────────────────────────────────────────────────────
 Usage limit reached for Ultimate.

 ❯ 1. Switch to Lite
   2. Upgrade for higher limits
   3. Stop
`},
		{name: "qoder's title says it waits", want: domain.AgentBlocked, title: "▲ Fix the parser | Action Required"},

		{name: "qoder is thinking", want: domain.AgentWorking, screen: `
 ⠏ Thinking... (esc to cancel, 5s)                             ? for shortcuts
────────────────────────────────────────────────────────────────────────────────
 >   Type your message or @path/to/file
────────────────────────────────────────────────────────────────────────────────
`},
		{name: "qoder is thinking in a narrow window", want: domain.AgentWorking, screen: `
⠏ Reading the config
(esc to cancel, 1m 5s)
────────────────────────────────────
 >   Type your message or @path/to/file
`},
		{name: "qoder runs hooks", want: domain.AgentWorking, screen: `
 ⠋ Running Stop hook…
────────────────────────────────────────────────────────────────────────────────
 >   Type your message or @path/to/file
`},
		{name: "qoder's title says it works", want: domain.AgentWorking, title: "✦ Fix the parser | Working", screen: qoderAtRest},

		{name: "qoder rests", want: domain.AgentIdle, title: "◇ Fix the parser | Ready", screen: qoderAtRest},
		{name: "qoder rests in vim mode", want: domain.AgentIdle, screen: `
 >   Press 'i' for INSERT mode.
`},
		{name: "qoder suggests what to ask next", want: domain.AgentIdle, screen: `
                                                               ? for shortcuts
────────────────────────────────────────────────────────────────────────────────
 > Now add a test for it
────────────────────────────────────────────────────────────────────────────────
`},
		{name: "qoder quotes a question", want: domain.AgentIdle, screen: `
▪ It asks "Allow this command to run?" with these choices:

  1. Allow once
  2. Reject and type something
  3. No
` + qoderAtRest},
		{name: "qoder quotes its spinner's hint", want: domain.AgentIdle, screen: `
▪ While it works, it shows "esc to cancel" beside the spinner.
` + qoderAtRest},
		{name: "an old question of qoder's above the prompt", want: domain.AgentIdle, screen: `
 Which database should it use?
   1. Postgres
   4. Chat about this
 ↑↓ navigate · Enter select
` + "\n\n\n\n\n\n\n\n\n\n" + `
▪ Postgres it is.
▪ I wrote the schema.
▪ I ran the migrations.
▪ I wrote the queries.
▪ I ran the tests.
▪ I formatted the code.
▪ I updated the docs.
▪ I checked the types.
▪ I looked over the diff.
▪ I removed the old file.
▪ All of it is done.
` + qoderAtRest},

		{name: "qoder's sessions are open", want: domain.AgentNone, title: "◇ Fix the parser | Ready", screen: `
 Sessions
────────────────────────────────────────────────────────────────────────────────
 ❯ Fix the parser                                                   2 hours ago
   Add a test                                                       3 hours ago

 ↑↓ navigate · Enter resume · Esc close · ? for shortcuts
`},
		{name: "something is typed at qoder's prompt", want: domain.AgentNone, title: "◇ Fix the parser | Ready", screen: `
────────────────────────────────────────────────────────────────────────────────
 > now add a te
────────────────────────────────────────────────────────────────────────────────
`},
		{name: "a shell command is typed at qoder's prompt", want: domain.AgentNone, screen: `
 !   Type your shell command
`},
	})
}
