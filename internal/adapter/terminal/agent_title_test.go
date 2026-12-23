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
