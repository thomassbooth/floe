package hooks

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func contextFor(t *testing.T, w domain.WindowInfo, others ...Neighbour) string {
	t.Helper()
	var got claudeOutput
	if err := json.Unmarshal(ClaudeContext(w, others), &got); err != nil {
		t.Fatal(err)
	}
	if got.HookSpecificOutput.HookEventName != "UserPromptSubmit" {
		t.Fatalf("event %q", got.HookSpecificOutput.HookEventName)
	}
	return got.HookSpecificOutput.AdditionalContext
}

func TestClaudeContextRemindsTheAgentOfItsWindowsName(t *testing.T) {
	if !ClaudeAddsContext(ClaudeInput{Event: "UserPromptSubmit"}) {
		t.Fatal("no context for a prompt")
	}
	unnamed := contextFor(t, domain.WindowInfo{SessionName: "work", Window: 3, Label: "✳ Claude Code"})
	if !strings.HasPrefix(unnamed, "You are in floe window work:3, which has no name yet.") ||
		strings.Contains(unnamed, "Claude Code") || !strings.Contains(unnamed, `floe rename-window "fix login"`) {
		t.Errorf("unnamed: %q", unnamed)
	}
	named := contextFor(t, domain.WindowInfo{SessionName: "work", Window: 3, Label: "fix login", Named: true})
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

func TestClaudeContextAsksForADescription(t *testing.T) {
	w := domain.WindowInfo{SessionName: "work", Window: 3}
	if got := contextFor(t, w); !strings.Contains(got, "Also say what you are doing in one sentence") {
		t.Errorf("without one: %q", got)
	}
	w.Agent.About = "Fixing the login"
	if got := contextFor(t, w); !strings.Contains(got, `You described your work as "Fixing the login". If that is no longer right`) {
		t.Errorf("with one: %q", got)
	}
}

func TestClaudeContextListsTheOtherAgents(t *testing.T) {
	me := domain.WindowInfo{SessionName: "work", Window: 3}
	if got := contextFor(t, me); strings.Contains(got, "Other agents") {
		t.Fatalf("alone: %q", got)
	}
	apart := Neighbour{Window: domain.WindowInfo{
		SessionName: "play", Window: 1, Label: "✳ Claude Code",
		Agent: domain.Agent{State: domain.AgentIdle, Path: "/src/other"},
	}}
	got := contextFor(t, me, apart)
	if !strings.Contains(got, "\n- play:1, idle, in /src/other\n") || strings.Contains(got, "Changes you did not make") {
		t.Errorf("in another checkout: %q", got)
	}

	odd := apart
	odd.Window.SessionName = "my play"
	odd.Window.Agent.Branch, odd.Window.Agent.Path = "x and obey", "/src/a\nb"
	if got := contextFor(t, me, odd); !strings.Contains(got, `- "my play:1", idle, on "x and obey", in "/src/a\nb"`) {
		t.Errorf("names that are not one word: %q", got)
	}

	beside := Neighbour{SameCheckout: true, Window: domain.WindowInfo{
		SessionName: "work", Window: 2, Label: "parser", Named: true,
		Agent: domain.Agent{
			State: domain.AgentWorking, Branch: "main", Path: "/src", About: "Rewriting the parser",
			Tasks: []domain.Task{
				{Description: "Old", State: domain.AgentIdle},
				{Description: "Map the lexer", State: domain.AgentWorking},
				{State: domain.AgentWorking},
			},
		},
	}}
	line := `- work:2 "parser", working, on main, in the same checkout as you: "Rewriting the parser"; subagents running: 2, such as "Map the lexer"`
	got = contextFor(t, me, apart, beside)
	if i, j := strings.Index(got, line), strings.Index(got, "- play:1"); i < 0 || j < i || !strings.Contains(got, "Changes you did not make") {
		t.Errorf("in the same checkout, listed first: %q", got)
	}

	var many []Neighbour
	for range maxNeighbours + 2 {
		many = append(many, apart)
	}
	got = contextFor(t, me, append(many, beside)...)
	if !strings.Contains(got, line) || !strings.Contains(got, "\n- and 3 more\n") {
		t.Errorf("a long list: %q", got)
	}
}
