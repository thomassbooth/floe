package hooks

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/observed"
)

// Shaped as docs.factory.com has them for Droid 1.40.0. None was captured.
const (
	droidStart    = `{"session_id":"s1","transcript_path":"/x","cwd":"/src","permission_mode":"off","hook_event_name":"SessionStart","source":"startup"}`
	droidPrompt   = `{"session_id":"s1","transcript_path":"/x","cwd":"/src","permission_mode":"off","hook_event_name":"UserPromptSubmit","message_id":"m1","prompt":"Run the tests","has_images":false}`
	droidNotify   = `{"session_id":"s1","transcript_path":"/x","cwd":"/src","permission_mode":"off","hook_event_name":"Notification","message_id":"m1","message":"Droid needs your permission","notification_type":"permission_prompt"}`
	droidPre      = `{"session_id":"s1","transcript_path":"/x","cwd":"/src","permission_mode":"off","hook_event_name":"PreToolUse","message_id":"m1","tool_name":"Execute","tool_input":{"command":"make"}}`
	droidPost     = `{"session_id":"s1","transcript_path":"/x","cwd":"/src","permission_mode":"off","hook_event_name":"PostToolUse","message_id":"m1","tool_name":"Execute","tool_input":{"command":"make"},"tool_response":{}}`
	droidStop     = `{"session_id":"s1","transcript_path":"/x","cwd":"/src","permission_mode":"off","hook_event_name":"Stop","message_id":"m1","stop_hook_active":false,"tool_execution_count":1,"elapsed_time":900}`
	droidRests    = `{"session_id":"s1","transcript_path":"/x","cwd":"/src","permission_mode":"off","hook_event_name":"Notification","message":"Factory CLI is waiting for your input","notification_type":"idle_prompt"}`
	droidEnd      = `{"session_id":"s1","transcript_path":"/x","cwd":"/src","permission_mode":"off","hook_event_name":"SessionEnd","reason":"clear","session_duration_ms":9000,"message_count":4}`
	droidSubStart = `{"session_id":"k1","transcript_path":"/x","cwd":"/src","permission_mode":"off","hook_event_name":"SessionStart","source":"startup","calling_session_id":"s1"}`
	droidSubStop  = `{"session_id":"k1","transcript_path":"/x","cwd":"/src","permission_mode":"off","hook_event_name":"SubagentStop","stop_hook_active":false,"calling_session_id":"s1"}`
	droidTask     = `{"session_id":"s1","transcript_path":"/x","cwd":"/src","permission_mode":"off","hook_event_name":"PreToolUse","message_id":"m1","tool_name":"Task","tool_input":{"subagent_type":"explorer","description":"Survey the tests","prompt":"List every test of the parser.\nThen say which are slow."}}`
	droidSubEnd   = `{"session_id":"k1","transcript_path":"/x","cwd":"/src","permission_mode":"off","hook_event_name":"SessionEnd","reason":"other"}`
)

