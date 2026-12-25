package agentscreen

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

const qwenAtRest = `
────────────────────────────────────────────────────────────────────────────────
>   Type your message or @path/to/file
────────────────────────────────────────────────────────────────────────────────
  ? for shortcuts                                                    2.1% used
`

// Drawn as the source of 0.31 has it, unless said otherwise.
func TestQwenScreen(t *testing.T) {
	checkScreens(t, harness.Qwen, []screenCase{
		{name: "qwen asks to run a command", want: domain.AgentBlocked, screen: `
│ ?  Shell rm -rf build (Remove the build)                                     │
│                                                                              │
│    rm -rf build                                                              │
│                                                                              │
│  Allow execution of: 'rm'?                                                   │
│                                                                              │
│  ● 1. Yes, allow once                                                        │
│    2. Always allow 'rm' commands in this project                             │
│    3. Always allow 'rm' commands for this user                               │
│    4. No, suggest changes (esc)                                              │
│                                                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
  ⠏ Waiting for user confirmation...
`},
		{name: "qwen's subagent asks to run a command", want: domain.AgentBlocked, screen: `
    npm test
  Do you want to proceed?
  ● 1. Yes, allow once
    2. Allow always
    3. No
`},
		{name: "a command of qwen's asks to use the shell", want: domain.AgentBlocked, screen: `
│ Do you want to proceed?                                                      │
│                                                                              │
│ ● 1. Yes, allow once                                                         │
│   2. Always allow in this project                                            │
│   3. Always allow for this user                                              │
│   4. No (esc)                                                                │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "qwen asks to approve a plan", want: domain.AgentBlocked, screen: `
│    o open full plan in editor                                                │
│                                                                              │
│  Would you like to proceed?                                                  │
│                                                                              │
│  ● 1. Yes, restore previous mode (default)                                   │
│    2. Yes, and auto-accept edits                                             │
│    3. Yes, and manually approve edits                                        │
│    4. No, keep planning (esc)                                                │
`},
		{name: "qwen asks the user a question", want: domain.AgentBlocked, screen: `
│  Database                                                                    │
│                                                                              │
│  Which database should the service use?                                      │
│                                                                              │
│  ❯ 1. Postgres                                                               │
│         Relational                                                           │
│    2. SQLite                                                                 │
│         A single file                                                        │
│    3. Type something...                                                      │
│                                                                              │
│  ↑/↓: Navigate | Enter: Select | Esc: Cancel                                 │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "qwen asks for several choices, narrow", want: domain.AgentBlocked, screen: `
│  ❯ [✓] 1. Unit tests                 │
│    [ ] 2. Type something...          │
│                                      │
│  ↑/↓: Navigate | ←/→: Switch tabs |  │
│  Space: Toggle | Enter: Confirm |    │
│  Esc: Cancel                         │
╰──────────────────────────────────────╯
`},
		{name: "qwen asks to submit the answers", want: domain.AgentBlocked, screen: `
│  Ready to submit your answers?                                               │
│                                                                              │
│  ❯ 1. Submit answers                                                         │
│    2. Cancel                                                                 │
│                                                                              │
│  ↑/↓: Navigate | ←/→: Switch tabs | Enter: Select                            │
`},
		{name: "qwen asks to trust a folder", want: domain.AgentBlocked, screen: `
 ╭──────────────────────────────────────────────────────────────────────────────╮
 │ Do you trust this folder?                                                    │
 │ Trusting a folder allows Qwen Code to execute commands it suggests. This is  │
 │ a security feature to prevent accidental execution in untrusted directories. │
 │                                                                              │
 │ ● 1. Trust folder (project)                                                  │
 │   2. Trust parent folder (src)                                               │
 │   3. Don't trust (esc)                                                       │
 ╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "qwen asks to trust an MCP server", want: domain.AgentBlocked, screen: `
 │ github  npx github-mcp                                                       │
 │                                                                              │
 │ ● 1. Approve this server                                                     │
 │   2. Approve all pending servers in this workspace                           │
 │   3. Reject (esc)                                                            │
 ╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "qwen asks for consent", want: domain.AgentBlocked, screen: `
╭──────────────────────────────────────────────────────────────────────────────╮
│                                                                              │
│  A QWEN.md file already exists in this directory. Do you want to regenerate  │
│  it?                                                                         │
│                                                                              │
│  ● 1. Yes                                                                    │
│    2. No                                                                     │
│                                                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
		{name: "qwen asks for a provider", want: domain.AgentBlocked, screen: `
┌──────────────────────────────────────────────────────────────────────────────┐
│ Connect a Provider                                                           │
│                                                                              │
│ ● 1. QwenCloud                                                               │
│      Official recommended setup: Token Plan or Standard API Key              │
│                                                                              │
│   2. Third-party Providers                                                   │
│      Choose a built-in provider and connect with an API key                  │
│                                                                              │
│   3. Custom Provider                                                         │
│      Manually connect a local server, proxy, or unsupported provider         │
│                                                                              │
│ ──────────────────────────────────────────────────────────────────────────── │
│                                                                              │
│ Terms of Services and Privacy Notice:                                        │
│ https://qwenlm.github.io/qwen-code-docs/en/users/support/tos-privacy/        │
└──────────────────────────────────────────────────────────────────────────────┘
`},
		{name: "qwen asks for an API key", want: domain.AgentBlocked, screen: `
│ Custom Provider · Step 3/6 · API Key                                         │
│                                                                              │
│ > sk-...                                                                     │
│                                                                              │
│ Enter to submit, Esc to go back                                              │
`},
		{name: "qwen waits for the browser", want: domain.AgentBlocked, screen: `
│ Qwen OAuth Authentication                                                    │
│                                                                              │
│ Please visit this URL to authorize:                                          │
│ https://chat.qwen.ai/authorize?user_code=ABCD                                │
│                                                                              │
│ Waiting for authorization..                                                  │
│ Time remaining: 4:58                                                         │
│                                                                              │
│ Esc to cancel                                                                │
└──────────────────────────────────────────────────────────────────────────────┘
`},
		{name: "qwen waits, by its title", title: "✳\ufe0e Qwen - project", want: domain.AgentBlocked, screen: ""},
		{name: "qwen working", want: domain.AgentWorking, screen: `
  ⠏ Thinking (5s · ↓ 1.2k tokens · esc to cancel)

────────────────────────────────────────────────────────────────────────────────
>   Type your message or @path/to/file
────────────────────────────────────────────────────────────────────────────────
  Enter to steer · Ctrl+Q to queue                                   2.1% used
`},
		{name: "qwen working, older", want: domain.AgentWorking, screen: `
⠏ Reading the code (esc to cancel, 1m 5s)

>   Type your message or @path/to/file
`},
		{name: "qwen working, very narrow", want: domain.AgentWorking, screen: `
  (Esc to cancel)
──────────────────────────
>   Type your message or
    @path/to/file
──────────────────────────
`},
		{name: "qwen works, by its title", title: "◐\ufe0e Qwen - project", want: domain.AgentWorking, screen: qwenAtRest},
		{name: "qwen at its prompt", title: "Qwen - project", want: domain.AgentIdle, screen: qwenAtRest},
		{name: "qwen asks a question in its answer", want: domain.AgentIdle, screen: `
  Its dialog says "Do you want to proceed?", with these choices:

  1. Yes, allow once
  2. No, suggest changes (esc)

  ↑/↓: Navigate | Enter: Select | Esc: Cancel
` + qwenAtRest},
	})
}

// Only a rule that matches can correct what an agent reports.
func TestQwenIsSurelyIdleOnlyAtItsPrompt(t *testing.T) {
	for screen, want := range map[string]bool{
		qwenAtRest: true,
		"────\n> half typed\n────\n  ? for shortcuts":                                               true,
		"────\n*   Type your message or @path/to/file\n────\n  YOLO mode (shift + tab to cycle)":    true,
		"Select Model\n● 1. qwen3-coder-plus\n  2. qwen3-max\n(Use Enter to select, Esc to cancel)": false,
		"Use up/down to navigate, space to select, enter to confirm, esc to cancel." + qwenAtRest:   false,
	} {
		state, matched := rulesOf(harness.Qwen).read(strings.Split(screen, "\n"), "Qwen - project")
		if state != domain.AgentIdle || matched != want {
			t.Errorf("state = %v, matched = %v, want idle, %v, on:\n%s", state, matched, want, screen)
		}
	}
}
