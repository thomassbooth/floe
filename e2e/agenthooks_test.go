package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// hooked is an agent whose hooks floe installed, as it would run them.
type hooked struct {
	*term
	commands map[string]string
}

// startHooked has floe install an agent's hooks in a home of its own, checks that
// it can take them out again, and starts the agent in window 1.
func startHooked(t *testing.T, kind, program, file string, settings ...string) hooked {
	t.Helper()
	tm := startPlayer(t, program, "HOOKING "+plainPlayer, "ready")
	home := t.TempDir()
	tm.env = append(tm.env, "HOME="+home)
	for _, name := range settings {
		tm.env = append(tm.env, name+"=")
	}
	file = filepath.Join(home, file)
	says := func(want string, args ...string) {
		t.Helper()
		if out := tm.mustFloe(args...); !strings.Contains(out, want) {
			t.Fatalf("%q does not say %q:\n%s", args, want, out)
		}
	}
	says("floe goes by the screen of these", "agent", "status")
	for range 2 {
		says(filepath.Dir(file), "agent", "install", kind)
		says("already in", "agent", "install", kind)
		says("installed in "+filepath.Dir(file), "agent", "status")
		if _, err := os.Stat(file); err != nil {
			t.Fatal(err)
		}
		says("Removed", "agent", "uninstall", kind)
	}
	tm.mustFloe("agent", "install", kind)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	h := hooked{term: tm, commands: hookCommands(t, data)}
	h.leaveWindow()
	h.does(1, "draw rest")
	return h
}

// hookCommands finds the command of each event, however deep the agent has it.
func hookCommands(t *testing.T, data []byte) map[string]string {
	t.Helper()
	var file struct{ Hooks map[string]any }
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	var find func(v any) string
	find = func(v any) string {
		switch v := v.(type) {
		case []any:
			for _, item := range v {
				if s := find(item); s != "" {
					return s
				}
			}
		case map[string]any:
			for _, key := range []string{"command", "bash"} {
				if s, ok := v[key].(string); ok {
					return s
				}
			}
			return find(v["hooks"])
		}
		return ""
	}
	out := map[string]string{}
	for event, v := range file.Hooks {
		out[event] = find(v)
	}
	return out
}

func (h hooked) runs(event, input string) {
	h.t.Helper()
	command := h.commands[event]
	if command == "" {
		h.t.Fatalf("there is no hook for %s", event)
	}
	// Only the window's agent is told of floe, and only as its session starts.
	starts := strings.EqualFold(event, "SessionStart") && !strings.Contains(input, "calling_session_id") && !strings.Contains(input, `"source":"resume"`)
	out := h.play("1", playerRequest{Hook: command, Input: input})
	if told := strings.Contains(out, "You are in a window of floe"); told != starts || !told && out != "" {
		h.t.Errorf("the hook for %s with %s printed %q", event, input, out)
	}
}

func TestCopilotsHooksSayWhatItDoes(t *testing.T) {
	t.Parallel()
	h := startHooked(t, "copilot", "copilot", ".copilot/hooks/floe.json", "COPILOT_HOME")
	prompt := func() {
		h.runs("UserPromptSubmit", `{"hook_event_name":"UserPromptSubmit","session_id":"s1","prompt":"Survey"}`)
		h.does(1, "draw work")
		h.waitStatusOf("1:1", "copilot  working")
	}
	h.runs("SessionStart", `{"hook_event_name":"SessionStart","session_id":"s1","source":"new"}`)
	prompt()
	h.runs("PreToolUse", `{"hook_event_name":"PreToolUse","session_id":"s1","tool_name":"Agent","tool_input":{"agent_type":"explore","description":"Survey the tests"}}`)
	h.runs("subagentStart", `{"sessionId":"s1","agentId":"k1","agentName":"explore"}`)
	h.waitSidebar("      Survey the tests")
	h.runs("SubagentStop", `{"hook_event_name":"SubagentStop","session_id":"s1","agent_id":"k1","agent_name":"explore"}`)
	h.does(1, "draw ask")
	h.runs("Notification", `{"hook_event_name":"Notification","sessionId":"s1","notification_type":"permission_prompt","message":"May it run make?"}`)
	h.waitStatusOf("1:1", "blocked")
	time.Sleep(time.Second) // for floe to have seen it ask
	h.does(1, "draw work")
	h.waitStatusOf("1:1", "working")
	h.runs("Stop", `{"hook_event_name":"Stop","session_id":"s1"}`)
	h.does(1, "draw rest")
	h.waitStatusOf("1:1", "done")

	// Nothing tells of an interrupt, so the screen has to.
	prompt()
	h.does(1, "draw rest")
	h.waitStatusOf("1:1", "done")

	prompt()
	h.runs("ErrorOccurred", `{"hook_event_name":"ErrorOccurred","session_id":"s1","error":{"message":"Overloaded"},"error_context":"model_call","recoverable":false}`)
	h.does(1, "draw rest")
	h.waitStatusOf("1:1", "failed")
}

