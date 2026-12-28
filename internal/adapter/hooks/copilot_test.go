package hooks

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/observed"
)

// Shaped as docs.github.com/copilot/reference/hooks-reference and the types of
// github/copilot-sdk have them, for Copilot CLI 1.0.129. None was captured.
const (
	copilotStart    = `{"hook_event_name":"SessionStart","session_id":"s1","timestamp":"2026-12-23T10:00:00.000Z","cwd":"/src","source":"new"}`
	copilotPrompt   = `{"hook_event_name":"UserPromptSubmit","session_id":"s1","timestamp":"2026-12-23T10:00:00.000Z","cwd":"/src","prompt":"Run the tests"}`
	copilotPre      = `{"hook_event_name":"PreToolUse","session_id":"s1","cwd":"/src","tool_name":"Bash","tool_input":{"command":"make test"}}`
	copilotPost     = `{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"/src","tool_name":"Bash","tool_input":{"command":"make test"},"tool_result":{"result_type":"success","text_result_for_llm":"ok"}}`
	copilotNotify   = `{"sessionId":"s1","timestamp":1796265742900,"cwd":"/src","hook_event_name":"Notification","message":"Copilot needs permission to run make test","title":"Permission needed","notification_type":"permission_prompt"}`
	copilotAsk      = `{"hook_event_name":"PreToolUse","session_id":"s1","cwd":"/src","tool_name":"AskUserQuestion","tool_input":{"question":"Which tests?","choices":["all","some"]}}`
	copilotAnswered = `{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"/src","tool_name":"AskUserQuestion","tool_input":{"question":"Which tests?","choices":["all","some"]},"tool_result":{"result_type":"success","text_result_for_llm":"all"}}`
	copilotTask     = `{"hook_event_name":"PreToolUse","session_id":"s1","cwd":"/src","tool_name":"Agent","tool_input":{"agent_type":"explore","name":"survey","description":"Survey the tests","prompt":"Look","mode":"sync"}}`
	copilotSubStart = `{"sessionId":"s1","timestamp":1796265742900,"cwd":"/src","transcriptPath":"/x","agentId":"k1","agentName":"explore","agentDisplayName":"Explore"}`
	copilotSubTool  = `{"hook_event_name":"PreToolUse","session_id":"k1","agent_id":"k1","agent_type":"explore","cwd":"/src","tool_name":"Grep","tool_input":{"pattern":"x"}}`
	copilotSubStop  = `{"hook_event_name":"SubagentStop","session_id":"s1","cwd":"/src","transcript_path":"/x","agent_id":"k1","agent_type":"explore","agent_name":"explore","last_assistant_message":"Done","stop_reason":"end_turn"}`
	copilotError    = `{"hook_event_name":"ErrorOccurred","session_id":"s1","cwd":"/src","error":{"message":"Overloaded","name":"APIError"},"error_context":"model_call","recoverable":false}`
	copilotStop     = `{"hook_event_name":"Stop","session_id":"s1","cwd":"/src","transcript_path":"/x","stop_reason":"end_turn","stop_hook_active":false}`
	copilotEnd      = `{"hook_event_name":"SessionEnd","session_id":"s1","cwd":"/src","reason":"user_exit"}`
)

func TestWhatCopilotSaysShowsWhatItDoes(t *testing.T) {
	t.Parallel()
	const idle, working = "idle turn 1", "working turn 1"
	for name, c := range map[string]struct{ hooks, want []string }{
		"a tool that needs permission": {
			[]string{copilotStart, copilotPrompt, copilotPre, copilotNotify, copilotPost, copilotStop, copilotEnd},
			[]string{"idle turn 0", working, "permission turn 1", working, idle},
		},
		"one that is refused, and the next": {
			[]string{copilotPrompt, copilotPre, copilotNotify, copilotAsk, copilotAnswered, copilotStop},
			[]string{working, "permission turn 1", "input turn 1", working, idle},
		},
		"a server's form": {
			[]string{copilotPrompt, copilotPre, strings.Replace(copilotNotify, "permission_prompt", "elicitation_dialog", 1), copilotPost},
			[]string{working, "input turn 1", working},
		},
		"a question that outlasts another call": {
			[]string{copilotPrompt, copilotPre, copilotAsk, copilotPost, copilotAnswered},
			[]string{working, "input turn 1", working},
		},
		"a question": {
			[]string{copilotPrompt, copilotAsk, copilotAnswered, copilotStop},
			[]string{working, "input turn 1", working, idle},
		},
		"a subagent": {
			[]string{copilotPrompt, copilotTask, copilotSubStart, copilotSubTool, copilotSubStop, copilotStop},
			[]string{working, working + ", Survey the tests " + working, working + ", Survey the tests exited turn 1", idle + ", Survey the tests exited turn 1"},
		},
		"a failure": {
			[]string{copilotPrompt, copilotError, copilotStop, copilotPrompt},
			[]string{working, "failed turn 1", "working turn 2"},
		},
		"a conversation that is cleared, and the next": {
			[]string{copilotPrompt, copilotEnd, strings.ReplaceAll(copilotPrompt, `"s1"`, `"s2"`)},
			[]string{working, idle, "working turn 2"},
		},
	} {
		t.Run(name, func(t *testing.T) { wantFollows(t, copilot, c.hooks, c.want...) })
	}
}

