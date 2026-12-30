package hooks

import (
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/harness"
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

// Each has its own words for what it was last asked to do.
func TestEveryHarnessSaysWhatAPersonAsked(t *testing.T) {
	t.Parallel()
	const asked = `"Fix the login redirect"`
	for name, in := range map[string]string{
		harness.Claude:      `{"hook_event_name":"UserPromptSubmit","prompt":` + asked + `}`,
		harness.Codex:       `{"hook_event_name":"UserPromptSubmit","turn_id":"t1","prompt":` + asked + `}`,
		harness.Gemini:      `{"hook_event_name":"BeforeAgent","prompt":` + asked + `}`,
		harness.Qwen:        `{"hook_event_name":"UserPromptSubmit","prompt":` + asked + `}`,
		harness.Qoder:       `{"hook_event_name":"UserPromptSubmit","prompt":` + asked + `}`,
		harness.Droid:       `{"hook_event_name":"UserPromptSubmit","prompt":` + asked + `}`,
		harness.Copilot:     `{"hook_event_name":"UserPromptSubmit","prompt":` + asked + `}`,
		harness.Cursor:      `{"hook_event_name":"beforeSubmitPrompt","cursor_version":"2026.12.15","conversation_id":"c1","prompt":` + asked + `}`,
		harness.Grok:        `{"hook_event_name":"UserPromptSubmit","sessionId":"s1","promptId":"p1","prompt":` + asked + `}`,
		harness.Kimi:        `{"hook_event_name":"TurnStarted","agent_id":"main","turn_id":0,"origin_kind":"user","prompt":` + asked + `}`,
		harness.Antigravity: `{"hookEventName":"PreInvocation","conversationId":"c1","rootConversationId":"c1","lastUserInput":` + asked + `}`,
		// It says so before there is a run.
		harness.MastraCode: `{"hook_event_name":"UserPromptSubmit","user_message":` + asked + `}`,
	} {
		h, ok := HarnessNamed(name)
		if !ok {
			t.Fatalf("no %s", name)
		}
		r, err := h.Read([]byte(in))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !slices.ContainsFunc(r.Observations, func(o observed.Observation) bool {
			return o.What == observed.Prompted{Text: "Fix the login redirect"}
		}) {
			t.Errorf("%s says %+v", name, r.Observations)
		}
	}
}
