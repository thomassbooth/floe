package agentscreen

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

const openCodePrompt = `
  ┃
  ┃  Ask anything… "Fix a TODO in the codebase"
  ┃
  ┃  Build · Claude Sonnet Anthropic
  ╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
`

// openCodeAsking are dialogs that Kilo Code has as well.
var openCodeAsking = []screenCase{
	{name: "asks for permission", want: domain.AgentBlocked, screen: `
  ┃
  ┃  △ Permission required
  ┃    # Remove the build directory
  ┃
  ┃  $ rm -rf dist
  ┃
  ┃
  ┃   Allow once   Allow always   Reject       ctrl+f fullscreen  ⇆ select  enter confirm
`},
	{name: "asks for permission in a narrow window", want: domain.AgentBlocked, screen: `
  ┃  △ Permission required
  ┃    → Edit main.go
  ┃
  ┃   Allow once   Allow always   Reject
  ┃
  ┃  ctrl+f fullscreen  ⇆ select  enter confirm
`},
	{name: "asks for permission, filling the window", want: domain.AgentBlocked, screen: `
  ┃   10   func main() {
  ┃   11 -   println("hi")
  ┃   11 +   println("hello")
  ┃   12   }
  ┃
  ┃   Allow once   Allow always   Reject         ctrl+f minimize  ⇆ select  enter confirm
`},
	{name: "asks to confirm always, beside a sidebar", want: domain.AgentBlocked, screen: `
  ┃  △ Always allow                                                  Context
  ┃                                                                  12,345 tokens
  ┃  This will allow bash permanently.                               6% used
  ┃
  ┃   Confirm   Cancel                    ⇆ select  enter confirm    ~/project
`},
	{name: "asks why not", want: domain.AgentBlocked, screen: `
  ┃  △ Reject permission
  ┃
  ┃  Tell it what to do differently
  ┃
  ┃                                                          enter confirm  esc cancel
`},
	{name: "asks a question", want: domain.AgentBlocked, screen: `
  ┃
  ┃  Which database should the service use?
  ┃
  ┃  1. Postgres
  ┃     What the rest of the stack uses
  ┃  2. SQLite
  ┃     A single file
  ┃  3. Type your own answer
  ┃
  ┃  ↑↓ select  enter submit  esc dismiss
`},
	{name: "asks several questions", want: domain.AgentBlocked, screen: `
  ┃   Database   Cache   Confirm
  ┃
  ┃  Which caches? (select all that apply)
  ┃
  ┃  1. [✓] Redis
  ┃  2. [ ] Memcached
  ┃  3. [ ] Type your own answer
  ┃
  ┃  ⇆ tab  ↑↓ select  enter toggle  esc dismiss
`},
	{name: "shows the answers to check", want: domain.AgentBlocked, screen: `
  ┃  Review
  ┃
  ┃  Database: Postgres
  ┃  Cache: (not answered)
  ┃
  ┃  ⇆ tab  enter submit  esc dismiss
`},
	{name: "asks for a provider", want: domain.AgentBlocked, screen: `
           Connect a provider                                    esc

           Search

           Popular
           Anthropic (API key)
           OpenAI (ChatGPT Plus/Pro or API key)
`},
	{name: "waits for a sign-in", want: domain.AgentBlocked, screen: `
           ChatGPT Pro/Plus (browser)                            esc

           https://auth.example.com/authorize?code=true
           Complete authorization in your browser.

           Waiting for authorization…

           c copy
`},
	{name: "works", want: domain.AgentWorking, screen: openCodePrompt + `
   ⬝⬝■■■■■■  esc interrupt                                  tab agents  ctrl+p commands
`},
	{name: "works, about to be interrupted", want: domain.AgentWorking, screen: openCodePrompt + `
   [⋯] esc again to interrupt                               tab agents  ctrl+p commands
`},
}

func TestOpenCodeScreen(t *testing.T) {
	checkScreens(t, harness.OpenCode, openCodeAsking)
	checkScreens(t, harness.OpenCode, []screenCase{
		{name: "version 2 asks a question", want: domain.AgentBlocked, screen: `
  ┃  Questions
  ┃
  ┃  Which name should it have?
  ┃
  ┃  1. floe
  ┃  2. drift
  ┃
  ┃  ↑↓ select  enter submit  esc close
`},
		{name: "version 2 asks to open a link", want: domain.AgentBlocked, screen: `
  ┃  Open or copy the URL, complete the external action, then confirm.
  ┃
  ┃  enter open link  c copy  esc dismiss
`},
		{name: "version 2 lost the directory", want: domain.AgentBlocked, screen: `
  ┃  △ Session location unavailable
  ┃
  ┃  ~/gone
  ┃
  ┃  Choose another directory to continue this session.
  ┃
  ┃   Choose directory                                                   enter confirm
`},
		{name: "version 2 waits for a sign-in", want: domain.AgentBlocked, screen: `
           ChatGPT                                               esc

           https://auth.example.com/authorize

           Waiting for authorization…

                                             copy link c   open link enter
`},
		{name: "at its prompt", want: domain.AgentIdle, screen: openCodePrompt + `
   ~/project                                                tab agents  ctrl+p commands
`},
		{name: "an answer with a question", want: domain.AgentIdle, screen: `
     Which one do you want? Press enter to confirm permission.

     1. Yes, allow once
     2. No, reject

` + openCodePrompt},
		{name: "finds text in the session", want: domain.AgentNone, screen: `
  ┃  permission                                                                    1/3
  ╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
                                     enter next  shift+enter previous  esc close
`},
		{name: "starts up", want: domain.AgentNone, screen: `
$ opencode
Starting background server...
`},
		{name: "picks a model right above the prompt", want: domain.AgentNone, screen: `
          Select model                                        esc

          Search

          Claude Sonnet Anthropic
` + openCodePrompt + `
   ~/project                                                tab agents  ctrl+p commands
`},
	})
}
