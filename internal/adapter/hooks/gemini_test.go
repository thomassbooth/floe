package hooks

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// Inputs that Gemini CLI 0.74.1 gave a hook, with other paths and trimmed of what
// floe does not read.
const (
	geminiBase    = `"session_id":"s1","cwd":"/src"`
	geminiStart   = `{` + geminiBase + `,"hook_event_name":"SessionStart","source":"startup"}`
	geminiPrompt  = `{` + geminiBase + `,"hook_event_name":"BeforeAgent","prompt":"Go"}`
	geminiRuns    = `{` + geminiBase + `,"hook_event_name":"BeforeTool","tool_name":"run_shell_command","tool_input":{"command":"touch a","description":"Make a file"}}`
	geminiRan     = `{` + geminiBase + `,"hook_event_name":"AfterTool","tool_name":"run_shell_command","tool_input":{"command":"touch a","description":"Make a file"},"tool_response":{"llmContent":"Output: (empty)"}}`
	geminiAsks    = `{` + geminiBase + `,"hook_event_name":"Notification","notification_type":"ToolPermission","message":"Tool Confirm Shell Command requires execution","details":{"type":"exec","title":"Confirm Shell Command","command":"touch a","rootCommand":"touch"}}`
	geminiWonders = `{` + geminiBase + `,"hook_event_name":"Notification","notification_type":"ToolPermission","message":"Tool requires confirmation","details":{"type":"ask_user","title":"Ask User"}}`
	geminiDone    = `{` + geminiBase + `,"hook_event_name":"AfterAgent","prompt":"Go","prompt_response":"All done.","stop_hook_active":false}`
	geminiEnd     = `{` + geminiBase + `,"hook_event_name":"SessionEnd","reason":"clear"}`
)

// Shaped as packages/core/src/agents/agent-tool.ts of 0.74.1 has the call that
// starts a subagent. None was captured.
const (
	geminiDelegate  = `"tool_name":"invoke_agent","tool_input":{"agent_name":"codebase_investigator","prompt":"Survey the tests\nAll of them, and say which are slow."}`
	geminiDelegates = `{` + geminiBase + `,"hook_event_name":"BeforeTool",` + geminiDelegate + `}`
	geminiDelegated = `{` + geminiBase + `,"hook_event_name":"AfterTool",` + geminiDelegate + `,"tool_response":{"llmContent":"Two are slow."}}`
)

func TestWhatGeminiSaysShowsWhatItDoes(t *testing.T) {
	t.Parallel()
	const idle, working, asks = "idle turn 1", "working turn 1", "permission turn 1"
	const child = ", Survey the tests "
	for name, c := range map[string]struct{ hooks, want []string }{
		"a command that needs permission": {
			[]string{geminiStart, geminiPrompt, geminiRuns, geminiAsks, geminiRan, geminiDone},
			[]string{"idle turn 0", working, asks, working, idle},
		},
		"a question": {
			[]string{geminiPrompt, geminiWonders},
			[]string{working, "input turn 1"},
		},
		"a call refused, which nothing tells, and the next prompt": {
			[]string{geminiPrompt, geminiRuns, geminiAsks, geminiPrompt},
			[]string{working, asks, "working turn 2"},
		},
		"a subagent, whose calls are told as its parent's": {
			[]string{geminiPrompt, geminiDelegates, geminiRuns, geminiAsks, geminiRan, geminiDelegated, geminiDone},
			[]string{working, working + child + working, asks + child + working, working + child + working, working + child + "exited turn 1", idle + child + "exited turn 1"},
		},
		"a subagent that is interrupted, which nothing tells": {
			[]string{geminiPrompt, geminiDelegates, geminiPrompt},
			[]string{working, working + child + working, "working turn 2" + child + "exited turn 1"},
		},
		"a session that is cleared": {
			[]string{geminiPrompt, geminiEnd, strings.Replace(geminiPrompt, `"s1"`, `"s2"`, 1)},
			[]string{working, idle, "working turn 2"},
		},
	} {
		t.Run(name, func(t *testing.T) { wantFollows(t, gemini, c.hooks, c.want...) })
	}
	saysNothing(t, gemini, "{}", strings.Replace(geminiAsks, "ToolPermission", "Other", 1))
}

