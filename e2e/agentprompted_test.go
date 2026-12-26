package e2e

import "testing"

// Whatever an agent is, zoomed out it says what it was last asked to do. Each has
// its own words for that.
func TestZoomingOutSaysWhatEveryKindOfAgentWorksOn(t *testing.T) {
	t.Parallel()
	const asked = "Fix the login redirect"
	for _, tt := range []struct {
		kind, program string
		hooks         []string
		tell          string
	}{
		{kind: "claude", hooks: []string{`{"hook_event_name":"UserPromptSubmit","prompt":"` + asked + `"}`}},
		{kind: "codex", hooks: []string{`{"hook_event_name":"UserPromptSubmit","turn_id":"t1","prompt":"` + asked + `"}`}},
		{kind: "gemini", hooks: []string{`{"hook_event_name":"BeforeAgent","prompt":"` + asked + `"}`}},
		{kind: "qwen", hooks: []string{`{"hook_event_name":"UserPromptSubmit","prompt":"` + asked + `"}`}},
		{kind: "qoder", program: "qodercli", hooks: []string{`{"hook_event_name":"UserPromptSubmit","prompt":"` + asked + `"}`}},
		{kind: "droid", hooks: []string{`{"hook_event_name":"UserPromptSubmit","prompt":"` + asked + `"}`}},
		{kind: "copilot", hooks: []string{`{"hook_event_name":"UserPromptSubmit","prompt":"` + asked + `"}`}},
		{kind: "cursor", program: "cursor-agent", hooks: []string{`{"hook_event_name":"beforeSubmitPrompt","cursor_version":"2026.12.15","conversation_id":"c1","prompt":"` + asked + `"}`}},
		{kind: "grok", hooks: []string{`{"hook_event_name":"UserPromptSubmit","sessionId":"s1","promptId":"p1","prompt":"` + asked + `"}`}},
		{kind: "kimi", hooks: []string{`{"hook_event_name":"TurnStarted","agent_id":"main","turn_id":0,"origin_kind":"user","prompt":"` + asked + `"}`}},
		{kind: "antigravity", program: "agy", hooks: []string{`{"hookEventName":"PreInvocation","conversationId":"c1","rootConversationId":"c1","lastUserInput":"` + asked + `"}`}},
		// It says so before there is a run.
		{kind: "mastracode", hooks: []string{
			`{"hook_event_name":"UserPromptSubmit","user_message":"` + asked + `"}`,
			`{"hook_event_name":"AgentStart","run_id":"r1"}`,
		}},
		{kind: "opencode", tell: `{"event":"prompted","conversation":"c1","text":"` + asked + `"}`},
	} {
		t.Run(tt.kind, func(t *testing.T) {
			program := tt.program
			if program == "" {
				program = tt.kind
			}
			tm := startPlayer(t, program, "HOOKING "+plainPlayer, "ready")
			for _, input := range tt.hooks {
				tm.play("1", playerRequest{Kind: tt.kind, Input: input})
			}
			if tt.tell != "" {
				tm.play("1", playerRequest{Tell: tt.tell})
			}
			tm.zoomOut()
			tm.waitFor(asked)
		})
	}
}
