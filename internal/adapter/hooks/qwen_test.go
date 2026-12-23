package hooks

import (
	"path/filepath"
	"strings"
	"testing"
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
	const idle, working, child = "idle turn 1", "working turn 1", ", Survey the tests "
	busy := strings.Replace(qwenStop, `"background_tasks":[]`, `"background_tasks":[{"id":"Explore-call_2","status":"running","agent_type":"Explore","started_at":"x"}]`, 1)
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
	saysNothing(t, qwen,
		"{}",
		`{`+qwenBase+`,"hook_event_name":"PermissionRequest","tool_name":"edit","tool_input":{}}`,
		strings.Replace(qwenAsks, "permission_prompt", "auth_success", 1),
		strings.Replace(qwenStop, `"session_id"`, `"agent_id":"k","session_id"`, 1),
	)
}

func TestQwensHooksComeAndGo(t *testing.T) {
	path, err := qwen.SettingsPath(func(name string) string { return map[string]string{"QWEN_HOME": "/q"}[name] })
	if err != nil || path != filepath.Join("/q", "settings.json") {
		t.Fatalf("they go in %q, %v", path, err)
	}
	checkHookFile(t, qwen, qwenHooks, settingsTexts["comments"], "Stop")
	checkQuiet(t, qwenHooks.command, "agent report --hook --kind qwen")
}
