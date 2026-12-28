package hooks

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/observed"
)

func TestOnlyWhatAPersonTypedIsAPrompt(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"  Fix it\n":                         "Fix it",
		" \n":                                "",
		"<div> is not closed":                "<div> is not closed",
		"<task-notification>done":            "",
		"<system_reminder>\nBe brief":        "",
		strings.Repeat("é", 2*longestPrompt): strings.Repeat("é", longestPrompt),
	} {
		got := ""
		sayPrompt(func(what observed.Claim) { got = what.(observed.Prompted).Text }, text)
		if got != want {
			t.Errorf("%.30q: got %.30q, want %.30q", text, got, want)
		}
	}
}

func TestPromptsOfSubagentsAndTasksAreNotTheUsers(t *testing.T) {
	t.Parallel()
	for name, seen := range map[string][]observed.Observation{
		"codex's subagent":       CodexObservations(CodexInput{Event: "UserPromptSubmit", AgentID: "a1", Prompt: "Look"}),
		"grok's subagent":        GrokObservations(GrokInput{Event: "UserPromptSubmit", SubagentType: "explore", Session: "s2", PromptText: "Look"}),
		"kimi's task":            KimiObservations(KimiInput{Event: "TurnStarted", AgentID: kimiMain, PromptFrom: "task", Prompt: "Look"}),
		"antigravity's subagent": AntigravityObservations(AntigravityInput{Event: "PreInvocation", Root: "c1", Conversation: "c2", LastInput: "Look"}),
	} {
		if len(seen) == 0 {
			t.Errorf("%s: nothing observed", name)
		}
		for _, o := range seen {
			if what, ok := o.What.(observed.Prompted); ok {
				t.Errorf("%s: got %q", name, what.Text)
			}
		}
	}
}

func TestMakiSaysWhatItsTurnIsAbout(t *testing.T) {
	t.Parallel()
	var got []string
	for _, o := range MakiObservations(MakiInput{Event: "TurnStart", SessionID: "s", Text: "Fix it"}) {
		if what, ok := o.What.(observed.Prompted); ok {
			got = append(got, what.Text)
		}
	}
	if len(got) != 1 || got[0] != "Fix it" {
		t.Errorf("got %q", got)
	}
}
