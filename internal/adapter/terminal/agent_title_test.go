package terminal

import "testing"

func TestTheTaskInAnAgentsTitle(t *testing.T) {
	for _, tc := range []struct{ kind, title, want string }{
		{"claude", "✳ Fix the login", "Fix the login"},
		{"claude", "⠂ Fix the login", "Fix the login"},
		{"claude", "◐ Fix the login", "Fix the login"},
		{"claude", "✳ Claude Code", ""},
		{"claude", "me@home: ~/project", ""},
		{"claude", "", ""},
		{"codex", "Fix the login | project", "Fix the login"},
		{"codex", "⠹ Fix the login | project", "Fix the login"},
		{"codex", "[ ! ] Action Required | Fix the login | project", "Fix the login"},
		{"codex", "[ . ] Action Required | project", ""},
		{"codex", "⠹ project", ""},
		{"codex", "project", ""},
		{"codex", "⠹ Fix the login | project | 01a2a3c3-73e2-75e3-9aa0-2002c...", "Fix the login"},
		{"codex", "⠹ 01a2a3c3-73e2-75e3-9aa0-2002c3d4e5f6 | project", ""},
		{"opencode", "OC | Fix a | b", "Fix a | b"},
		{"opencode", "OpenCode", ""},
		{"gemini", "◇  Ready (project)", ""},
		{"", "✳ Fix the login", ""},
	} {
		if got := agentTask(tc.kind, tc.title); got != tc.want {
			t.Errorf("%s titled %q works on %q, want %q", tc.kind, tc.title, got, tc.want)
		}
	}
}

func TestTheConversationAnAgentIsIn(t *testing.T) {
	const one, two = "01a2a3c3-73e2-75e3-9aa0-2002c3d4e5f6", "01a2a3c4-4544-7f41-a9cb-909d50b597ff"
	resume := []string{"/opt/codex", "resume", one, "--no-daemon"}
	for _, tc := range []struct {
		name, kind string
		resume     []string
		title      string
		want       string
	}{
		{"a command", "codex", resume, "Fix the login | project", one},
		{"a title", "codex", nil, "⠹ Fix the login | project | " + two[:29] + "...", two[:29]},
		{"a title with nothing else", "codex", nil, "⠹ " + two[:29] + "...", two[:29]},
		{"both", "codex", resume, two, one},
		{"another command", "codex", []string{"codex", "--last"}, "project", ""},
		{"an ID in the task", "codex", nil, "look at " + two + " | project", ""},
		{"neither", "codex", nil, "", ""},
		{"another agent", "claude", resume, two, ""},
	} {
		if got := agentConversation(tc.kind, tc.resume, tc.title); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
