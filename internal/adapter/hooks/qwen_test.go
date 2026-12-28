package hooks

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/observed"
)

// Shaped as the source of QwenLM/qwen-code at ea2b7be1 (0.31.0) sends them, in
// packages/core/src/hooks and core/coreToolScheduler.ts. None was captured.
const (
	qwenBase     = `"session_id":"s1","transcript_path":"/x","cwd":"/src","timestamp":"2026-12-23T10:00:00.000Z","permission_mode":"default"`
	qwenStart    = `{` + qwenBase + `,"hook_event_name":"SessionStart","source":"startup","model":"qwen3"}`
	qwenPrompt   = `{` + qwenBase + `,"hook_event_name":"UserPromptSubmit","prompt_id":"s1########1","prompt":"Survey"}`
	qwenPre      = `{` + qwenBase + `,"hook_event_name":"PreToolUse","tool_name":"run_shell_command","tool_input":{"command":"make"},"tool_use_id":"toolu_1_a","tool_call_id":"call_1"}`
	qwenPost     = `{` + qwenBase + `,"hook_event_name":"PostToolUse","tool_name":"run_shell_command","tool_input":{"command":"make"},"tool_response":{},"tool_use_id":"toolu_1_a","tool_call_id":"call_1"}`
	qwenAsks     = `{` + qwenBase + `,"hook_event_name":"Notification","message":"Qwen Code needs your permission to use run_shell_command","notification_type":"permission_prompt","title":"Permission needed"}`
	qwenRests    = `{` + qwenBase + `,"hook_event_name":"Notification","message":"Qwen Code is waiting for your input","notification_type":"idle_prompt","title":"Waiting for input"}`
	qwenAgent    = `{` + qwenBase + `,"hook_event_name":"PreToolUse","tool_name":"agent","tool_input":{"description":"Survey the tests","prompt":"Look","subagent_type":"Explore"},"tool_use_id":"toolu_2_b","tool_call_id":"call_2"}`
	qwenSubStart = `{` + qwenBase + `,"hook_event_name":"SubagentStart","agent_id":"Explore-call_2","agent_type":"Explore"}`
	qwenSubAsks  = `{` + qwenBase + `,"hook_event_name":"Notification","agent_id":"Explore-call_2","message":"Qwen Code needs your permission to use edit","notification_type":"permission_prompt"}`
	qwenSubStop  = `{` + qwenBase + `,"hook_event_name":"SubagentStop","agent_id":"Explore-call_2","agent_type":"Explore","stop_hook_active":false,"background_tasks":[],"crons":[]}`
	qwenStop     = `{` + qwenBase + `,"hook_event_name":"Stop","prompt_id":"s1########1","stop_hook_active":false,"last_assistant_message":"Done","background_tasks":[],"crons":[]}`
	qwenFails    = `{` + qwenBase + `,"hook_event_name":"StopFailure","error":"server_error","error_details":"503 Overloaded","last_assistant_message":"[API Error: 503 Overloaded]"}`
	qwenEnd      = `{` + qwenBase + `,"hook_event_name":"SessionEnd","reason":"clear"}`
)

func TestWhatQwenSaysShowsWhatItDoes(t *testing.T) {
	t.Parallel()
	const idle, working, child = "idle turn 1", "working turn 1", ", Survey the tests "
	busy := strings.Replace(qwenStop, `"background_tasks":[]`, `"background_tasks":[{"id":"Explore-call_2","status":"running","agent_type":"Explore","started_at":"x"}]`, 1)
	other := func(hook string) string { return strings.ReplaceAll(hook, "call_2", "call_3") }
	// tasks has a hook list the two subagents as Qwen Code 0.32.0 does, in the
	// foreground or not.
	tasks := func(hook, first, second string) string {
		return strings.Replace(hook, `"background_tasks":[]`, `"background_tasks":[`+
			`{"id":"Explore-call_2","status":"`+first+`","agent_type":"Explore","started_at":"x","description":"Survey the tests"},`+
			`{"id":"Explore-call_3","status":"`+second+`","agent_type":"Explore","started_at":"x","description":"Survey the tests"}]`, 1)
	}
	for name, c := range map[string]struct{ hooks, want []string }{
		"a tool that needs permission": {
			[]string{qwenStart, qwenRests, qwenPrompt, qwenAsks, qwenPre, qwenPost, qwenStop, qwenRests},
			[]string{"idle turn 0", working, "permission turn 1", working, idle},
		},
		"a question": {
			[]string{qwenPrompt, strings.Replace(qwenAsks, "run_shell_command", "ask_user_question", 1)},
			[]string{working, "input turn 1"},
		},
		"two at once": {
			[]string{qwenPrompt, qwenAsks, strings.Replace(qwenAsks, "run_shell_command", "edit", 1), qwenPre, qwenAsks},
			[]string{working, "permission turn 1", working, "permission turn 1"},
		},
		"an interrupt": {
			[]string{qwenPrompt, qwenPre, qwenRests, qwenPrompt},
			[]string{working, idle, "working turn 2"},
		},
		"a failure, told before and after it rests": {
			[]string{qwenPrompt, qwenFails, qwenRests, qwenPrompt, qwenRests, qwenFails},
			[]string{working, "failed turn 1", "working turn 2", "idle turn 2", "failed turn 2"},
		},
		"a subagent in the background that asks": {
			[]string{qwenPrompt, qwenAgent, qwenSubStart, busy, qwenRests, qwenSubAsks, qwenSubStop},
			[]string{working, working + child + working, idle + child + working, idle + child + "permission turn 1", idle + child + "exited turn 1"},
		},
		"a subagent that was stopped": {
			[]string{qwenPrompt, qwenAgent, qwenSubStart, qwenStop},
			[]string{working, working + child + working, idle + child + "exited turn 1"},
		},
		"a subagent stopped while the main agent rests, which the end of another tells": {
			[]string{qwenPrompt, qwenAgent, qwenSubStart, other(qwenAgent), other(qwenSubStart),
				tasks(qwenStop, "running", "running"), tasks(other(qwenSubStop), "cancelled", "running")},
			[]string{working, working + child + working, working + child + working + child + working,
				idle + child + working + child + working, idle + child + "exited turn 1" + child + "exited turn 1"},
		},
		"a subagent that ends beside one in the foreground": {
			[]string{qwenPrompt, qwenAgent, qwenSubStart, other(qwenAgent), other(qwenSubStart), tasks(other(qwenSubStop), "running", "completed")},
			[]string{working, working + child + working, working + child + working + child + working, working + child + working + child + "exited turn 1"},
		},
		"a subagent in the foreground, cut short": {
			[]string{qwenPrompt, strings.Replace(qwenAgent, `"prompt":"Look"`, `"run_in_background":false`, 1), qwenSubStart, qwenRests},
			[]string{working, working + child + working, idle + child + "exited turn 1"},
		},
		"a session that is cleared": {
			[]string{qwenPrompt, qwenEnd, strings.Replace(qwenStart, `"s1"`, `"s2"`, 1), strings.Replace(qwenPrompt, `"s1"`, `"s2"`, 1)},
			[]string{working, idle, "working turn 2"},
		},
	} {
		t.Run(name, func(t *testing.T) { wantFollows(t, qwen, c.hooks, c.want...) })
	}
}

