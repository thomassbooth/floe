package terminal

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

type screenCase struct {
	name  string
	kind  string
	title string
	want  domain.AgentState
	// screen is one row per line. Leading blank rows stand for the rest of
	// a taller screen.
	screen string
}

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

var screenCases = []screenCase{
	// Claude Code.
	{name: "claude at its prompt", kind: "claude", title: "✳ Claude Code", want: domain.AgentIdle, screen: claudeIdle},
	{name: "claude asks to trust a folder", kind: "claude", want: domain.AgentBlocked, screen: `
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
	{name: "claude asks to run a command", kind: "claude", want: domain.AgentBlocked, screen: `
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
	{name: "claude asks to edit a file, boxed", kind: "claude", want: domain.AgentBlocked, screen: `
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
	{name: "claude asks to leave plan mode, wrapped", kind: "claude", want: domain.AgentBlocked, screen: `
 Claude has written up a plan and is ready to execute. Would you like
 to proceed?

 ❯ 1. Yes, and auto-accept edits
   2. Yes, and manually approve edits
   3. No, keep planning
`},
	{name: "claude asks the user a question", kind: "claude", want: domain.AgentBlocked, screen: `
 ☐ Database

 Which database should the service use?

 ❯ 1. Postgres
      Relational, what the rest of the stack uses
   2. SQLite
      A single file, simplest to run
   3. Type something.

 Enter to select · ↑/↓ to navigate · Esc to cancel
`},
	{name: "claude thinking", kind: "claude", want: domain.AgentWorking, screen: `
> fix the failing test

✻ Thinking… (12s · ↑ 1.2k tokens · esc to interrupt)

────────────────────────────────────────────────────────────────────────────
❯
────────────────────────────────────────────────────────────────────────────
  ? for shortcuts
`},
	{name: "claude working, hint in the footer", kind: "claude", want: domain.AgentWorking, screen: `
⏺ Bash(go test ./...)
  ⎿  Running…

✶ Testing… (3s · ↓ 210 tokens)

────────────────────────────────────────────────────────────────────────────
❯
────────────────────────────────────────────────────────────────────────────
  ⏵⏵ auto mode on (shift+tab to cycle) · esc to interrupt
`},
	{name: "claude working, spinner only", kind: "claude", want: domain.AgentWorking, screen: `
✢ Pondering… (41s)

────────────────────────────────────────────────────────────────────────────
❯
────────────────────────────────────────────────────────────────────────────
`},
	{name: "claude working by its title", kind: "claude", title: "⠂ Claude Code", want: domain.AgentWorking, screen: claudeIdle},
	{name: "claude working by its newer title", kind: "claude", title: "◐ Fix the test", want: domain.AgentWorking, screen: claudeIdle},
	{name: "claude asks a question in its answer", kind: "claude", want: domain.AgentIdle, screen: `
⏺ Before I change the API, do you want to keep the old endpoint?

  1. Yes - keep it, marked deprecated
  2. No - remove it now

────────────────────────────────────────────────────────────────────────────
❯
────────────────────────────────────────────────────────────────────────────
  ? for shortcuts
`},
	{name: "claude after a prompt was answered", kind: "claude", want: domain.AgentIdle, screen: `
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

	// Codex, from its TUI's snapshot tests.
	{name: "codex at its prompt", kind: "codex", want: domain.AgentIdle, screen: `
• Done. The tests pass.

› Ask Codex to do anything

  gpt-5 default · /tmp/project
  ? for shortcuts
`},
	{name: "codex working", kind: "codex", want: domain.AgentWorking, screen: `
• 1

• Working (0s • esc to interrupt)


› Ask Codex to do anything

  gpt-5 default · /tmp/project
  ? for shortcuts
`},
	{name: "codex asks to run a command", kind: "codex", want: domain.AgentBlocked, screen: `
  Would you like to run the following command?

  $ cargo test

› 1. Yes, proceed (y)
  2. Yes, and don't ask again for this command in this session (a)
  3. No, and tell Codex what to do differently (esc)

  Press enter to confirm or esc to cancel
`},
	{name: "codex asks for network access", kind: "codex", want: domain.AgentBlocked, screen: `
  Do you want to approve network access to "example.com"?

  Reason: network request blocked



› 1. Yes, just this once (y)
  2. Yes, and allow this host for this conversation (a)
  3. Yes, and allow this host in the future (p)
  4. No, and tell Codex what to do differently (esc)
`},
	{name: "codex waits, by its title", kind: "codex", title: "Action Required - project", want: domain.AgentBlocked, screen: `
› Ask Codex to do anything
`},
	{name: "codex after an approval", kind: "codex", want: domain.AgentIdle, screen: `
✔ You approved codex to run echo hello world this time

• Ran echo hello world
  └ hello world

› Ask Codex to do anything
`},

	// Codex 0.180.0 in a floe window of 40 columns.
	{name: "codex asks to sign in", kind: "codex", want: domain.AgentBlocked, screen: `
  Welcome to Codex, OpenAI's
command-line coding agent

  Choose how you want to use Codex.

> 1. Sign in with ChatGPT
  2. Sign in with Device Code
  3. Sign in another way
  Press enter to continue
`},
	{name: "codex asks to trust a folder", kind: "codex", want: domain.AgentBlocked, screen: `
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
	{name: "codex asks to trust hooks", kind: "codex", want: domain.AgentBlocked, screen: `
  Hooks need review
  10 hooks are new or changed.
  Hooks can run outside the sandbox
  after you trust them.
› 1. Review hooks
  2. Trust all and continue
  3. Continue without trusting (hooks
  enter confirm · esc skip
`},

	// Gemini CLI, from its snapshot tests.
	{name: "gemini asks to apply a change", kind: "gemini", want: domain.AgentBlocked, screen: `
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
	{name: "gemini asks to run a command, older", kind: "gemini", want: domain.AgentBlocked, screen: `
│ ?  Shell rm -rf build                                                        │
│                                                                              │
│ Allow execution of: 'rm'?                                                    │
│                                                                              │
│ ● 1. Yes, allow once                                                         │
│   2. Yes, allow always ...                                                   │
│   3. No, suggest changes (esc)                                               │
`},
	{name: "gemini thinking", kind: "gemini", want: domain.AgentWorking, screen: `
⠏ Reading the code (esc to cancel, 5s)

╭──────────────────────────────────────────────────────────────────────────────╮
│ >   Type your message or @path/to/file                                       │
╰──────────────────────────────────────────────────────────────────────────────╯
`},
	{name: "gemini at its prompt", kind: "gemini", want: domain.AgentIdle, screen: `
✦ I changed the handler to return 404 for missing users.

╭──────────────────────────────────────────────────────────────────────────────╮
│ >   Type your message or @path/to/file                                       │
╰──────────────────────────────────────────────────────────────────────────────╯
~/src/project (main*)        no sandbox        gemini-2.5-pro (99% context left)
`},

	// OpenCode, Amp and Cursor's agent.
	{name: "opencode asks for permission", kind: "opencode", want: domain.AgentBlocked, screen: `
△ Permission required
  $ rm -rf dist

  Allow once   Allow always   Reject
`},
	{name: "opencode working", kind: "opencode", want: domain.AgentWorking, screen: `
  ┃  Build  claude-sonnet                                   esc interrupt
`},
	{name: "amp waits for approval", kind: "amp", want: domain.AgentBlocked, screen: `
  Run this command?
  $ npm publish
  Approve   Allow all for this session   Deny with feedback
`},
	{name: "amp working", kind: "amp", want: domain.AgentWorking, screen: `
╰ smart  thinking ─────────────────────────────────────────────
`},
	{name: "cursor asks to run a command", kind: "cursor", want: domain.AgentBlocked, screen: `
  Waiting for approval...
  Run this command?
  $ make deploy
   → Run (once) (y)
     Skip (esc or n)
`},
	{name: "cursor working", kind: "cursor", want: domain.AgentWorking, screen: `
  ⬢ Generating  ctrl+c to stop
`},

	// Aider prints a line at a time.
	{name: "aider at its prompt", kind: "aider", want: domain.AgentIdle, screen: `
Applied edit to main.py
Commit 1a2b3c4 fix: handle empty input
> `},
	{name: "aider in architect mode, typing", kind: "aider", want: domain.AgentIdle, screen: `
architect> refactor the parser`},
	{name: "aider with a prompt being typed that wraps", kind: "aider", want: domain.AgentWorking, screen: `
Applied edit to main.py
> refactor the parser so that empty input
 is an error`},
	{name: "aider writing an answer that ends in the same rows", kind: "aider", want: domain.AgentWorking, screen: `
The issue asks for this:
> refactor the parser so that empty input
 is an error`},
	{name: "aider asks a question", kind: "aider", want: domain.AgentBlocked, screen: `
Add main.py to the chat? (Y)es/(N)o/(D)on't ask again [Yes]: `},
	{name: "aider asks in a narrow window", kind: "aider", want: domain.AgentBlocked, screen: `
Add main.py to the chat? (Y)es/(N)o/(D)on't
ask again [Yes]: `},
	{name: "aider asks in a window that splits every part", kind: "aider", want: domain.AgentBlocked, screen: `
Create new file? (Y)
es/(N)o [Ye
s]: n`},
	{name: "aider after a question in a narrow window", kind: "aider", want: domain.AgentWorking, screen: `
Add main.py to the chat? (Y)es/(N)o/(D)on't
ask again [Yes]: y
Added main.py to the chat`},
	{name: "aider after a question", kind: "aider", want: domain.AgentWorking, screen: `
Add main.py to the chat? (Y)es/(N)o/(D)on't ask again [Yes]: y
Added main.py to the chat
Waiting for claude-sonnet`},

	// An agent floe has no rules of its own for.
	{name: "an unknown agent asks", kind: "mystery", want: domain.AgentBlocked, screen: `
 Do you want to proceed?
 ❯ 1. Yes
   2. No (esc)
`},
	{name: "an unknown agent works", kind: "mystery", want: domain.AgentWorking, screen: `
 * Busy (esc to interrupt)
`},
	{name: "an unknown agent waits", kind: "mystery", want: domain.AgentIdle, screen: `
 > `},
	{name: "an empty screen", kind: "claude", want: domain.AgentIdle, screen: ``},
}

func TestAgentStateFromTheScreen(t *testing.T) {
	for _, c := range screenCases {
		t.Run(c.name, func(t *testing.T) {
			rows := strings.Split(strings.TrimPrefix(c.screen, "\n"), "\n")
			if got, _ := agentState(c.kind, rows, c.title); got != c.want {
				t.Errorf("state = %v, want %v; the rules saw:\n%s", got, c.want, strings.Join(screenLines(rows), "\n"))
			}
		})
	}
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

// Only the last rows count, so a prompt long gone from the bottom does not
// keep an agent blocked.
func TestAgentStateLooksOnlyAtTheBottom(t *testing.T) {
	rows := []string{" Do you want to proceed?", " ❯ 1. Yes", "   2. No (esc)"}
	for range screenRows {
		rows = append(rows, "⏺ more output")
	}
	if got, _ := agentState("claude", rows, ""); got != domain.AgentIdle {
		t.Fatalf("state = %v, want idle", got)
	}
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

func TestAgentKindFromTheProcess(t *testing.T) {
	for _, c := range []struct {
		name string
		p    procArgs
		want string
	}{
		{"claude on the path", procArgs{exe: "/opt/homebrew/Caskroom/claude-code/2.1.332/claude", args: []string{"claude"}}, "claude"},
		{"claude's native build, named for its version", procArgs{exe: "/Users/me/.local/share/claude/versions/2.0.14", args: []string{"/Users/me/.local/share/claude/versions/2.0.14", "--continue"}}, "claude"},
		{"claude from npm", procArgs{exe: "/usr/local/bin/node", args: []string{"node", "--no-warnings", "/usr/local/lib/node_modules/@anthropic-ai/claude-code/cli.js"}}, "claude"},
		{"claude's npm shim", procArgs{exe: "/usr/local/bin/node", args: []string{"node", "/usr/local/bin/claude"}}, "claude"},
		{"codex from npm", procArgs{exe: "/opt/homebrew/bin/node", args: []string{"node", "/opt/homebrew/bin/codex"}}, "codex"},
		{"codex's native binary", procArgs{exe: "/opt/homebrew/lib/node_modules/@openai/codex/vendor/aarch64-apple-darwin/codex/codex", args: []string{"codex"}}, "codex"},
		{"gemini", procArgs{args: []string{"node", "/usr/lib/node_modules/@google/gemini-cli/dist/index.js"}}, "gemini"},
		{"aider through python", procArgs{exe: "/usr/bin/python3.12", args: []string{"/usr/bin/python3.12", "/home/me/.local/bin/aider", "--model", "sonnet"}}, "aider"},
		{"a shell script named claude", procArgs{exe: "/bin/sh", args: []string{"/bin/sh", "./claude"}}, "claude"},
		{"cursor's agent", procArgs{args: []string{"node", "/Users/me/.local/share/cursor-agent/versions/2025.09.04/index.js"}}, "cursor"},
		{"named in the environment", procArgs{exe: "/bin/bash", args: []string{"bash", "my-wrapper"}, agent: "claude"}, "claude"},
		{"a login shell", procArgs{exe: "/bin/zsh", args: []string{"-zsh"}}, ""},
		{"an editor on a file called claude", procArgs{exe: "/usr/bin/vim", args: []string{"vim", "claude"}}, ""},
		{"node running something else", procArgs{exe: "/usr/local/bin/node", args: []string{"node", "server.js"}}, ""},
		{"a shell running a command line", procArgs{exe: "/bin/sh", args: []string{"sh", "-c", "vim claude"}}, ""},
		{"nothing known", procArgs{}, ""},
	} {
		if got := agentKind(c.p); got != c.want {
			t.Errorf("%s: kind = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestParseProcArgs(t *testing.T) {
	raw := []byte{3, 0, 0, 0}
	raw = append(raw, "/usr/local/bin/node\x00\x00\x00\x00"...)
	raw = append(raw, "node\x00/usr/local/bin/claude\x00--resume\x00"...)
	raw = append(raw, "HOME=/Users/me\x00FLOE_AGENT=claude\x00\x00junk"...)
	p, ok := parseProcArgs(raw)
	if !ok || p.exe != "/usr/local/bin/node" || strings.Join(p.args, " ") != "node /usr/local/bin/claude --resume" || p.agent != "claude" {
		t.Fatalf("parsed %+v, %v", p, ok)
	}
	for _, bad := range [][]byte{nil, {1, 0}, {2, 0, 0, 0, '/', 'x', 0, 'a', 0}} {
		if p, ok := parseProcArgs(bad); ok {
			t.Errorf("%q should not parse, got %+v", bad, p)
		}
	}
}
