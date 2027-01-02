package agentscreen

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

type screenCase struct {
	name  string
	title string
	// want is AgentNone where no rule should match.
	want domain.AgentState
	// screen is one row per line. Leading blank rows stand for the rest of
	// a taller screen.
	screen string
}

func checkScreens(t *testing.T, kind string, cases []screenCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rows := strings.Split(strings.TrimPrefix(c.screen, "\n"), "\n")
			if got, _ := agentState(kind, rows, c.title); got != c.want {
				t.Errorf("state = %v, want %v; the rules saw:\n%s", got, c.want, strings.Join(screenLines(rows), "\n"))
			}
		})
	}
}

func TestGenericScreen(t *testing.T) {
	checkScreens(t, "mystery", []screenCase{
		{name: "an unknown agent asks", want: domain.AgentBlocked, screen: `
 Do you want to proceed?
 ❯ 1. Yes
   2. No (esc)
`},
		{name: "an unknown agent works", want: domain.AgentWorking, screen: `
 * Busy (esc to interrupt)
`},
		{name: "an unknown agent waits", want: domain.AgentNone, screen: `
 > `},
	})
}

// What an agent says itself outranks a guess at its screen, so only rules that
// were seen to fit a program can be sure of it.
func TestOnlyRulesSeenToFitAreSure(t *testing.T) {
	kinds := []string{"mystery"}
	for _, h := range harness.All() {
		kinds = append(kinds, h.Name)
	}
	for _, kind := range kinds {
		rules := rulesOf(kind)
		for name, rows := range map[string][]string{
			"esc to cancel":    {" Pick one", " esc to cancel"},
			"esc to interrupt": {" Busy (esc to interrupt)"},
			"a question":       {" Do you want to proceed?", " ❯ 1. Yes", "   2. No (esc)"},
		} {
			if state, sure := agentState(kind, rows, ""); sure && !rules.seen {
				t.Errorf("%s is surely %v by %s, which nobody saw it show", kind, state, name)
			}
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

func TestAgentKindFromTheProcess(t *testing.T) {
	for _, c := range []struct {
		name string
		p    Program
		want string
	}{
		{"claude on the path", Program{Exe: "/opt/homebrew/Caskroom/claude-code/2.1.332/claude", Args: []string{"claude"}}, "claude"},
		{"claude's native build, named for its version", Program{Exe: "/Users/me/.local/share/claude/versions/2.0.14", Args: []string{"/Users/me/.local/share/claude/versions/2.0.14", "--continue"}}, "claude"},
		{"claude from npm", Program{Exe: "/usr/local/bin/node", Args: []string{"node", "--no-warnings", "/usr/local/lib/node_modules/@anthropic-ai/claude-code/cli.js"}}, "claude"},
		{"claude's npm shim", Program{Exe: "/usr/local/bin/node", Args: []string{"node", "/usr/local/bin/claude"}}, "claude"},
		{"codex from npm", Program{Exe: "/opt/homebrew/bin/node", Args: []string{"node", "/opt/homebrew/bin/codex"}}, "codex"},
		{"codex's native binary", Program{Exe: "/opt/homebrew/lib/node_modules/@openai/codex/vendor/aarch64-apple-darwin/codex/codex", Args: []string{"codex"}}, "codex"},
		{"gemini", Program{Args: []string{"node", "/usr/lib/node_modules/@google/gemini-cli/dist/index.js"}}, "gemini"},
		{"aider through python", Program{Exe: "/usr/bin/python3.12", Args: []string{"/usr/bin/python3.12", "/home/me/.local/bin/aider", "--model", "sonnet"}}, "aider"},
		{"aider through a framework's python on macOS", Program{Exe: "/opt/homebrew/Cellar/python@3.15/3.15.3/Frameworks/Python.framework/Versions/3.15/Resources/Python.app/Contents/MacOS/Python", Args: []string{"/opt/homebrew/Cellar/python@3.15/3.15.3/Frameworks/Python.framework/Versions/3.15/Resources/Python.app/Contents/MacOS/Python", "/usr/local/bin/aider"}}, "aider"},
		{"a shell script named claude", Program{Exe: "/bin/sh", Args: []string{"/bin/sh", "./claude"}}, "claude"},
		{"named in the environment", Program{Exe: "/bin/bash", Args: []string{"bash", "my-wrapper"}, Agent: "claude"}, "claude"},
		{"a login shell", Program{Exe: "/bin/zsh", Args: []string{"-zsh"}}, ""},
		{"an editor on a file called claude", Program{Exe: "/usr/bin/vim", Args: []string{"vim", "claude"}}, ""},
		{"node running something else", Program{Exe: "/usr/local/bin/node", Args: []string{"node", "server.js"}}, ""},
		{"a shell running a command line", Program{Exe: "/bin/sh", Args: []string{"sh", "-c", "vim claude"}}, ""},
		{"one the user named", Program{Exe: "/opt/bin/mycoder", Args: []string{"mycoder"}}, "mycoder"},
		{"one the user named, through node", Program{Exe: "/usr/bin/node", Args: []string{"node", "/opt/bin/mycoder"}}, "mycoder"},
		{"nothing known", Program{}, ""},

		{"npx, by its title", Program{Exe: "/opt/homebrew/bin/node", Args: []string{"npm exec @anthropic-ai/claude-code --resume", "", "", ""}}, "claude"},
		{"npx, before it sets one", Program{Exe: "/opt/homebrew/bin/node", Args: []string{"node", "/opt/homebrew/bin/npx", "-y", "@openai/codex@latest"}}, "codex"},
		{"npx with the package apart", Program{Args: []string{"npx", "-p", "@google/gemini-cli", "gemini"}}, "gemini"},
		{"bunx", Program{Args: []string{"bunx", "opencode-ai@1.2.3"}}, "opencode"},
		{"pnpm", Program{Args: []string{"node", "/usr/bin/pnpm", "dlx", "@github/copilot"}}, "copilot"},
		{"uv", Program{Args: []string{"uv", "tool", "run", "--from", "aider-chat", "aider"}}, "aider"},
		{"sudo", Program{Exe: "/usr/bin/sudo", Args: []string{"sudo", "claude"}}, "claude"},
		{"sudo as someone", Program{Exe: "/usr/bin/sudo", Args: []string{"sudo", "-E", "-u", "bob", "PATH=/x", "claude", "--resume"}}, "claude"},
		{"several in a row", Program{Args: []string{"sudo", "env", "A=b", "npx", "@anthropic-ai/claude-code"}}, "claude"},
		{"fsb", Program{Exe: "/Users/me/.cargo/bin/fsb", Args: []string{"fsb", "claude"}}, "claude"},
		{"a python module", Program{Args: []string{"python3", "-m", "aider"}}, "aider"},
		{"claude's package on its own", Program{Exe: "/usr/lib/node_modules/@anthropic-ai/claude-code/bin/claude.exe", Args: []string{"claude"}}, "claude"},
		{"amp in a thread", Program{Args: []string{"amp", "threads", "continue"}}, "amp"},
		{"amp with options", Program{Args: []string{"amp", "--executor", "local"}}, "amp"},
		{"copilot with a prompt", Program{Args: []string{"copilot", "-i", "deploy"}}, "copilot"},
		{"hermes with options", Program{Args: []string{"hermes", "--continue"}}, "hermes"},

		{"the AWS Copilot CLI", Program{Exe: "/usr/local/bin/copilot", Args: []string{"copilot", "svc", "deploy"}}, ""},
		{"an editor called amp", Program{Exe: "/usr/bin/amp", Args: []string{"amp", "notes.txt"}}, ""},
		{"letta's server", Program{Exe: "/usr/bin/python3", Args: []string{"python3", "/usr/bin/letta", "server"}}, ""},
		{"an engine called hermes", Program{Exe: "/usr/bin/hermes", Args: []string{"hermes", "-O", "a.js"}}, ""},
		{"a script in a checkout of cursor-agent", Program{Args: []string{"node", "/src/cursor-agent/build.js"}}, ""},
		{"a script in a checkout of opencode-ai", Program{Args: []string{"node", "/src/opencode-ai/test.js"}}, ""},
		{"a dependency of an agent", Program{Args: []string{"node", "/usr/lib/node_modules/@openai/codex/node_modules/tool/cli.js"}}, ""},
		{"a module that node loads first", Program{Args: []string{"node", "--require", "pi", "x.js"}}, ""},
		{"a shell's command line", Program{Args: []string{"zsh", "-c", "pi"}}, ""},
		{"a login shell's command line", Program{Args: []string{"zsh", "-lc", "pi"}}, ""},
		{"code for node", Program{Args: []string{"node", "-e", "pi"}}, ""},
		{"a user that sudo runs as", Program{Args: []string{"sudo", "-u", "claude", "ls"}}, ""},
		{"a file that sudo edits", Program{Args: []string{"sudo", "-e", "claude"}}, ""},
		{"fsb's own shell", Program{Exe: "/usr/local/bin/fsb", Args: []string{"fsb", "--clone"}}, ""},
		{"a variable that fsb passes in", Program{Args: []string{"fsb", "--env", "claude", "ls"}}, ""},
		{"a sandbox that fsb joins", Program{Args: []string{"fsb", "--join", "claude", "ls"}}, ""},
		{"what fsb would allow", Program{Args: []string{"fsb", "--dry-run", "claude"}}, ""},
		{"npm doing something else", Program{Args: []string{"npm install claude", "", ""}}, ""},

		{"one the user ruled out", Program{Exe: "/usr/bin/droid", Args: []string{"droid"}}, ""},
		{"one the user ruled out, through node", Program{Args: []string{"node", "/usr/bin/droid"}}, ""},
		{"one the user ruled out by floe's name for it", Program{Args: []string{"cursor-agent"}}, ""},
		{"one the user ruled out, but named by the environment", Program{Args: []string{"droid"}, Agent: "droid"}, "droid"},
	} {
		if got := Kind(c.p, Naming{Agents: []string{"mycoder"}, Others: []string{"droid", "cursor"}}); got != c.want {
			t.Errorf("%s: kind = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestAgentKindWithNothingSaidByTheUser(t *testing.T) {
	for _, args := range [][]string{
		{"node", "/Users/me/.local/share/cursor-agent/versions/2025.09.04/index.js"},
		{"/Users/me/.local/bin/cursor-agent", "--use-system-ca", "/Users/me/.local/share/cursor-agent/versions/2025.09.04/index.js"},
	} {
		if got := Kind(Program{Args: args}, Naming{}); got != "cursor" {
			t.Errorf("%q: kind = %q", args, got)
		}
	}
}
