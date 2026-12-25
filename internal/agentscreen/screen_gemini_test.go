package agentscreen

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// geminiAtRest is Gemini CLI's prompt with its footer.
const geminiAtRest = `
                                                                 ? for shortcuts
────────────────────────────────────────────────────────────────────────────────
 Shift+Tab to accept edits                                          1 GEMINI.md
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 >   Type your message or @path/to/file
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
 workspace (/directory)           sandbox          /model               context
 ~/src/project                    no sandbox       gemini-pro          14% used
`

// Drawn as its source and snapshot tests have it, up to 0.74.
func TestGeminiScreen(t *testing.T) {
	checkScreens(t, harness.Gemini, []screenCase{
		{name: "gemini asks to apply a change", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────────────────────────╮
│ ? Edit  main.ts: const oldLine10 = true; => const newLine10 = true;          │
│ ╭──────────────────────────────────────────────────────────────────────────╮ │
│ │ 10 - const oldLine10 = true;                                             │ │
│ │ 10 + const newLine10 = true;                                             │ │
│ ╰──────────────────────────────────────────────────────────────────────────╯ │
│ Apply this change?                                                           │
│                                                                              │
│ ● 1. Allow once                                                              │
│   2. Allow for this session                                                  │
│   3. Modify with external editor                                             │
│   4. No, suggest changes (esc)                                               │
╰──────────────────────────────────────────────────────────────────────────────╯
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
		{name: "gemini asks to use an MCP tool, narrow", want: domain.AgentBlocked, screen: `
│ MCP Server: github                   │
│ Tool: create_issue                   │
│                                      │
│ Allow execution of MCP tool          │
│ "create_issue" from server "github"? │
│                                      │
│ ● 1. Allow once                      │
│   2. No, suggest changes (esc)       │
│                                      │
╰──────────────────────────────────────╯
`},
		{name: "gemini asks for more access", want: domain.AgentBlocked, screen: `
│ To run [Shell], allow access to the following?                               │
│ • Network: All Urls                                                          │
│ • Write: /tmp/out                                                            │
│                                                                              │
│ ● 1. Allow once                                                              │
│   2. No, suggest changes (esc)                                               │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "gemini asks the user a question", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────────────────────────╮
│ Answer Questions                                                             │
│                                                                              │
│ Which database should we use?                                                │
│                                                                              │
│ ● 1.  PostgreSQL                                                             │
│       Relational database                                                    │
│   2.  MongoDB                                                                │
│       Document database                                                      │
│   3.  Enter a custom value                                                   │
│                                                                              │
│ Enter to select · ↑/↓ to navigate · Esc to cancel                            │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "gemini asks for a text answer, narrow", want: domain.AgentBlocked, screen: `
│ What should we name this component?  │
│                                      │
│ > e.g., UserProfileCard              │
│                                      │
│ Enter to submit · Esc to             │
│ cancel                               │
╰──────────────────────────────────────╯
`},
		{name: "gemini asks to approve a plan", want: domain.AgentBlocked, screen: `
│  - src/config.ts - Add auth configuration options                            │
│                                                                              │
│ ● 1.  Yes, automatically accept edits                                        │
│       Approves plan and allows tools to run automatically                    │
│   2.  Yes, manually accept edits                                             │
│       Approves plan but requires confirmation for each tool                  │
│   3.  Type your feedback...                                                  │
│                                                                              │
│ Enter to select · ↑/↓ to navigate · Ctrl+G to edit plan · Esc to cancel      │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "gemini asks to read outside its folder", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────────────────────────╮
│                                                                              │
│  The following files are outside your workspace:                             │
│   - /etc/hosts                                                               │
│  Do you want to allow this read?                                             │
│                                                                              │
│  ● 1. Yes                                                                    │
│    2. No                                                                     │
│                                                                              │
│  Enter to select · ↑/↓ to navigate · Esc to cancel                           │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "gemini asks to trust a folder", title: "◇  Ready (project)", want: domain.AgentBlocked, screen: `
 │   • Hooks (2):                                                             │
 │     - format                                                               │
 │     - lint                                                                 │
 │                                                                            │
 │ ● 1. Trust folder (project)                                                │
 │   2. Trust parent folder (src)                                             │
 │   3. Don't trust                                                           │
 │                                                                            │
 ╰────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "gemini asks to sign in", title: "◇  Ready (project)", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────────────────────────╮
│ ? Get started                                                                │
│                                                                              │
│   How would you like to authenticate for this project?                       │
│                                                                              │
│   ● 1. Sign in with Google                                                   │
│     2. Use Gemini API Key                                                    │
│     3. Vertex AI                                                             │
│                                                                              │
│   (Use Enter to select)                                                      │
│                                                                              │
│   Terms of Services and Privacy Notice for Gemini CLI                        │
│                                                                              │
│   https://geminicli.com/docs/resources/tos-privacy/                          │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "gemini waits for the browser", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────────────────────────╮
│ ⠏ Waiting for authentication... (Press Esc or Ctrl+C to cancel)              │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "gemini asks for an API key", want: domain.AgentBlocked, screen: `
│ Enter Gemini API Key                                                         │
│                                                                              │
│ Please enter your Gemini API key. It will be securely stored in your system  │
│ keychain.                                                                    │
│ ╭──────────────────────────────────────────────────────────────────────────╮ │
│ │ Paste your API key here                                                  │ │
│ ╰──────────────────────────────────────────────────────────────────────────╯ │
│ (Press Enter to submit, Esc to cancel, Ctrl+C to clear stored key)           │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "gemini is out of quota", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────────────────────────╮
│ We are currently experiencing high demand.                                   │
│                                                                              │
│ ● 1. Keep trying                                                             │
│   2. Switch to gemini-flash                                                  │
│   3. Stop                                                                    │
│                                                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "gemini asks about a loop", want: domain.AgentBlocked, screen: `
 ╭─────────────────────────────────────────────────────────────────────────────╮
 │ ?  A potential loop was detected                                            │
 │                                                                             │
 │ This can happen due to repetitive tool calls or other model behavior. Do    │
 │ you want to keep loop detection enabled or disable it for this session?     │
 │                                                                             │
 │ ● 1. Keep loop detection enabled (esc)                                      │
 │   2. Disable loop detection for this session                                │
 ╰─────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "gemini waits, by its title", title: "✋  Action Required (project)", want: domain.AgentBlocked, screen: geminiAtRest},
		{name: "gemini thinking", want: domain.AgentWorking, screen: `
 ⠏ Reading the code (esc to cancel, 5s)
────────────────────────────────────────────────────────────────────────────────
▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄
 >   Type your message or @path/to/file
▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀
`},
		{name: "gemini works, by its title", title: "✦  Working… (project)", want: domain.AgentWorking, screen: geminiAtRest},
		{name: "gemini runs a silent command, by its title", title: "⏲  Working… (project)", want: domain.AgentWorking, screen: geminiAtRest},
		{name: "gemini at its prompt", title: "◇  Ready (project)", want: domain.AgentIdle, screen: geminiAtRest},
		{name: "gemini asks a question in its answer", want: domain.AgentIdle, screen: `
✦ Its dialog says "Apply this change?", with these choices:

  1. Allow once
  2. No, suggest changes (esc)

  Enter to select · ↑/↓ to navigate · Esc to cancel
` + geminiAtRest},
	})
}

// Only a rule that matches can correct what an agent reports.
func TestGeminiIsSurelyIdleOnlyAtItsPrompt(t *testing.T) {
	for screen, want := range map[string]bool{
		geminiAtRest: true,
		"╭────╮\n│ > Type your message or @path/to/file │\n╰────╯": true,
		" *   Type your message or @path/to/file":                  true,
		" !   Type your shell command":                             false,
		`
╭──────────────────────────────────────────────────────────────────────────────╮
│ Select Model                                                                 │
│                                                                              │
│ ● 1. Auto (Gemini 3)                                                         │
│   2. Manual                                                                  │
│                                                                              │
│ (Press Esc to close)                                                         │
╰──────────────────────────────────────────────────────────────────────────────╯
`: false,
		" Enter to select · ↑/↓ to navigate · ←/→ to reorder · Esc to close": false,
	} {
		state, matched := rulesOf(harness.Gemini).read(strings.Split(screen, "\n"), "◇  Ready (project)")
		if state != domain.AgentIdle || matched != want {
			t.Errorf("state = %v, matched = %v, want idle, %v, on:\n%s", state, matched, want, screen)
		}
	}
}
