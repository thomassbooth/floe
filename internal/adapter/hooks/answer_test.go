package hooks

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/observed"
)

// answerOf is what a hook says the agent said at the end of its turn.
func answerOf(t *testing.T, h Harness, input string) string {
	t.Helper()
	r, err := h.Read([]byte(input))
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range r.Observations {
		if end, ok := o.What.(observed.TurnEnded); ok {
			return end.Said
		}
	}
	t.Fatalf("no turn ended: %+v", r.Observations)
	return ""
}

func TestTheEndOfATurnHasItsAnswer(t *testing.T) {
	t.Parallel()
	const want = "Two.\nOr three."
	for name, input := range map[string]string{
		"claude": `{"hook_event_name":"Stop","session_id":"s","last_assistant_message":"Two.\nOr three."}`,
		"codex":  `{"hook_event_name":"Stop","session_id":"s","turn_id":"t","last_assistant_message":"Two.\nOr three."}`,
		"grok":   `{"hook_event_name":"Stop","sessionId":"s","promptId":"p","lastAssistantMessage":"Two.\nOr three."}`,
		"gemini": `{"hook_event_name":"AfterAgent","session_id":"s","prompt_response":"Two.\nOr three."}`,
		"qwen":   `{"hook_event_name":"Stop","session_id":"s","last_assistant_message":"Two.\nOr three."}`,
		"qoder":  `{"hook_event_name":"Stop","session_id":"s","last_assistant_message":"Two.\nOr three."}`,
		"kimi":   `{"hook_event_name":"Stop","session_id":"s","client_type":"kimi_code_cli","agent_id":"main","turn_id":1,"response_text":"Two.\nOr three."}`,
		"maki":   `{"event":"TurnEnd","session_id":"s","reason":"finished","text":"Two.\nOr three."}`,
	} {
		h, ok := HarnessNamed(name)
		if !ok {
			t.Fatal(name)
		}
		if got := answerOf(t, h, input); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// The entries are shaped as others that read these files have them: the tests of
// kenn-io/agentsview for Droid, Cursor and Antigravity, and its parser and the SDK's
// documentation for Copilot. None were seen from the agents themselves.
func TestAnAnswerIsReadFromTheTranscript(t *testing.T) {
	t.Parallel()
	const (
		droidUser = `{"type":"message","id":"m1","message":{"role":"user","content":[{"type":"text","text":"How many?"}]}}`
		droidSays = `{"type":"message","id":"m2","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hm"},{"type":"text","text":"Two."}]}}`
		droidCall = `{"type":"message","id":"m3","message":{"role":"assistant","content":[{"type":"text","text":"I look."},{"type":"tool_use","id":"c","name":"Read","input":{}}]}}`
	)
	for _, tt := range []struct {
		name, harness, input, want string
		lines                      []string
	}{
		{"Droid", "droid", `{"hook_event_name":"Stop","session_id":"s","transcript_path":%q}`, "Two.", []string{
			`{"type":"session_start","id":"s"}`, droidUser, droidSays, `{"type":"todo_state","id":"x"}`, "",
		}},
		{"Droid before it wrote its answer", "droid", `{"hook_event_name":"Stop","session_id":"s","transcript_path":%q}`, "", []string{
			droidUser, droidSays, droidUser, "",
		}},
		{"Droid at a tool call", "droid", `{"hook_event_name":"Stop","session_id":"s","transcript_path":%q}`, "", []string{
			droidUser, droidCall, "",
		}},
		{"Cursor", "cursor", `{"hook_event_name":"stop","status":"completed","conversation_id":"c","cursor_version":"2026.12.15-99da7c2","transcript_path":%q}`, "Two.", []string{
			`{"role":"user","message":{"content":[{"type":"text","text":"How many?"}]}}`,
			`{"role":"assistant","message":{"content":[{"type":"text","text":"Two."}]}}`,
		}},
		{"Copilot", "copilot", `{"hook_event_name":"Stop","session_id":"s","transcript_path":%q}`, "Two.", []string{
			`{"type":"user.message","data":{"content":"How many?"}}`,
			`{"type":"assistant.message","data":{"content":"I look.","toolRequests":[{"toolCallId":"c"}]}}`,
			`{"type":"tool.execution_complete","data":{"toolCallId":"c"}}`,
			`{"type":"assistant.message","data":{"content":"Two.","toolRequests":[]}}`,
			`{"type":"assistant.turn_end","data":{}}`,
		}},
		{"Antigravity", "antigravity", `{"hookEventName":"Stop","conversationId":"c","rootConversationId":"c","terminationReason":"NO_TOOL_CALL","transcriptPath":%q}`, "Two.", []string{
			`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","content":"How many?"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","content":"Two.","thinking":"hm"}`,
			`{"step_index":2,"source":"SYSTEM","type":"CONVERSATION_HISTORY"}`,
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "transcript.jsonl")
			// More than is read, so that the first line lacks its beginning.
			long := `{"type":"message","message":{"role":"user","content":"` + strings.Repeat("x", transcriptTail) + "\"}}\n"
			if err := os.WriteFile(path, []byte(long+strings.Join(tt.lines, "\n")), 0o600); err != nil {
				t.Fatal(err)
			}
			h, _ := HarnessNamed(tt.harness)
			if got := answerOf(t, h, strings.Replace(tt.input, "%q", `"`+path+`"`, 1)); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestATranscriptIsWaitedForButNotForLong(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	const asked = `{"role":"user","message":{"content":"How many?"}}` + "\n"
	if err := os.WriteFile(path, []byte(asked), 0o600); err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(transcriptWait)
		_ = os.WriteFile(path, []byte(asked+`{"role":"assistant","message":{"content":"Two."}}`), 0o600)
	}()
	if got := lastSaid(path, roleEntry); got != "Two." {
		t.Errorf("got %q", got)
	}
	for _, path := range []string{"", "relative.jsonl", t.TempDir(), "/dev/null", filepath.Join(t.TempDir(), "gone")} {
		if got := lastSaid(path, roleEntry); got != "" {
			t.Errorf("%q: %q", path, got)
		}
	}
}
