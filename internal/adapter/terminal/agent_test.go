package terminal

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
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
		{"one the user named", procArgs{exe: "/opt/bin/mycoder", args: []string{"mycoder"}}, "mycoder"},
		{"one the user named, through node", procArgs{exe: "/usr/bin/node", args: []string{"node", "/opt/bin/mycoder"}}, "mycoder"},
		{"nothing known", procArgs{}, ""},
	} {
		if got := agentKind(c.p, []string{"mycoder"}); got != c.want {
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