// No rule reads the screen here, so only the hooks tell that permission was given.
func TestPermissionThatWasGivenShowsByTheNextHook(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ kind, program, file, permission string }{
		{"copilot", "copilot", ".copilot/hooks/floe.json", `"sessionId":"s1"`},
		{"droid", "droid", ".factory/settings.local.json", `"session_id":"s1"`},
	} {
		t.Run(c.kind, func(t *testing.T) {
			tm := startPlayer(t, c.program, "HOOKING "+plainPlayer, "ready")
			tm.leaveWindow()
			home := t.TempDir()
			tm.env = append(tm.env, "HOME="+home, "COPILOT_HOME=")
			tm.mustFloe("agent", "install", c.kind)
			data, err := os.ReadFile(filepath.Join(home, c.file))
			if err != nil {
				t.Fatal(err)
			}
			h := hooked{term: tm, commands: hookCommands(t, data)}
			runs := func(event, more string) {
				t.Helper()
				h.runs(event, `{"hook_event_name":"`+event+`",`+more+`}`)
			}
			const call = `"session_id":"s1","tool_name":"Bash","tool_input":{"command":"make"}`
			asks := func() {
				t.Helper()
				runs("PreToolUse", call)
				runs("Notification", c.permission+`,"notification_type":"permission_prompt","message":"May it run make?"`)
				h.waitStatusOf("1:1", "blocked")
			}
			runs("UserPromptSubmit", `"session_id":"s1","prompt":"Build it"`)
			h.waitStatusOf("1:1", "working")
			asks()
			runs("PostToolUse", call)
			h.waitStatusOf("1:1", "working")
			// Refused, which only shows once it goes on with another call.
			asks()
			runs("PreToolUse", `"session_id":"s1","tool_name":"Read","tool_input":{"path":"Makefile"}`)
			h.waitStatusOf("1:1", "working")
		})
	}
}

func TestCursorsHooksSayWhatItDoes(t *testing.T) {
	t.Parallel()
	h := startHooked(t, "cursor", "cursor-agent", ".cursor/hooks.json")
	runs := func(event, more string) {
		t.Helper()
		h.runs(event, `{"hook_event_name":"`+event+`","conversation_id":"c1","cursor_version":"2026.12.15-99da7c2"`+more+`}`)
	}
	runs("sessionStart", "")
	runs("beforeSubmitPrompt", `,"prompt":"Survey"`)
	h.waitStatusOf("1:1", "cursor  working")
	runs("subagentStart", `,"subagent_id":"k1","subagent_type":"explore","task":"Survey the tests"`)
	h.waitSidebar("      Survey the tests")
	runs("subagentStop", `,"subagent_id":"k1","status":"completed"`)
	runs("stop", `,"status":"completed"`)
	h.waitStatusOf("1:1", "done")
	runs("beforeSubmitPrompt", `,"prompt":"Survey"`)
	h.waitStatusOf("1:1", "working")
	runs("stop", `,"status":"error"`)
	h.waitStatusOf("1:1", "failed")
}