func TestWhatCopilotSaysOfAFailure(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		copilotError: "Overloaded",
		strings.Replace(copilotError, `{"message":"Overloaded","name":"APIError"}`, `"Overloaded"`, 1): "Overloaded",
	} {
		r, err := readCopilot([]byte(in))
		if err != nil || len(r.Observations) != 1 {
			t.Fatalf("%+v, %v", r, err)
		}
		if got := r.Observations[0].What.(observed.TurnEnded).Why; got != want {
			t.Errorf("got %q", got)
		}
	}
	saysNothing(t, copilot,
		strings.Replace(copilotError, `"recoverable":false`, `"recoverable":true`, 1),
		strings.Replace(copilotError, "model_call", "tool_execution", 1))
}

func TestCopilotSaysNoMoreThanIsSo(t *testing.T) {
	t.Parallel()
	saysNothing(t, copilot,
		"{}",
		// It runs whether or not someone is asked.
		`{"hook_event_name":"PermissionRequest","session_id":"s1","tool_name":"Bash","tool_input":{"command":"ls"}}`,
		`{"hook_event_name":"Notification","sessionId":"s1","notification_type":"shell_completed","message":"Done"}`,
		// Before 1.0.114 it did not say which subagent it is.
		strings.Replace(copilotSubStart, `"agentId":"k1",`, "", 1),
	)
}

// A permission prompt names no one, so it is held for the lead, and a call of a
// subagent's must not settle what may be the lead's.
func TestACopilotSubagentsCallsAreItsOwn(t *testing.T) {
	t.Parallel()
	nested := strings.Replace(copilotGenTool, `"agent_id":"g1"`, `"agent_id":"g2","parent_agent_id":"g1"`, 1)
	r, err := readCopilot([]byte(nested))
	if err != nil || len(r.Observations) != 2 || r.Dir != "" {
		t.Fatalf("%+v, %v", r, err)
	}
	for _, o := range r.Observations {
		if o.Who.Child != "g2" || o.Who.Parent != "g1" || o.Who.Conversation != "" {
			t.Errorf("it is of %+v", o.Who)
		}
	}
	wantFollows(t, copilot,
		[]string{copilotPrompt, copilotPre, copilotNotify, copilotGenTool, copilotGenDone, copilotPost},
		"working turn 1", "permission turn 1", "permission turn 1, working turn 1", "working turn 1, working turn 1")
}

// Older versions do not say that a hook is a subagent's, but name its session.
func TestATurnOfCopilotsSurvivesASubagentsHooks(t *testing.T) {
	t.Parallel()
	old := strings.Replace(copilotSubTool, `"agent_id":"k1","agent_type":"explore",`, "", 1)
	wantFollows(t, copilot, []string{copilotPrompt, old, copilotStop}, "working turn 1", "idle turn 1")
}

