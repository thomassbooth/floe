package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// Drawn from the interface that Kiro CLI 3.14 carries.
func TestKiroScreen(t *testing.T) {
	checkScreens(t, harness.Kiro, []screenCase{
		{name: "kiro asks to run a command", title: "kiro: Fix the test", want: domain.AgentBlocked, screen: `
 shell requires approval
 rm -rf build

 ❯ Yes, single permission
   Trust, always allow in this session
   No (Tab to edit)
────────────────────────────────────────────────────────────
 esc to close · ↑↓ to navigate · ↵ to select · Tab to edit
`},
		{name: "kiro asks what to trust", want: domain.AgentBlocked, screen: `
 shell requires approval · trust options
 ❯ Entire tool
────────────────────────────────────────────────────────────
 esc to go back · ↑↓ to navigate · ↵ to select · Tab to edit
`},
		{name: "kiro asks for the scope of a rule", want: domain.AgentBlocked, screen: `
 Create allow rule: rm -rf build
 Scope:  [session]   workspace    user   (s to cycle scope)
 ❯ Allow "rm -rf build"    exact match · session
────────────────────────────────────────────────────────────
 esc to go back · ↑↓ to navigate · ↵ to select · s to cycle scope
`},
		{name: "kiro asks to run a command, plainer", want: domain.AgentBlocked, screen: `
shell
command: rm -rf build
[y] allow once · [n] deny · [t] trust scope
[tab] add note · [esc] interrupt
`},
		{name: "kiro asks to run a command, classic", want: domain.AgentBlocked, screen: `
I will run the following command: rm -rf build

Allow this action? Use 't' to trust (always allow) this tool for the session. [y/n/t]:

>
`},
		{name: "kiro asks a question", want: domain.AgentBlocked, screen: `
 Question
 Which database should it use?

 ❯ 1. Postgres (recommended)

   2. SQLite

   Type a different answer…
────────────────────────────────────────────────────────────
   esc to cancel · ↑↓ to navigate · ↵ to submit
`},
		{name: "kiro asks whether to trust the folder", want: domain.AgentBlocked, screen: `
 Trust this workspace?
────────────────────────────────────────────────────────────
 /home/me/project

 Trusting lets Kiro use this workspace's configuration.

 ❯ Trust, continue
   Don't trust, exit

 esc to exit · ↑↓ to navigate · ↵ to select
`},
		{name: "kiro asks how to sign in", want: domain.AgentBlocked, screen: `
? Select login method ›
❯ Use with Builder ID
  Use with IDC Account
`},
		{name: "kiro waits for the sign-in", want: domain.AgentBlocked, screen: `
Confirm the following code in the browser
Code: ABCD-EFGH

Open this URL: https://example.com/device
`},
		{name: "kiro working", title: "◓ kiro: Fix the test", want: domain.AgentWorking, screen: `
› and run the linter
`},
		{name: "kiro working, without a title", want: domain.AgentWorking, screen: `
────────────────────────────────────────────────────────────
› Kiro is working · 1m 12s · Type to steer · ctrl+s to queue
`},
		{name: "kiro working, an older one", want: domain.AgentWorking, screen: `
 Kiro is working · type to steer · ctrl+s to queue
`},
		{name: "kiro working, classic", want: domain.AgentWorking, screen: `
> fix the test

⠹ Thinking...
`},
		{name: "kiro at its prompt", title: "kiro: Fix the test", want: domain.AgentIdle, screen: `
 The tests pass.

────────────────────────────────────────────────────────────
 kiro_default · auto · 12%                     ~/project
› ask a question or describe a task ↵ · ctrl+e for sessions
`},
		{name: "kiro asked a question in its answer", title: "kiro: Fix the test", want: domain.AgentIdle, screen: `
 The shell requires approval. Allow this action? [y/n/t]:
 1. Yes, single permission
 2. No

────────────────────────────────────────────────────────────
› ask a question or describe a task ↵
`},
		{name: "kiro at its classic prompt", want: domain.AgentNone, screen: `
Allow this action? Use 't' to trust (always allow) this tool for the session. [y/n/t]:

> y

Done.

>
`},
		{name: "kiro with a menu open", title: "kiro: Fix the test", want: domain.AgentNone, screen: `
› ask a question or describe a task ↵
 ❯ auto
   claude-sonnet-5.6
────────────────────────────────────────────────────────────
 esc to close · ↑↓ to navigate · ↵ to select
`},
	})
}
