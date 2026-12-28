package hooks

import (
	"reflect"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// qwenCalls puts a call into an input that Qwen Code 0.31.1 gave a hook, with
// what floe does not read left out.
func qwenCalls(tool, input string) string {
	return `{"session_id":"s1","cwd":"/src","hook_event_name":"PreToolUse","tool_name":"` + tool + `","tool_input":` + input + `,"tool_use_id":"toolu_1","tool_call_id":"call_1"}`
}

func TestQwenCallsThatMayAsk(t *testing.T) {
	t.Parallel()
	runs := qwenCalls("run_shell_command", `{"command":"touch a","is_background":false,"description":"Make a file"}`)
	edits := qwenCalls("edit", `{"file_path":"/src/a.js","old_string":"b","new_string":"c"}`)
	for _, tc := range []struct {
		name, in string
		want     *domain.ToolCall
	}{
		{"command", runs, &domain.ToolCall{ID: "call_1", Action: domain.CallRun, Dir: "/src", New: "touch a"}},
		{"command elsewhere", qwenCalls("run_shell_command", `{"command":"touch a","directory":"/tmp"}`),
			&domain.ToolCall{ID: "call_1", Action: domain.CallRun, Dir: "/tmp", Path: "/tmp", New: "touch a"}},
		{"file", qwenCalls("write_file", `{"file_path":"/src/a","content":"b\n"}`), &domain.ToolCall{ID: "call_1", Action: domain.CallCreate, Dir: "/src", Path: "/src/a", New: "b\n"}},
		{"edit", edits, &domain.ToolCall{ID: "call_1", Action: domain.CallEdit, Dir: "/src", Path: "/src/a.js", Old: "b", New: "c"}},
		{"edit of every match", strings.Replace(edits, `"new_string"`, `"replace_all":true,"new_string"`, 1),
			&domain.ToolCall{ID: "call_1", Action: domain.CallEdit, Dir: "/src", Path: "/src/a.js", Old: "b", New: "c", Note: "replace_all: true"}},
		{"edit that makes a file", strings.Replace(edits, `"b"`, `""`, 1), &domain.ToolCall{ID: "call_1", Action: domain.CallCreate, Dir: "/src", Path: "/src/a.js", New: "c"}},
		{"question", qwenCalls("ask_user_question", `{"questions":[{"question":"Which?","header":"H","multiSelect":true,"options":[{"label":"A","description":"a","recommended":true},{"label":"B","description":"b"}]}]}`),
			&domain.ToolCall{ID: "call_1", Action: domain.CallAsk, Dir: "/src", Items: []domain.QuestionItem{{
				Header: "H", Text: "Which?", Multi: true, FreeText: true,
				Options: []domain.QuestionOption{{Label: "A (Recommended)", Description: "a"}, {Label: "B", Description: "b"}},
			}}}},
		{"unknown parameter", strings.Replace(runs, `"is_background"`, `"as_root"`, 1), nil},
		{"other tool", qwenCalls("web_fetch", `{"url":"x"}`), nil},
		{"over", strings.Replace(runs, "PreToolUse", "PostToolUse", 1), nil},
		{"no directory", strings.Replace(runs, "/src", "", 1), nil},
		{"too long", strings.Replace(runs, "touch", strings.Repeat("a", maxCallText), 1), nil},
	} {
		r, err := readQwen([]byte(tc.in))
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(r.Call, tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.name, r.Call, tc.want)
		}
	}
}
