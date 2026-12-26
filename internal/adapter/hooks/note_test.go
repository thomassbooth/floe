package hooks

import (
	"strings"
	"testing"
)

func TestClaudeIsToldOfFloeOnlyWhenItsSessionStarts(t *testing.T) {
	for _, source := range []string{"startup", "resume", "clear", "compact"} {
		r, err := readClaude([]byte(`{"hook_event_name":"SessionStart","session_id":"s1","source":"` + source + `"}`))
		if err != nil || !strings.HasPrefix(string(r.Context), `{"hookSpecificOutput":{"hookEventName":"SessionStart","additionalContext":"You are in a window of floe`) {
			t.Errorf("%s: %q, %v", source, r.Context, err)
		}
	}
	for _, input := range []string{
		`{"hook_event_name":"UserPromptSubmit","session_id":"s1","prompt":"Fix it"}`,
		`{"hook_event_name":"PreToolUse","session_id":"s1","tool_name":"Bash"}`,
		`{"hook_event_name":"Stop","session_id":"s1"}`,
		`{"hook_event_name":"SessionStart","session_id":"s1","agent_id":"a1"}`,
	} {
		if r, err := readClaude([]byte(input)); err != nil || r.Context != nil {
			t.Errorf("%s adds %q, %v", input, r.Context, err)
		}
	}
}
