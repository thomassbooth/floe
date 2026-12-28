package hooks

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/observed"
)

// Shaped as docs.qoder.com/cli/hooks and the code of qodercli 1.2.4 have them.
// None was captured.
const (
	qoderBase     = `"session_id":"s1","transcript_path":"/x","cwd":"/src","workspace_dirs":["/src"],"model":"Auto","permission_mode":"default"`
	qoderStart    = `{` + qoderBase + `,"hook_event_name":"SessionStart","source":"startup"}`
	qoderPrompt   = `{` + qoderBase + `,"hook_event_name":"UserPromptSubmit","prompt":"Survey","request_set_id":"r1"}`
	qoderPre      = `{` + qoderBase + `,"hook_event_name":"PreToolUse","tool_name":"Bash","tool_input":{"command":"make"},"tool_use_id":"t1"}`
	qoderPost     = `{` + qoderBase + `,"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"make"},"tool_response":{},"tool_use_id":"t1"}`
	qoderAsks     = `{` + qoderBase + `,"hook_event_name":"Notification","notification_type":"permission_prompt","message":"Tool Bash requires confirmation","details":{"toolName":"Bash","toolUseId":"t1","input":{"command":"make"},"message":"x"}}`
	qoderQuestion = `{` + qoderBase + `,"hook_event_name":"Notification","notification_type":"permission_prompt","message":"Tool AskUserQuestion requires confirmation","details":{"toolName":"AskUserQuestion","toolUseId":"t1","input":{"questions":[{"question":"Which tests?","header":"Tests","options":[]}]}}}`
	qoderAgent    = `{` + qoderBase + `,"hook_event_name":"PreToolUse","tool_name":"Agent","tool_input":{"description":"Survey the tests","prompt":"Look","subagent_type":"Explore"},"tool_use_id":"t2"}`
	qoderSubStart = `{` + qoderBase + `,"hook_event_name":"SubagentStart","agent_id":"k1","agent_type":"Explore"}`
	qoderSubTool  = `{` + qoderBase + `,"agent_id":"k1","agent_type":"Explore","hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{},"tool_use_id":"t3"}`
	qoderSubStop  = `{` + qoderBase + `,"hook_event_name":"SubagentStop","agent_id":"k1","agent_type":"Explore","stop_hook_active":false}`
	qoderStop     = `{` + qoderBase + `,"hook_event_name":"Stop","stop_hook_active":false,"last_assistant_message":"Done"}`
	qoderFails    = `{` + qoderBase + `,"hook_event_name":"StopFailure","error":"rate_limit","error_details":"Too many requests"}`
	qoderEnds     = `{` + qoderBase + `,"hook_event_name":"QueryEnd","request_set_id":"r1","model":"auto","reason":"end_turn"}`
	qoderClears   = `{` + qoderBase + `,"hook_event_name":"SessionEnd","reason":"clear"}`
)

