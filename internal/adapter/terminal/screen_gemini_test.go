package terminal

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// From its snapshot tests.
func TestGeminiScreen(t *testing.T) {
	checkScreens(t, harness.Gemini, []screenCase{
		{name: "gemini asks to apply a change", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────────────────────────╮
│ 10 - const oldLine10 = true;                                                 │
│ 10 + const newLine10 = true;                                                 │
╰──────────────────────────────────────────────────────────────────────────────╯
Apply this change?

● 1. Allow once
  2. Allow for this session
  3. Modify with external editor
  4. No, suggest changes (esc)
`},
		{name: "gemini asks to run a command, older", want: domain.AgentBlocked, screen: `
│ ?  Shell rm -rf build                                                        │
│                                                                              │
│ Allow execution of: 'rm'?                                                    │
│                                                                              │
│ ● 1. Yes, allow once                                                         │
│   2. Yes, allow always ...                                                   │
│   3. No, suggest changes (esc)                                               │
`},
		{name: "gemini thinking", want: domain.AgentWorking, screen: `
⠏ Reading the code (esc to cancel, 5s)

╭──────────────────────────────────────────────────────────────────────────────╮
│ >   Type your message or @path/to/file                                       │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "gemini at its prompt", want: domain.AgentIdle, screen: `
✦ I changed the handler to return 404 for missing users.

╭──────────────────────────────────────────────────────────────────────────────╮
│ >   Type your message or @path/to/file                                       │
╰──────────────────────────────────────────────────────────────────────────────╯
~/src/project (main*)        no sandbox        gemini-2.5-pro (99% context left)
`},
	})
}