func TestCopilotsHooksComeAndGo(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	dir, err := copilot.SettingsPath(func(name string) string { return map[string]string{"COPILOT_HOME": home}[name] })
	if err != nil || dir != filepath.Join(home, "hooks") {
		t.Fatalf("they go in %q, %v", dir, err)
	}
	if ch, err := copilot.Install(dir); err != nil || !ch.Changed {
		t.Fatalf("install: %+v, %v", ch, err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "floe.json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Version int
		Hooks   map[string][]struct {
			Type, Bash string
			TimeoutSec int
		}
	}
	if err := json.Unmarshal(data, &file); err != nil || file.Version != 1 {
		t.Fatalf("%+v, %v", file, err)
	}
	commands := map[string]bool{}
	for event, hooks := range file.Hooks {
		if !slices.Contains(copilotEvents, event) || len(hooks) != 1 || hooks[0].Type != "command" || hooks[0].TimeoutSec != 5 {
			t.Errorf("%s has %+v", event, hooks)
		}
		if event != "SessionStart" {
			commands[hooks[0].Bash] = true
		}
	}
	for command := range commands {
		checkQuiet(t, command, harnessCopilotArgs)
	}
	if len(file.Hooks) != len(copilotEvents) {
		t.Errorf("there are %d events", len(file.Hooks))
	}
	if st, err := copilot.Status(dir); err != nil || !st.Current() {
		t.Errorf("status: %+v, %v", st, err)
	}
	if ch, err := copilot.Uninstall(dir); err != nil || ch.Removed != 1 {
		t.Errorf("uninstall: %+v, %v", ch, err)
	}
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

const harnessCopilotArgs = "agent report --hook --kind copilot"

// The task tool's mode and what a notification holds are as the runtime of
// Copilot CLI 1.0.129 has them. None was captured.
const (
	copilotBackground = `{"hook_event_name":"PreToolUse","session_id":"s1","cwd":"/src","tool_name":"task","tool_use_id":"t1","tool_input":{"agent_type":"explore","name":"survey","description":"Survey the tests","prompt":"Look","mode":"background"}}`
	copilotStarted    = `{"hook_event_name":"PostToolUse","session_id":"s1","cwd":"/src","tool_name":"task","tool_use_id":"t1","tool_input":{"agent_type":"explore","name":"survey","description":"Survey the tests","prompt":"Look","mode":"background"},"tool_result":{"result_type":"success","text_result_for_llm":"Agent started in background with agent_id: k1."}}`
	copilotGeneral    = `{"hook_event_name":"PreToolUse","session_id":"s1","cwd":"/src","tool_name":"task","tool_use_id":"t2","tool_input":{"agent_type":"general-purpose","name":"fixer","description":"Fix the tests","prompt":"Fix","mode":"sync"}}`
	copilotGenTool    = `{"hook_event_name":"PreToolUse","session_id":"g1","agent_id":"g1","agent_type":"general-purpose","cwd":"/src","tool_name":"bash","tool_use_id":"b1","tool_input":{"command":"make test"}}`
	copilotDone       = `{"sessionId":"s1","timestamp":1796265742900,"cwd":"/src","hook_event_name":"Notification","title":"Agent completed","notification_type":"agent_completed","message":"Agent \"fixer\" (general-purpose) has completed successfully. Use read_agent with agent_id \"g1\" to read the results."}`
	copilotGenDone    = `{"hook_event_name":"PostToolUse","session_id":"g1","agent_id":"g1","agent_type":"general-purpose","cwd":"/src","tool_name":"bash","tool_use_id":"b1","tool_input":{"command":"make test"},"tool_result":{"result_type":"success","text_result_for_llm":"ok"}}`
)

func TestACopilotSubagentInTheBackgroundOutlivesTheTurn(t *testing.T) {
	t.Parallel()
	const child = ", Survey the tests "
	wantFollows(t, copilot,
		[]string{copilotPrompt, copilotBackground, copilotStarted, copilotSubStart, copilotStop, copilotSubStop},
		"working turn 1", "working turn 1"+child+"working turn 1", "idle turn 1"+child+"working turn 1", "idle turn 1"+child+"exited turn 1")
}

// The general-purpose subagent runs no SubagentStop, so only the notification
// tells that one in the background is done.
func TestACopilotNotificationEndsTheSubagentItNames(t *testing.T) {
	t.Parallel()
	const child = ", Fix the tests "
	background := strings.Replace(copilotGeneral, `"sync"`, `"background"`, 1)
	for name, kind := range map[string]string{"done": "agent_completed", "idle": "agent_idle"} {
		t.Run(name, func(t *testing.T) {
			done := strings.Replace(copilotDone, "agent_completed", kind, 1)
			wantFollows(t, copilot,
				[]string{copilotPrompt, background, copilotStop, copilotGenTool, copilotGenDone, done},
				"working turn 1", "idle turn 1", "idle turn 1"+child+"working turn 1", "idle turn 1"+child+"exited turn 1")
		})
	}
	saysNothing(t, copilot, strings.Replace(copilotDone, ` Use read_agent with agent_id \"g1\" to read the results.`, "", 1))
}

func TestACopilotSubagentWithoutHooksOfItsOwnShowsByItsCalls(t *testing.T) {
	t.Parallel()
	const child = ", Fix the tests "
	wantFollows(t, copilot,
		[]string{copilotPrompt, copilotGeneral, copilotGenTool, copilotGenDone, copilotStop},
		"working turn 1", "working turn 1"+child+"working turn 1", "idle turn 1"+child+"exited turn 1")
}