func TestDroidsHooksSayWhatItDoes(t *testing.T) {
	t.Parallel()
	h := startHooked(t, "droid", "droid", ".factory/settings.local.json")
	runs := func(event, session, more string) {
		t.Helper()
		h.runs(event, `{"hook_event_name":"`+event+`","session_id":"`+session+`"`+more+`}`)
	}
	prompt := func() {
		t.Helper()
		runs("UserPromptSubmit", "s1", `,"prompt":"Survey"`)
		h.does(1, "draw work")
		h.waitStatusOf("1:1", "droid  working")
	}
	runs("SessionStart", "s1", `,"source":"startup"`)
	prompt()
	runs("PreToolUse", "s1", `,"tool_name":"Task","tool_input":{"subagent_type":"explorer","description":"Survey the tests","prompt":"List them."}`)
	runs("SessionStart", "k1", `,"source":"startup","calling_session_id":"s1"`)
	h.waitSidebar("      Survey the tests")
	h.does(1, "draw ask")
	runs("Notification", "s1", `,"notification_type":"permission_prompt","message":"May it run make?"`)
	h.waitStatusOf("1:1", "blocked")
	// What the subagent does meanwhile is no answer.
	runs("PreToolUse", "k1", `,"tool_name":"Read","tool_input":{"file_path":"a_test.go"}`)
	runs("PostToolUse", "k1", `,"tool_name":"Read","tool_input":{"file_path":"a_test.go"}`)
	runs("PreToolUse", "s1", `,"tool_name":"Task","tool_input":{"subagent_type":"worker","description":"Fix the parser","prompt":"Fix it."}`)
	runs("SessionStart", "k2", `,"source":"startup","calling_session_id":"s1"`)
	h.waitSidebar("      Fix the parser")
	h.waitStatusOf("1:1", "blocked")
	time.Sleep(time.Second) // for floe to have seen it ask
	h.does(1, "draw work")
	h.waitStatusOf("1:1", "working")
	// A task goes on when the turn that started it is over.
	runs("Stop", "s1", "")
	h.does(1, "draw rest")
	runs("SubagentStop", "k1", `,"calling_session_id":"s1"`)
	h.waitSidebar("    ✓ Survey the tests")
	h.waitSidebar("      Fix the parser")
	runs("SubagentStop", "k2", `,"calling_session_id":"s1"`)
	h.waitSidebar("    ✓ Fix the parser")
	h.waitStatusOf("1:1", "done")

	prompt()
	h.does(1, "draw rest")
	h.waitStatusOf("1:1", "done")
}

func TestGeminisHooksSayWhatItDoes(t *testing.T) {
	t.Parallel()
	h := startHooked(t, "gemini", "gemini", ".gemini/settings.json", "GEMINI_CLI_HOME")
	runs := func(event, more string) {
		t.Helper()
		h.runs(event, `{"hook_event_name":"`+event+`","session_id":"s1","cwd":"/src"`+more+`}`)
	}
	const delegate = `,"tool_name":"invoke_agent","tool_input":{"agent_name":"codebase_investigator","prompt":"Survey the tests\nAll of them."}`
	runs("SessionStart", `,"source":"startup"`)
	runs("BeforeAgent", `,"prompt":"Survey"`)
	h.waitStatusOf("1:1", "gemini  working")
	runs("BeforeTool", delegate)
	h.waitSidebar("      Survey the tests")
	runs("AfterTool", delegate+`,"tool_response":{"llmContent":"Two are slow."}`)
	h.waitSidebar("    ✓ Survey the tests")
	runs("AfterAgent", `,"prompt":"Survey","prompt_response":"Two are slow."`)
	h.waitStatusOf("1:1", "done")
}

