package hooks

import (
	"reflect"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// Inputs that Kimi Code 2.11.0 gave a hook, but for the directories and what floe
// does not read.
const (
	kimiSays       = `{"session_id":"s","cwd":"/srv","client_type":"kimi_code_cli","agent_id":"main","tool_call_id":"call_1",`
	kimiAsksToRun  = kimiSays + `"hook_event_name":"PermissionRequest","tool_name":"Bash","display":{"kind":"command","command":"./mark.sh bg","cwd":"/srv/repo","description":"In the background","language":"bash"},"tool_input":{"command":"./mark.sh bg","description":"In the background","run_in_background":true,"timeout":60}}`
	kimiAppends    = kimiSays + `"hook_event_name":"PermissionRequest","tool_name":"Write","display":{"kind":"file_io","operation":"write","path":"/srv/repo/fox.txt","content":"one\n"},"tool_input":{"path":"fox.txt","content":"one\n","mode":"append"}}`
	kimiEditsAll   = kimiSays + `"hook_event_name":"PermissionRequest","tool_name":"Edit","display":{"kind":"file_io","operation":"edit","path":"/srv/repo/fox.txt","before":"the","after":"a"},"tool_input":{"path":"fox.txt","old_string":"the","new_string":"a","replace_all":true}}`
	kimiAsksWhich  = kimiSays + `"hook_event_name":"PreToolUse","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Which tests?","options":[{"label":"Unit","description":"Fast ones"},{"label":"Bench","description":""}],"multi_select":true,"header":"Tests"}]}}`
	kimiWasAllowed = kimiSays + `"hook_event_name":"PermissionResult","tool_name":"Bash","decision":"approved"}`
)

func TestKimiCallsThatMayAsk(t *testing.T) {
	t.Parallel()
	run := func(note string) *domain.ToolCall {
		return &domain.ToolCall{ID: "call_1", Action: domain.CallRun, Dir: "/srv/repo", New: "./mark.sh bg", About: "In the background", Note: note}
	}
	write := func(note string) *domain.ToolCall {
		return &domain.ToolCall{ID: "call_1", Action: domain.CallCreate, Path: "/srv/repo/fox.txt", New: "one\n", Note: note}
	}
	edit := &domain.ToolCall{ID: "call_1", Action: domain.CallEdit, Path: "/srv/repo/fox.txt", Old: "the", New: "a"}
	all := *edit
	all.Note = "It changes every place in the file that has this text."
	const background = `,"run_in_background":true`
	for _, tc := range []struct {
		name, in, old, new string
		want               *domain.ToolCall
	}{
		{"in the background", kimiAsksToRun, "", "", run("It runs in the background, for up to 60 seconds.")},
		{"without a limit", kimiAsksToRun, `,"timeout":60`, "", run("It runs in the background.")},
		{"in front", kimiAsksToRun, background + `,"timeout":60`, "", run("")},
		{"with a limit", kimiAsksToRun, background, "", run("After 60 seconds it goes on in the background.")},
		{"unknown setting", kimiAsksToRun, background, `,"as_root":true`, nil},
		{"append", kimiAppends, "", "", write("It adds this to the end of the file.")},
		{"overwrite", kimiAppends, `,"mode":"append"`, "", write("It replaces the file if there is one.")},
		{"unknown mode", kimiAppends, `"append"`, `"patch"`, nil},
		{"every place", kimiEditsAll, "", "", &all},
		{"one place", kimiEditsAll, `,"replace_all":true`, "", edit},
		{"question", kimiAsksWhich, "", "", &domain.ToolCall{ID: "call_1", Action: domain.CallAsk, Items: []domain.QuestionItem{{
			Header: "Tests", Text: "Which tests?", Multi: true, FreeText: true,
			Options: []domain.QuestionOption{{Label: "Unit", Description: "Fast ones"}, {Label: "Bench"}},
		}}}},
		{"question that waits for nobody", kimiAsksWhich, `"questions":[`, `"background":true,"questions":[`, nil},
		{"settled", kimiWasAllowed, "", "", &domain.ToolCall{ID: "call_1"}},
		// Another hook may still change it.
		{"before permission", kimiAsksToRun, "PermissionRequest", "PreToolUse", nil},
		{"another tool", kimiAsksToRun, `"Bash"`, `"TaskStop"`, nil},
		{"another client", kimiAsksToRun, "kimi_code_cli", "kimi_cli", nil},
		{"no ID", kimiAsksToRun, "call_1", "", nil},
		{"too long", kimiAsksToRun, "./mark.sh bg", strings.Repeat("a", maxCallText), nil},
	} {
		if !strings.Contains(tc.in, tc.old) {
			t.Fatalf("%s: no %q", tc.name, tc.old)
		}
		input := tc.in
		if tc.old != "" {
			input = strings.ReplaceAll(input, tc.old, tc.new)
		}
		in, err := ParseKimiInput([]byte(input))
		if err != nil {
			t.Fatal(err)
		}
		if got := KimiCall(in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