func TestQwenSaysNoMoreThanIsSo(t *testing.T) {
	t.Parallel()
	saysNothing(t, qwen,
		"{}",
		`{`+qwenBase+`,"hook_event_name":"PermissionRequest","tool_name":"edit","tool_input":{}}`,
		strings.Replace(qwenAsks, "permission_prompt", "auth_success", 1),
		strings.Replace(qwenStop, `"session_id"`, `"agent_id":"k","session_id"`, 1),
	)
}

// In automatic mode a call can be refused for the user, after PreToolUse and with
// no PostToolUse. It must not stay open: floe answers a dialog only if it can tell
// which open call it is for.
func TestACallThatQwenRefusesItselfIsOver(t *testing.T) {
	t.Parallel()
	// Both IDs are the model's here, as packages/core/src/core/coreToolScheduler.ts
	// of 0.32.0 has it.
	const denied = `{` + qwenBase + `,"hook_event_name":"PermissionDenied","tool_name":"run_shell_command","tool_input":{"command":"make"},"tool_use_id":"call_1","tool_call_id":"call_1","reason":"classifier_blocked"}`
	began, err := readQwen([]byte(qwenPre))
	if err != nil {
		t.Fatal(err)
	}
	r, err := readQwen([]byte(denied))
	if err != nil || len(r.Observations) != 1 || r.Call != nil {
		t.Fatalf("%+v, %v", r, err)
	}
	var call agent.ToolCallID
	for _, o := range began.Observations {
		if b, ok := o.What.(observed.ToolBegan); ok {
			call = b.Call
		}
	}
	if got := r.Observations[0].What; call == "" || got != (observed.ToolEnded{Call: call}) {
		t.Errorf("%+v ends another call than %q", got, call)
	}
	if !slices.Contains(qwenHooks.events, "PermissionDenied") {
		t.Error("no hook is installed for it")
	}
}

func TestQwenServingOthersIsNoWindowsOwn(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"node", "/lib/qwen-code/cli-entry.js"}, false},
		{[]string{"node", "/lib/qwen-code/cli-entry.js", "-p", "what is --acp"}, false},
		// As qwen serve, a channel and an editor start it, in 0.32.0.
		{[]string{"node", "--max-old-space-size=8192", "/lib/qwen-code/cli-entry.js", "--acp"}, true},
		{[]string{"qwen", "--acp", "--model", "qwen3"}, true},
		{[]string{"qwen", "--experimental-acp"}, true},
	} {
		if got := qwen.Shared(tc.args); got != tc.want {
			t.Errorf("%q: %v", tc.args, got)
		}
	}
}

func TestQwensHooksComeAndGo(t *testing.T) {
	t.Parallel()
	path, err := qwen.SettingsPath(func(name string) string { return map[string]string{"QWEN_HOME": "/q"}[name] })
	if err != nil || path != filepath.Join("/q", "settings.json") {
		t.Fatalf("they go in %q, %v", path, err)
	}
	checkHookFile(t, qwen, qwenHooks, settingsTexts["comments"], "Stop")
	checkQuiet(t, qwenHooks.command, "agent report --hook --kind qwen")
}