func TestWhatDroidSaysShowsWhatItDoes(t *testing.T) {
	t.Parallel()
	const idle, working = "idle turn 1", "working turn 1"
	for name, c := range map[string]struct{ hooks, want []string }{
		"a turn that needs permission": {
			[]string{droidStart, droidPrompt, droidPre, droidNotify, droidPost, droidStop, droidRests},
			[]string{"idle turn 0", working, "permission turn 1", working, idle},
		},
		"permission that is refused, and the next call": {
			[]string{droidPrompt, droidPre, droidNotify, droidPre, droidNotify, droidStop},
			[]string{working, "permission turn 1", working, "permission turn 1", idle},
		},
		"a tool call after the turn": {
			[]string{droidPrompt, droidStop, droidPre, droidPost},
			[]string{working, idle},
		},
		"an interrupt": {
			[]string{droidPrompt, droidRests, droidPrompt},
			[]string{working, idle, "working turn 2"},
		},
		"a subagent": {
			[]string{droidPrompt, droidSubStart, strings.Replace(droidNotify, `"s1"`, `"k1"`, 1), strings.Replace(droidPost, `"s1"`, `"k1"`, 1), droidSubStop, droidSubEnd, droidStop},
			[]string{working, working + ", " + working, "permission turn 1, " + working, working + ", " + working, working + ", exited turn 1", idle + ", exited turn 1"},
		},
		"a task, which goes on in the background when the turn is over": {
			[]string{droidPrompt, droidTask, droidSubStart, droidStop, droidSubStop},
			[]string{working, working + ", Survey the tests " + working, idle + ", Survey the tests " + working, idle + ", Survey the tests exited turn 1"},
		},
		"a task that is stopped": {
			[]string{droidPrompt, droidTask, droidSubStart, droidStop, droidSubEnd},
			[]string{working, working + ", Survey the tests " + working, idle + ", Survey the tests " + working, idle + ", Survey the tests exited turn 1"},
		},
		"a task that calls tools while permission is asked for": {
			[]string{droidPrompt, droidTask, droidSubStart, droidPre, droidNotify, strings.Replace(droidPre, `"s1"`, `"k1"`, 1), strings.Replace(droidPost, `"s1"`, `"k1"`, 1)},
			[]string{working, working + ", Survey the tests " + working, "permission turn 1, Survey the tests " + working},
		},
		"its own session that ends says nothing of it or of a task": {
			[]string{droidPrompt, droidTask, droidSubStart, strings.Replace(droidSubEnd, `"k1"`, `"s1"`, 1)},
			[]string{working, working + ", Survey the tests " + working},
		},
		"a session that is cleared, and the next": {
			[]string{droidPrompt, droidEnd, strings.Replace(droidStart, `"s1"`, `"s2"`, 1), strings.Replace(droidPrompt, `"s1"`, `"s2"`, 1)},
			[]string{working, idle, "working turn 2"},
		},
	} {
		t.Run(name, func(t *testing.T) { wantFollows(t, droid, c.hooks, c.want...) })
	}
}

func TestDroidSaysNoMoreThanIsSo(t *testing.T) {
	t.Parallel()
	saysNothing(t, droid,
		"{}",
		strings.Replace(droidSubStart, "startup", "resume", 1),
		strings.Replace(droidSubStop, `,"calling_session_id":"s1"`, `,"task_name":"survey"`, 1),
		strings.Replace(droidNotify, "permission_prompt", "other", 1),
	)
}

func TestDroidsHooksComeAndGo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	path, err := droid.SettingsPath(nil)
	if err != nil || path != filepath.Join(home, ".factory", "settings.local.json") {
		t.Fatalf("they go in %q, %v", path, err)
	}
	checkHookFile(t, droid, droidHooks, `{"model": "x", "hooks": {"hooksDisabled": false, "Stop": [{"hooks": [{"type": "command", "command": "mine"}]}], "PreToolUse": [{"matcher": "Execute", "hooks": []}]}}`, "Stop")
	checkQuiet(t, droidHooks.command, "agent report --hook --kind droid")
}

func TestDroidNamesATaskAfterWhatItIsFor(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		droidTask: "Survey the tests",
		strings.Replace(droidTask, `"description":"Survey the tests",`, "", 1):                                                                                    "List every test of the parser.",
		strings.Replace(droidTask, `"description":"Survey the tests","prompt":"List every test of the parser.\nThen say which are slow."`, `"description":""`, 1): "explorer",
	} {
		r, err := droid.Read([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		var got []observed.Details
		for _, o := range r.Observations {
			if said, ok := o.What.(observed.ChildAnnounced); ok {
				got = append(got, said.Details)
			}
		}
		if len(got) != 1 || got[0].About != want || got[0].Kind != "" || !got[0].Background || got[0].Call == "" {
			t.Errorf("%s announces %+v, want one about %q in the background", in, got, want)
		}
	}
	// One that takes up a session from before starts none that floe is told of.
	r, _ := droid.Read([]byte(strings.Replace(droidTask, `"tool_input":{`, `"tool_input":{"resume":"k0",`, 1)))
	for _, o := range r.Observations {
		if _, ok := o.What.(observed.ChildAnnounced); ok {
			t.Errorf("a task that resumes a session announces %+v", o.What)
		}
	}
}
