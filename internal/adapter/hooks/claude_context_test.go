package hooks

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestClaudeContextRemindsTheAgentOfItsWindowsName(t *testing.T) {
	if !ClaudeAddsContext(ClaudeInput{Event: "UserPromptSubmit"}) {
		t.Fatal("no context for a prompt")
	}
	context := func(w domain.WindowInfo) string {
		t.Helper()
		var got claudeOutput
		if err := json.Unmarshal(ClaudeContext(w), &got); err != nil {
			t.Fatal(err)
		}
		if got.HookSpecificOutput.HookEventName != "UserPromptSubmit" {
			t.Fatalf("event %q", got.HookSpecificOutput.HookEventName)
		}
		return got.HookSpecificOutput.AdditionalContext
	}

	unnamed := context(domain.WindowInfo{SessionName: "work", Window: 3, Label: "✳ Claude Code"})
	if !strings.HasPrefix(unnamed, "You are in floe window work:3, which has no name yet.") ||
		strings.Contains(unnamed, "Claude Code") || !strings.Contains(unnamed, `floe rename-window "fix login"`) {
		t.Errorf("unnamed: %q", unnamed)
	}
	named := context(domain.WindowInfo{SessionName: "work", Window: 3, Label: "fix login", Named: true})
	if !strings.HasPrefix(named, `You are in floe window work:3, named "fix login". If this prompt starts a different task, rename it`) {
		t.Errorf("named: %q", named)
	}
}

func TestClaudeContextIsOnlyForTheAgentsPrompts(t *testing.T) {
	for _, in := range []ClaudeInput{
		{Event: "SessionStart"},
		{Event: "PreToolUse"},
		{Event: "Stop"},
		{Event: "UserPromptSubmit", AgentID: "a1"},
	} {
		if ClaudeAddsContext(in) {
			t.Errorf("context for %+v", in)
		}
	}
}
