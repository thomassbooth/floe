package hooks

import (
	"reflect"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// Inputs Claude Code 2.1.355 gave a hook, trimmed of what floe does not read.
const (
	capturedAsk     = `{"hook_event_name":"PreToolUse","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Which tools?","header":"Tools","options":[{"label":"Hammer","description":"hit"},{"label":"Saw","description":"cut"}],"multiSelect":true}]},"tool_use_id":"toolu_015"}`
	capturedSubBash = `{"agent_id":"abf","agent_type":"general-purpose","hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"touch sub.txt","description":"Create empty file sub.txt"},"tool_use_id":"toolu_011"}`
	capturedEdit    = `{"hook_event_name":"PreToolUse","tool_name":"Edit","tool_input":{"file_path":"/w/b.txt","old_string":"hello","new_string":"goodbye","replace_all":false},"tool_use_id":"toolu_01R"}`
	capturedWritten = `{"hook_event_name":"PostToolUse","tool_name":"Write","tool_input":{"file_path":"/w/b.txt","content":"hello\n"},"tool_use_id":"toolu_014"}`
)

func TestClaudeReportsCallsThatMayAsk(t *testing.T) {
	for _, tc := range []struct {
		name, in, ended string
		want            *domain.ToolCall
	}{
		{"question", capturedAsk, "", &domain.ToolCall{ID: "toolu_015", Action: domain.CallAsk, Items: []domain.QuestionItem{{
			Header: "Tools", Text: "Which tools?", Multi: true, FreeText: true,
			Options: []domain.QuestionOption{{Label: "Hammer", Description: "hit"}, {Label: "Saw", Description: "cut"}},
		}}}},
		{"subagent", capturedSubBash, "", &domain.ToolCall{ID: "toolu_011", Action: domain.CallRun, New: "touch sub.txt"}},
		{"edit", capturedEdit, "", &domain.ToolCall{ID: "toolu_01R", Action: domain.CallEdit, Path: "/w/b.txt", Old: "hello", New: "goodbye"}},
		{"over", capturedWritten, "toolu_014", nil},
		{"another tool", strings.Replace(capturedEdit, `"Edit"`, `"WebFetch"`, 1), "", nil},
		{"too long", strings.Replace(capturedEdit, "goodbye", strings.Repeat("a", maxCallText), 1), "", nil},
	} {
		in, err := ParseClaudeInput([]byte(tc.in))
		if err != nil {
			t.Fatal(err)
		}
		reports, ok := ClaudeReport(in)
		if !ok || len(reports) != 1 || reports[0].CallEnded != tc.ended || !reflect.DeepEqual(reports[0].Call, tc.want) {
			t.Errorf("%s: %+v", tc.name, reports)
		}
		if sub := reports[0].Task != nil; sub != (tc.name == "subagent") {
			t.Errorf("%s: about a subagent: %v", tc.name, sub)
		}
	}
}