func TestWhatQoderSaysShowsWhatItDoes(t *testing.T) {
	t.Parallel()
	const idle, working, child = "idle turn 1", "working turn 1", ", Survey the tests "
	ends := func(reason string) string { return strings.Replace(qoderEnds, "end_turn", reason, 1) }
	form := func(what string) string {
		return `{` + qoderBase + `,"hook_event_name":"Notification","notification_type":"elicitation_` + what + `","message":"Your name?"}`
	}
	ofChild := func(hook string) string {
		return strings.Replace(hook, `{`, `{"agent_id":"k1","agent_type":"Explore",`, 1)
	}
	for name, c := range map[string]struct{ hooks, want []string }{
		"a tool that needs permission": {
			[]string{qoderStart, qoderPrompt, qoderPre, qoderAsks, qoderPost, qoderStop, qoderEnds},
			[]string{"idle turn 0", working, "permission turn 1", working, idle},
		},
		"a question": {
			[]string{qoderPrompt, qoderQuestion, qoderPost},
			[]string{working, "input turn 1", working},
		},
		"a form of an MCP server's": {
			[]string{qoderPrompt, form("dialog"), form("response")},
			[]string{working, "input turn 1", working},
		},
		"a form that is filled in elsewhere, as its server then says": {
			[]string{qoderPrompt, form("dialog"), form("complete")},
			[]string{working, "input turn 1", working},
		},
		"a turn that ran out of steps, or was stopped for a call refused again": {
			[]string{qoderPrompt, ends("max_turns"), qoderPrompt, qoderPre, qoderAsks, ends("repeated_tool_call_denied")},
			[]string{working, idle, "working turn 2", "permission turn 2", "idle turn 2"},
		},
		"an interrupt": {
			[]string{qoderPrompt, qoderPre, qoderAsks, ends("abort"), qoderPrompt},
			[]string{working, "permission turn 1", idle, "working turn 2"},
		},
		"failures": {
			[]string{qoderPrompt, qoderFails, ends("error"), qoderPrompt, ends("error"), qoderPrompt, ends("max_turns")},
			[]string{working, "failed turn 1", "working turn 2", "failed turn 2", "working turn 3", "idle turn 3"},
		},
		"a subagent that asks": {
			[]string{qoderPrompt, qoderAgent, qoderSubStart, qoderSubTool, ofChild(qoderAsks), ofChild(qoderPost), qoderSubStop, qoderStop, ofChild(qoderAsks), ofChild(qoderPost)},
			[]string{working, working + child + working, "permission turn 1" + child + working, working + child + working, working + child + "exited turn 1", idle + child + "exited turn 1", "permission turn 1" + child + "exited turn 1", idle + child + "exited turn 1"},
		},
		"a subagent that fails": {
			[]string{qoderPrompt, qoderAgent, qoderSubStart, ofChild(qoderFails)},
			[]string{working, working + child + working, working + child + "exited turn 1"},
		},
		"a subagent that goes on, or was stopped": {
			[]string{qoderPrompt, qoderAgent, qoderSubStart, qoderStop, qoderSubTool, qoderSubStop},
			[]string{working, working + child + working, idle + child + "exited turn 1"},
		},
		"a session that is cleared": {
			[]string{qoderPrompt, qoderClears, strings.Replace(qoderPrompt, `"s1"`, `"s2"`, 1)},
			[]string{working, idle, "working turn 2"},
		},
	} {
		t.Run(name, func(t *testing.T) { wantFollows(t, qoder, c.hooks, c.want...) })
	}
}

func TestQoderSaysNoMoreThanIsSo(t *testing.T) {
	t.Parallel()
	saysNothing(t, qoder,
		"{}",
		`{`+qoderBase+`,"hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{}}`,
		strings.Replace(qoderAsks, "permission_prompt", "auth_success", 1),
		qoderSubTool,
	)
	// As qodercli 1.2.6 counts them itself.
	for reason, want := range map[string]agent.TurnState{"max_turns": agent.Completed, "repeated_tool_call_denied": agent.Interrupted, "new": agent.EndUnknown} {
		r, err := readQoder([]byte(strings.Replace(qoderEnds, "end_turn", reason, 1)))
		if err != nil || len(r.Observations) != 1 || r.Observations[0].What != (observed.TurnEnded{How: want}) {
			t.Errorf("%s: %+v, %v", reason, r.Observations, err)
		}
	}
	r, err := readQoder([]byte(qoderQuestion))
	if err != nil || r.Dir != "/src" || r.Observations[0].What.(observed.Asked).Text != "Which tests?" {
		t.Errorf("%+v, %v", r, err)
	}
}

func TestQodersHooksComeAndGo(t *testing.T) {
	t.Parallel()
	path, err := qoder.SettingsPath(func(name string) string { return map[string]string{"QODER_CONFIG_DIR": "/q"}[name] })
	if err != nil || path != filepath.Join("/q", "settings.json") {
		t.Fatalf("they go in %q, %v", path, err)
	}
	checkHookFile(t, qoder, qoderHooks, settingsTexts["comments"], "Stop")
	checkQuiet(t, qoderHooks.command, "agent report --hook --kind qoder")
}
