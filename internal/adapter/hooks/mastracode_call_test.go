package hooks

import (
	"reflect"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// Inputs that MastraCode 0.52.3 gave a hook, trimmed of what floe does not read.
const (
	mastraRuns    = `{"session_id":"s","cwd":"/srv","hook_event_name":"PermissionRequest","run_id":"r","tool_call_id":"call_1","permission_kind":"tool_approval","tool_name":"execute_command","tool_input":{"description":"Saying hi","command":"echo hi"}}`
	mastraMayAsk  = `{"session_id":"s","cwd":"/srv","hook_event_name":"PermissionRequest","run_id":"r","tool_call_id":"call_1","permission_kind":"tool_approval","tool_name":"ask_user","tool_input":{"question":"Which?","options":[{"label":"A","description":"first","recommended":true},{"label":"B"}],"selectionMode":"single_select"}}`
	mastraGrants  = `{"session_id":"s","cwd":"/srv","hook_event_name":"PermissionRequest","run_id":"r","tool_call_id":"call_1","permission_kind":"sandbox_access","tool_name":"request_access","tool_input":{"kind":"sandbox_access_request","path":"/etc","reason":"To read hosts"}}`
	mastraGranted = `{"session_id":"s","cwd":"/srv","hook_event_name":"PermissionResult","run_id":"r","tool_call_id":"call_1","permission_kind":"sandbox_access","tool_name":"request_access","tool_input":{"path":"/etc","reason":"To read hosts"},"decision":"denied"}`
)

var mastraAsksNow = strings.Replace(mastraMayAsk, "tool_approval", "ask_question", 1)

func mastraIn(t *testing.T, data string) MastraInput {
	t.Helper()
	in, err := ParseMastraInput([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func TestWhatMastraCodeAsksAbout(t *testing.T) {
	t.Parallel()
	args := func(input string) string {
		return strings.Replace(mastraRuns, `{"description":"Saying hi","command":"echo hi"}`, input, 1)
	}
	asked := func(input string) string {
		before, _, _ := strings.Cut(mastraAsksNow, `"tool_input":`)
		return before + `"tool_input":` + input + `}`
	}
	use := func(dir, text string) *domain.ToolCall {
		return &domain.ToolCall{Action: domain.CallUse, Dir: dir, New: text}
	}
	for name, tc := range map[string]struct {
		in   string
		want *domain.ToolCall
	}{
		"command": {mastraRuns, use("/srv", "Allow execute_command?\ndescription: Saying hi\ncommand: echo hi")},
		"all that it is given": {args(`{"command":"ls","cwd":"/etc","timeout":5,"tail":null,"background":true}`),
			use("", "Allow execute_command?\ncommand: ls\ncwd: /etc\ntimeout: 5\nbackground: true")},
		"nothing given":  {strings.Replace(args(`{}`), "execute_command", "stop", 1), use("", "Allow stop?\n(none)")},
		"may it ask":     {mastraMayAsk, use("", "Allow?\nWhich?\n\n  A\n  B")},
		"no directory":   {strings.Replace(mastraRuns, `"/srv"`, `""`, 1), nil},
		"control":        {args(`{"command":"ls \u001b[8m; rm -rf ."}`), nil},
		"turned around":  {args(`{"command":"ls \u202e"}`), nil},
		"too long":       {args(`{"command":"` + strings.Repeat("a", maxCallText) + `"}`), nil},
		"no ID":          {strings.Replace(mastraRuns, "call_1", "", 1), nil},
		"plan":           {strings.Replace(mastraRuns, "tool_approval", "plan_approval", 1), nil},
		"is only a call": {strings.Replace(mastraRuns, "PermissionRequest", "PreToolUse", 1), nil},
		"question": {mastraAsksNow, &domain.ToolCall{Items: []domain.QuestionItem{{Text: "Which?", FreeText: true,
			Options: []domain.QuestionOption{{Label: "A", Description: "(recommended) first"}, {Label: "B"}}}}}},
		"several answers": {asked(`{"question":"Which?","options":[{"label":"A"},{"label":"B"}],"selectionMode":"multi_select"}`),
			&domain.ToolCall{Items: []domain.QuestionItem{{Text: "Which?", Multi: true, Options: []domain.QuestionOption{{Label: "A"}, {Label: "B"}}}}}},
		"nothing to choose from": {asked(`{"question":"Which?"}`), &domain.ToolCall{Items: []domain.QuestionItem{{Text: "Which?", FreeText: true}}}},
		"directory": {mastraGrants, &domain.ToolCall{Items: []domain.QuestionItem{{Text: "Grant sandbox access to \"/etc\"?\nReason: To read hosts",
			Options: []domain.QuestionOption{{Label: "Yes", Description: "Allow access to this directory"}, {Label: "No", Description: "Deny access"}}}}}},
	} {
		got := MastraCall(mastraIn(t, tc.in))
		if got != nil {
			got.ID = ""
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, tc.want)
		}
	}
}

// All of them can have the ID of one tool call.
func TestMastraCodesRequestsAreToldApart(t *testing.T) {
	t.Parallel()
	seen := map[string]string{}
	for _, in := range []string{mastraRuns, strings.Replace(mastraRuns, "echo hi", "echo ho", 1), mastraMayAsk, mastraAsksNow, mastraGrants} {
		id := MastraCall(mastraIn(t, in)).ID
		if other, ok := seen[id]; ok {
			t.Errorf("one ID for\n%s\n%s", other, in)
		}
		seen[id] = in
	}
	if mastraIn(t, mastraMayAsk).request() == mastraIn(t, mastraAsksNow).request() {
		t.Error("that it may ask settles what it then asks")
	}
	// What it gives a tool is not told in the same way again.
	if mastraIn(t, mastraGrants).request() != mastraIn(t, mastraGranted).request() {
		t.Error("the answer does not settle the request")
	}
}
