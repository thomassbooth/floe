package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The shapes are those of HookPayload in xai-org/grok-build 1.0.45
// (crates/codegen/xai-grok-hooks/src/event.rs).
func grokHook(event, session, rest string) string {
	if rest != "" {
		rest = "," + rest
	}
	return `{"hook_event_name":"` + event + `","sessionId":"` + session + `","cwd":"/src"` + rest + `}`
}

func grokTool(event, session, id, name, input, rest string) string {
	return grokHook(event, session, `"toolName":"`+name+`","toolUseId":"`+id+`","toolInput":`+input+rest)
}

func TestGrokIsFollowedThroughItsTurns(t *testing.T) {
	const make = `{"command":"make"}`
	const permission = `"notificationType":"permission_prompt","message":"Tool permission requested"`
	const inChild = `,"subagentType":"explore"`
	const spawn = `{"prompt":"Look","description":"Survey the tests","subagent_type":"explore","run_in_background":true}`
	const asks = `{"questions":[{"question":"Which one?"}]}`
	follow(t, readGrok, []happened{
		{grokHook("UserPromptSubmit", "s1", `"promptId":"p1"`), "working turn 1"},
		{grokTool("PreToolUse", "s1", "c1", "run_terminal_cmd", make, ""), ""},
		{grokHook("Notification", "s1", permission), "permission turn 1"},
		// Allowed, but only the next call shows it.
		{grokTool("PreToolUse", "s1", "c2", "read_file", `{}`, ""), "working turn 1"},
		{grokTool("PostToolUse", "s1", "c1", "run_terminal_cmd", make, `,"toolResult":{}`), ""},
		{grokTool("PostToolUse", "s1", "c2", "read_file", `{}`, `,"toolResult":{}`), ""},
		{grokTool("PreToolUse", "s1", "c3", "ask_user_question", asks, ""), "input turn 1"},
		{grokHook("Notification", "s1", `"notificationType":"elicitation_dialog","message":"A question"`), ""},
		{grokTool("PostToolUse", "s1", "c3", "ask_user_question", asks, `,"toolResult":{}`), "working turn 1"},
		{grokHook("Stop", "s1", `"promptId":"p1","reason":"end_turn","backgroundTasks":[]`), "idle turn 1"},

		// Refusing a call ends the turn.
		{grokHook("UserPromptSubmit", "s1", `"promptId":"p2"`), "working turn 2"},
		{grokTool("PreToolUse", "s1", "c4", "run_terminal_cmd", make, ""), ""},
		{grokHook("Notification", "s1", permission), "permission turn 2"},
		{grokTool("PermissionDenied", "s1", "c4", "run_terminal_cmd", make, ""), "working turn 2"},
		{grokHook("StopCancelled", "s1", `"promptId":"p2","reason":"permission_rejected","cancelledBy":"user"`), "idle turn 2"},

		{grokHook("UserPromptSubmit", "s1", `"promptId":"p3"`), "working turn 3"},
		{grokHook("StopFailure", "s1", `"promptId":"p3","error":"rate_limit","lastAssistantMessage":"Too many requests\nTry later"`), "failed turn 3"},
		{grokHook("Notification", "s1", `"notificationType":"idle_prompt"`), ""},

		// The end of an interrupted turn can come after the next prompt.
		{grokHook("UserPromptSubmit", "s1", `"promptId":"p4"`), "working turn 4"},
		{grokHook("UserPromptSubmit", "s1", `"promptId":"p5"`), "working turn 5"},
		{grokHook("StopCancelled", "s1", `"promptId":"p4","reason":"user_interrupt"`), ""},
		// One that was rewound has none.
		{grokHook("Notification", "s1", `"notificationType":"idle_prompt"`), "idle turn 5"},

		// A subagent in the background, and one that is killed unheard.
		{grokHook("UserPromptSubmit", "s1", `"promptId":"p6"`), "working turn 6"},
		{grokTool("PreToolUse", "s1", "c6", "spawn_subagent", spawn, ""), ""},
		{grokHook("SubagentStart", "s1", `"subagentId":"k1","subagentType":"explore","description":"Survey the tests"`), "working turn 6, Survey the tests working turn 1"},
		{grokHook("UserPromptSubmit", "k1", `"promptId":"q1"`+inChild), ""},
		{grokTool("PostToolUse", "s1", "c6", "spawn_subagent", spawn, `,"toolResult":{"type":"Text"}`), ""},
		{grokHook("Stop", "s1", `"promptId":"p6","reason":"end_turn","backgroundTasks":[{"id":"k1","type":"subagent","status":"running"}]`), "idle turn 6, Survey the tests working turn 1"},
		{grokTool("PreToolUse", "k1", "d1", "read_file", `{}`, inChild), ""},
		{grokTool("PostToolUse", "k1", "d1", "read_file", `{}`, inChild), ""},
		{grokHook("SubagentStop", "k1", `"promptId":"q1","phase":"gate","subagentId":"k1","subagentType":"explore"`), "idle turn 6, Survey the tests exited turn 1"},
		{grokHook("UserPromptSubmit", "s1", `"promptId":"p7"`), "working turn 7, Survey the tests exited turn 1"},
		{grokHook("SubagentStart", "s1", `"subagentId":"k2","subagentType":"plan"`), "working turn 7, Survey the tests exited turn 1, working turn 1"},
		{grokHook("Stop", "s1", `"promptId":"p7","reason":"end_turn","backgroundTasks":[]`), "idle turn 7, Survey the tests exited turn 1, exited turn 1"},
		{grokHook("Stop", "s1", `"reason":"shutdown"`), ""},
	})
}