func TestQwensHooksSayWhatItDoes(t *testing.T) {
	t.Parallel()
	h := startHooked(t, "qwen", "qwen", ".qwen/settings.json", "QWEN_HOME")
	runs := func(event, more string) {
		t.Helper()
		h.runs(event, `{"hook_event_name":"`+event+`","session_id":"s1"`+more+`}`)
	}
	prompt := func() {
		t.Helper()
		runs("UserPromptSubmit", `,"prompt":"Survey"`)
		h.waitStatusOf("1:1", "qwen  working")
	}
	runs("SessionStart", `,"source":"startup"`)

	// One that qwen serve runs in the window holds the sessions of its clients.
	own := h.commands["UserPromptSubmit"]
	h.commands["UserPromptSubmit"] = `exec sh -c 'sh -c "$1"; :' --acp '` + own + `'`
	h.runs("UserPromptSubmit", `{"hook_event_name":"UserPromptSubmit","session_id":"s9","prompt":"Another's"}`)
	if status := h.agentStatus("1:1"); strings.Contains(status, "working") {
		t.Errorf("the window shows a session that is not its own: %s", status)
	}
	h.commands["UserPromptSubmit"] = own

	prompt()
	runs("PreToolUse", `,"tool_name":"agent","tool_input":{"description":"Survey the tests","subagent_type":"Explore"},"tool_use_id":"toolu_1","tool_call_id":"call_1"`)
	runs("SubagentStart", `,"agent_id":"Explore-call_1","agent_type":"Explore"`)
	h.waitSidebar("      Survey the tests")
	runs("PreToolUse", `,"tool_name":"agent","tool_input":{"description":"Read the docs","subagent_type":"Explore"},"tool_use_id":"toolu_0","tool_call_id":"call_0"`)
	runs("SubagentStart", `,"agent_id":"Explore-call_0","agent_type":"Explore"`)
	h.waitSidebar("      Read the docs")
	// The user stopped the other, which only the list tells.
	runs("SubagentStop", `,"agent_id":"Explore-call_1","agent_type":"Explore","background_tasks":[{"id":"Explore-call_0","status":"cancelled","agent_type":"Explore"},{"id":"Explore-call_1","status":"running","agent_type":"Explore"}]`)
	h.waitNoSidebar("      Read the docs")
	h.waitNoSidebar("      Survey the tests")
	runs("Notification", `,"notification_type":"permission_prompt","message":"Qwen Code needs your permission to use edit"`)
	h.waitStatusOf("1:1", "blocked")
	runs("PreToolUse", `,"tool_name":"edit","tool_input":{},"tool_use_id":"toolu_2","tool_call_id":"call_2"`)
	h.waitStatusOf("1:1", "working")
	runs("Stop", `,"background_tasks":[]`)
	h.waitStatusOf("1:1", "done")

	prompt()
	runs("Notification", `,"notification_type":"idle_prompt","message":"Qwen Code is waiting for your input"`)
	h.waitStatusOf("1:1", "done")

	// Qwen Code runs this one below a process that sees it to its end.
	prompt()
	h.commands["StopFailure"] = `exec sh -c 'sh -c "$2"; :' --input-type=commonjs --eval '` + h.commands["StopFailure"] + `'`
	runs("StopFailure", `,"error":"server_error","error_details":"Overloaded"`)
	h.waitStatusOf("1:1", "failed")
}

func TestQodersHooksSayWhatItDoes(t *testing.T) {
	t.Parallel()
	h := startHooked(t, "qoder", "qodercli", ".qoder/settings.json", "QODER_CONFIG_DIR")
	runs := func(event, more string) {
		t.Helper()
		h.runs(event, `{"hook_event_name":"`+event+`","session_id":"s1"`+more+`}`)
	}
	prompt := func() {
		t.Helper()
		runs("UserPromptSubmit", `,"prompt":"Survey"`)
		h.waitStatusOf("1:1", "qoder  working")
	}
	runs("SessionStart", `,"source":"startup"`)
	prompt()
	runs("PreToolUse", `,"tool_name":"Agent","tool_input":{"description":"Survey the tests","subagent_type":"Explore"},"tool_use_id":"t1"`)
	runs("SubagentStart", `,"agent_id":"k1","agent_type":"Explore"`)
	h.waitSidebar("      Survey the tests")
	runs("SubagentStop", `,"agent_id":"k1","agent_type":"Explore"`)
	h.waitSidebar("    ✓ Survey the tests")
	runs("PostToolUse", `,"tool_name":"Agent","tool_use_id":"t1"`)
	runs("PreToolUse", `,"tool_name":"Bash","tool_input":{"command":"make"},"tool_use_id":"t2"`)
	runs("Notification", `,"notification_type":"permission_prompt","message":"Tool Bash requires confirmation","details":{"toolName":"Bash","toolUseId":"t2"}`)
	h.waitStatusOf("1:1", "blocked")
	runs("PostToolUse", `,"tool_name":"Bash","tool_use_id":"t2"`)
	h.waitStatusOf("1:1", "working")
	// A form that is filled in in a browser.
	runs("Notification", `,"notification_type":"elicitation_dialog","message":"Sign in to go on","details":{"mcpServerName":"tracker","elicitationId":"e1","mode":"url"}`)
	h.waitStatusOf("1:1", "blocked")
	runs("Notification", `,"notification_type":"elicitation_complete","message":"MCP server \"tracker\" confirmed elicitation e1 complete","details":{"mcpServerName":"tracker","elicitationId":"e1"}`)
	h.waitStatusOf("1:1", "working")
	runs("Stop", "")
	runs("QueryEnd", `,"reason":"end_turn"`)
	h.waitStatusOf("1:1", "done")

	prompt()
	runs("QueryEnd", `,"reason":"abort"`)
	h.waitStatusOf("1:1", "done")

	prompt()
	runs("StopFailure", `,"error":"rate_limit","error_details":"Too many requests"`)
	runs("QueryEnd", `,"reason":"error"`)
	h.waitStatusOf("1:1", "failed")
}