func TestGeminiCallsThatMayAsk(t *testing.T) {
	t.Parallel()
	calls := func(tool, input string) string {
		return `{` + geminiBase + `,"hook_event_name":"BeforeTool","tool_name":"` + tool + `","tool_input":` + input + `}`
	}
	for _, tc := range []struct {
		name, in string
		want     *domain.ToolCall
	}{
		{"command", geminiRuns, &domain.ToolCall{Action: domain.CallRun, Dir: "/src", New: "touch a"}},
		{"command elsewhere", calls("run_shell_command", `{"command":"touch a","dir_path":"sub","is_background":false}`),
			&domain.ToolCall{Action: domain.CallRun, Dir: "/src/sub", New: "touch a"}},
		// None may be left out, as it could pass for another with the same command.
		{"command with more to it", calls("run_shell_command", `{"command":"touch a","is_background":true,"as":{"user": "root"}}`),
			&domain.ToolCall{Action: domain.CallRun, Dir: "/src", New: "touch a", Note: `as: {"user":"root"}, is_background: true`}},
		{"file", calls("write_file", `{"file_path":"/src/a","content":"b\n"}`), &domain.ToolCall{Action: domain.CallCreate, Dir: "/src", Path: "/src/a", New: "b\n"}},
		{"edit", calls("replace", `{"file_path":"/src/a","old_string":"b","new_string":"c","instruction":"x","allow_multiple":true}`),
			&domain.ToolCall{Action: domain.CallEdit, Dir: "/src", Path: "/src/a", Old: "b", New: "c", Note: "allow_multiple: true"}},
		{"other tool", calls("web_fetch", `{"prompt":"x"}`), nil},
		{"over", geminiRan, nil},
		{"no directory", strings.Replace(geminiRuns, "/src", "", 1), nil},
	} {
		r, err := readGemini([]byte(tc.in))
		if err != nil {
			t.Fatal(err)
		}
		if r.Call != nil {
			if r.Call.ID == "" {
				t.Errorf("%s has no ID", tc.name)
			}
			r.Call.ID = ""
		}
		if !reflect.DeepEqual(r.Call, tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.name, r.Call, tc.want)
		}
	}
}

func TestGeminiCallsThatDifferHaveTheirOwnID(t *testing.T) {
	t.Parallel()
	id := func(in string) string {
		r, err := readGemini([]byte(in))
		if err != nil || r.Call == nil {
			t.Fatalf("%s: %+v, %v", in, r, err)
		}
		return r.Call.ID
	}
	elsewhere := strings.Replace(geminiRuns, `"command"`, `"dir_path":"/tmp","command"`, 1)
	if id(geminiRuns) == id(elsewhere) || id(geminiRuns) != id(geminiRuns) {
		t.Errorf("%s and %s", id(geminiRuns), id(elsewhere))
	}
}

func TestGeminisHooksComeAndGo(t *testing.T) {
	t.Parallel()
	path, err := gemini.SettingsPath(func(name string) string { return map[string]string{"GEMINI_CLI_HOME": "/g"}[name] })
	if err != nil || path != filepath.Join("/g", ".gemini", "settings.json") {
		t.Fatalf("they go in %q, %v", path, err)
	}
	checkHookFile(t, gemini, geminiHooks, settingsTexts["comments"], "AfterTool")
	checkQuiet(t, geminiHooks.command, "agent report --hook --kind gemini")
	// Gemini CLI counts in milliseconds, and shows the name.
	handler := string(geminiHooks.entry("BeforeTool").encode())
	for _, want := range []string{`"timeout": 5000`, `"name": "floe"`} {
		if !strings.Contains(handler, want) {
			t.Errorf("no %s in %s", want, handler)
		}
	}
}