// A loop starts its subagents by no call, so only they say what they are for.
func TestAGrokSubagentThatNoCallStartsSaysWhatItIsFor(t *testing.T) {
	follow(t, readGrok, []happened{
		{grokHook("UserPromptSubmit", "s1", `"promptId":"p1"`), "working turn 1"},
		{grokHook("Stop", "s1", `"promptId":"p1","reason":"end_turn","backgroundTasks":[]`), "idle turn 1"},
		{grokHook("SubagentStart", "s1", `"subagentId":"k1","subagentType":"general-purpose","description":"Check the build"`), "idle turn 1, Check the build working turn 1"},
		// It goes on over the turns of the agent that it runs beside.
		{grokHook("UserPromptSubmit", "s1", `"promptId":"p2"`), "working turn 2, Check the build working turn 1"},
		{grokHook("StopCancelled", "s1", `"promptId":"p2","reason":"user_interrupt"`), "idle turn 2, Check the build working turn 1"},
		{grokHook("SubagentStop", "k1", `"promptId":"q1","phase":"gate","subagentId":"k1","subagentType":"general-purpose"`), "idle turn 2, Check the build exited turn 1"},
	})
}

func TestGrokHooksComeAndGo(t *testing.T) {
	dir := t.TempDir()
	mine := filepath.Join(dir, "mine.json")
	if err := os.WriteFile(mine, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if ch, err := grokHarness.Install(dir); err != nil || !ch.Changed {
		t.Fatalf("%+v, %v", ch, err)
	}
	if st, err := grokHarness.Status(dir); err != nil || !st.Current() {
		t.Errorf("%+v, %v", st, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "floe.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Hooks map[string][]struct {
			Hooks []struct{ Type, Command string }
		}
	}
	if err := json.Unmarshal(data, &file); err != nil || len(file.Hooks) != len(grokEvents) {
		t.Fatalf("%v in\n%s", err, data)
	}
	// Grok runs no hook that names a variable without a default if it is not set.
	if c := file.Hooks["Stop"][0].Hooks[0].Command; strings.Contains(c, `$FLOE`) || !strings.Contains(c, "--kind grok") {
		t.Errorf("the command is %q", c)
	}
	if ch, err := grokHarness.Uninstall(dir); err != nil || ch.Removed != 1 {
		t.Errorf("%+v, %v", ch, err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 1 || left[0].Name() != "mine.json" {
		t.Errorf("left %v", left)
	}
}

func TestGrokHooksDirCanMove(t *testing.T) {
	if dir, err := GrokHooksDir(func(string) string { return "/elsewhere" }); err != nil || dir != "/elsewhere/hooks" {
		t.Errorf("%q, %v", dir, err)
	}
	if !grokShared([]string{"grok", "agent", "leader"}) || grokShared([]string{"grok", "-p", "leader"}) {
		t.Error("the leader is not told from a window's own")
	}
}
