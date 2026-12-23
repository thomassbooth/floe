package hooks

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// replay is replayFrom for Claude Code. Some events can be left out, as an older
// version or older hooks would.
func replay(t *testing.T, name string, without ...string) []string {
	t.Helper()
	return replayFrom(t, "claude-2.1.355", name, func(data []byte) (string, []lifecycle.Observation, error) {
		in, err := ParseClaudeInput(data)
		if slices.Contains(without, in.Event) {
			return in.Event, nil, err
		}
		return in.Event, ClaudeObservations(in), err
	})
}

// replayFrom plays what a real agent gave its hooks on macOS, without paths,
// prompts and answers, and returns each change in what shows of it.
func replayFrom(t *testing.T, version, name string, read func([]byte) (event string, says []lifecycle.Observation, err error)) []string {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", version, name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	start := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	l := lifecycle.New()
	var out []string
	last := ""
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		var hook struct {
			At float64
			In json.RawMessage
		}
		if err := json.Unmarshal(lines.Bytes(), &hook); err != nil {
			t.Fatal(err)
		}
		event, says, err := read(hook.In)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range says {
			o.At = start.Add(time.Duration(hook.At * float64(time.Second)))
			o.Who.Process, o.Who.Window = lifecycle.Process{PID: 1, Started: 1}, "w1"
			if _, err := l.Observe(o); err != nil && !errors.Is(err, lifecycle.ErrLate) {
				t.Fatalf("%s at %v: %#v: %v", event, hook.At, o, err)
			}
		}
		if now := shows(l); now != last {
			out = append(out, event+": "+now)
			last = now
		}
	}
	if err := lines.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func shows(l *lifecycle.Lifecycle) string {
	names := map[agent.Status]string{
		agent.StatusExited: "exited", agent.StatusNeedsPermission: "permission", agent.StatusNeedsInput: "input",
		agent.StatusWorking: "working", agent.StatusFailed: "failed", agent.StatusIdle: "idle",
	}
	var out []string
	for _, a := range l.Agents() {
		s := fmt.Sprintf("%s turn %d", names[a.Status()], a.Execution.Turn.Number)
		if about := l.Details(a.ID).About; about != "" {
			s = about + " " + s
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

func TestWhatClaudeCodeSaysShowsWhatItDoes(t *testing.T) {
	sessions := map[string][]string{
		"background-subagent-asks": {
			"SessionStart: idle turn 0",
			"UserPromptSubmit: working turn 1",
			"SubagentStart: working turn 1, Run touch probe-h1.txt working turn 1",
			"Stop: idle turn 1, Run touch probe-h1.txt working turn 1",
			"PermissionRequest: idle turn 1, Run touch probe-h1.txt permission turn 1",
			"PostToolUse: idle turn 1, Run touch probe-h1.txt working turn 1",
			"SubagentStop: idle turn 1, Run touch probe-h1.txt exited turn 1",
			"UserPromptSubmit: working turn 2, Run touch probe-h1.txt exited turn 1",
			"Stop: idle turn 2, Run touch probe-h1.txt exited turn 1",
			"SessionEnd: exited turn 2, Run touch probe-h1.txt exited turn 1",
		},
		"blocked-subagent-stopped": {
			"SessionStart: idle turn 0",
			"UserPromptSubmit: working turn 1",
			"PostToolUse: working turn 1, asker working turn 1",
			"PermissionRequest: working turn 1, asker permission turn 1",
			"PostToolUse: working turn 1, asker exited turn 1",
			"Stop: idle turn 1, asker exited turn 1",
		},
		"interrupt-then-clear": {
			"SessionStart: idle turn 0",
			"UserPromptSubmit: working turn 1",
			"Interrupt: idle turn 1",
			"UserPromptSubmit: working turn 2",
			"Stop: idle turn 2",
			"SessionEnd: exited turn 2",
		},
		"permission-given-then-refused": {
			"SessionStart: idle turn 0",
			"UserPromptSubmit: working turn 1",
			"PermissionRequest: permission turn 1",
			"PostToolUse: working turn 1",
			"Stop: idle turn 1",
			"UserPromptSubmit: working turn 2",
			"PermissionRequest: permission turn 2",
			"Interrupt: idle turn 2",
			"SessionEnd: exited turn 2",
		},
		"prompt-during-a-turn": {
			"SessionStart: idle turn 0",
			"UserPromptSubmit: working turn 1",
			"Stop: idle turn 1",
			"SessionEnd: exited turn 1",
		},
		"question-answered-then-dismissed": {
			"SessionStart: idle turn 0",
			"UserPromptSubmit: working turn 1",
			"PreToolUse: input turn 1",
			"PostToolUse: working turn 1",
			"Stop: idle turn 1",
			"UserPromptSubmit: working turn 2",
			"PreToolUse: input turn 2",
			"Interrupt: idle turn 2",
			"SessionEnd: exited turn 2",
		},
		"two-calls-ask": {
			"SessionStart: idle turn 0",
			"UserPromptSubmit: working turn 1",
			"PermissionRequest: permission turn 1",
			"PostToolUse: working turn 1",
			"PermissionRequest: permission turn 1",
			"PostToolUse: working turn 1",
			"Stop: idle turn 1",
			"SessionEnd: exited turn 1",
		},
	}
	if files, _ := filepath.Glob("testdata/claude-2.1.355/*.jsonl"); len(files) != len(sessions) {
		t.Errorf("%d recorded sessions, but %d expected", len(files), len(sessions))
	}
	for name, want := range sessions {
		t.Run(name, func(t *testing.T) {
			if got := replay(t, name); !slices.Equal(got, want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// Installs leave out SubagentStart where Claude Code may not know it.
func TestASubagentIsKnownWithoutWordOfItsStart(t *testing.T) {
	got := replay(t, "background-subagent-asks", "SubagentStart")
	want := "PostToolUse: working turn 1, Run touch probe-h1.txt working turn 1"
	if !slices.Contains(got, want) {
		t.Errorf("got\n%s\nwant among them\n%s", strings.Join(got, "\n"), want)
	}
}

// Without PermissionRequest, what is left is a reminder, which does not say
// that it is the subagent's. It must not stir the parent, which is done.
func TestAReminderDoesNotStirAnAgentThatIsDone(t *testing.T) {
	for _, s := range replay(t, "background-subagent-asks", "PermissionRequest") {
		if strings.Contains(s, "permission") || strings.HasPrefix(s, "Notification") {
			t.Errorf("the reminder changed what shows: %s", s)
		}
	}
	got := replay(t, "permission-given-then-refused", "PermissionRequest")
	if want := "Notification: permission turn 1"; !slices.Contains(got, want) {
		t.Errorf("got\n%s\nwant among them\n%s", strings.Join(got, "\n"), want)
	}
}

func TestClaudeObservations(t *testing.T) {
	lead := lifecycle.Origin{Harness: "claude", Conversation: "b57ca5ae"}
	child := func(id string) lifecycle.Origin {
		who := lead
		who.Child = id
		return who
	}
	const turn = "b4072919"
	for _, tc := range []struct {
		name string
		in   string
		want []lifecycle.Observation
	}{
		{"a turn that failed", `{"session_id":"b57ca5ae","prompt_id":"b4072919","hook_event_name":"StopFailure","error":"rate_limit","last_assistant_message":"API Error: Rate limit reached"}`,
			[]lifecycle.Observation{{Who: lead, Turn: turn, What: lifecycle.TurnEnded{How: agent.Failed, Why: "API Error: Rate limit reached"}}}},
		{"a turn that failed without a message", `{"session_id":"b57ca5ae","hook_event_name":"StopFailure","error":"rate_limit"}`,
			[]lifecycle.Observation{{Who: lead, What: lifecycle.TurnEnded{How: agent.Failed, Why: "rate_limit"}}}},
		{"clearing", `{"session_id":"b57ca5ae","prompt_id":"other","hook_event_name":"SessionEnd","reason":"clear"}`,
			[]lifecycle.Observation{{Who: lead, What: lifecycle.TurnEnded{How: agent.Interrupted}}}},
		{"resuming another", `{"session_id":"b57ca5ae","prompt_id":"other","hook_event_name":"SessionEnd","reason":"resume"}`,
			[]lifecycle.Observation{{Who: lead, What: lifecycle.TurnEnded{How: agent.Interrupted}}}},
		{"quitting", `{"session_id":"b57ca5ae","prompt_id":"other","hook_event_name":"SessionEnd","reason":"other"}`,
			[]lifecycle.Observation{{Who: lead, What: lifecycle.Ended{Reason: agent.Finished}}}},
		{"a tool that failed", `{"session_id":"b57ca5ae","prompt_id":"b4072919","hook_event_name":"PostToolUseFailure","tool_name":"Bash","tool_use_id":"x"}`,
			[]lifecycle.Observation{{Who: lead, Turn: turn, What: lifecycle.ToolEnded{Call: "x"}}}},
		{"a tool without an ID", `{"session_id":"b57ca5ae","hook_event_name":"PostToolUse","tool_name":"Bash"}`,
			[]lifecycle.Observation{{Who: lead, What: lifecycle.ToolEnded{Call: "Bash"}}}},
		{"a subagent that returns", capturedAgentEnd, []lifecycle.Observation{
			{Who: child("af7b4a53b10b76638"), What: lifecycle.Ended{Reason: agent.Finished}},
			{Who: lead, Turn: turn, What: lifecycle.ChildDescribed{Child: "af7b4a53b10b76638", Details: lifecycle.Details{
				Call: "toolu_01T3Q6V1i7nhyspqRm64gGEv", Kind: "Explore", About: "List text files",
			}}},
			{Who: lead, Turn: turn, What: lifecycle.ToolEnded{Call: "toolu_01T3Q6V1i7nhyspqRm64gGEv"}},
		}},
		{"starting a subagent", capturedAgentPre, []lifecycle.Observation{
			{Who: lead, Turn: turn, What: lifecycle.ToolBegan{Call: "toolu_01T3Q6V1i7nhyspqRm64gGEv", Tool: "Agent", Mark: "4e1c011ad7b3d453"}},
			{Who: lead, Turn: turn, What: lifecycle.ChildAnnounced{Details: lifecycle.Details{
				Call: "toolu_01T3Q6V1i7nhyspqRm64gGEv", Kind: "Explore", About: "List text files",
			}}},
		}},
		{"a subagent sent to the background", backgroundLaunched, []lifecycle.Observation{
			{Who: lead, What: lifecycle.ChildDescribed{Child: "bg1", Details: lifecycle.Details{
				Call: "toolu_1", Kind: "general-purpose", About: "Survey the tests", Background: true,
			}}},
			{Who: child("bg1"), What: lifecycle.Began{Kind: "general-purpose", Call: "toolu_1"}},
			{Who: lead, What: lifecycle.ToolEnded{Call: "toolu_1"}},
		}},
		{"a subagent's own subagent", `{"session_id":"b57ca5ae","agent_id":"bg1","hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"x","tool_response":{"status":"completed","agentId":"bg2"}}`,
			[]lifecycle.Observation{{Who: child("bg1"), What: lifecycle.ToolEnded{Call: "x"}}}},
		{"a subagent's tool, in its parent's turn", capturedSubPost, []lifecycle.Observation{
			{Who: child("a2687dbe6f4c9c86c"), What: lifecycle.ToolEnded{Call: "toolu_019nrE6AraT1An7C2GSavocK"}},
		}},
		{"a subagent that stops", capturedSubStop, []lifecycle.Observation{
			{Who: child("af7b4a53b10b76638"), What: lifecycle.Ended{Reason: agent.Finished}},
		}},
		{"stopping a subagent", stoppedSubagent, []lifecycle.Observation{
			{Who: child("bg1"), What: lifecycle.Ended{Reason: agent.Stopped}},
			{Who: lead, What: lifecycle.ToolEnded{Call: "x"}},
		}},
		{"stopping a command", stoppedCommand, []lifecycle.Observation{{Who: lead, What: lifecycle.ToolEnded{Call: "x"}}}},
		{"a turn that ends with a subagent in the background", backgroundStop, []lifecycle.Observation{
			{Who: lead, What: lifecycle.ChildrenLeft{Running: []string{"bg1"}}},
			{Who: lead, What: lifecycle.TurnEnded{How: agent.Completed}},
		}},
		{"a turn that ends in an older version", `{"session_id":"b57ca5ae","hook_event_name":"Stop"}`,
			[]lifecycle.Observation{{Who: lead, What: lifecycle.TurnEnded{How: agent.Completed}}}},
		{"a server that asks", `{"session_id":"b57ca5ae","prompt_id":"b4072919","hook_event_name":"Notification","notification_type":"elicitation_dialog","message":"Which account?"}`,
			[]lifecycle.Observation{{Who: lead, Turn: turn, What: lifecycle.StillWaits{Kind: agent.Input, Text: "Which account?"}}}},
		{"still at its prompt", `{"session_id":"b57ca5ae","hook_event_name":"Notification","notification_type":"idle_prompt"}`, nil},
		{"a stop from a version without subagents' IDs", `{"session_id":"b57ca5ae","hook_event_name":"SubagentStop"}`, nil},
		{"an event it does not know", `{"session_id":"b57ca5ae","hook_event_name":"PreCompact"}`, nil},
	} {
		in, err := ParseClaudeInput([]byte(tc.in))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got := ClaudeObservations(in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got\n%+v\nwant\n%+v", tc.name, got, tc.want)
		}
	}
}

func TestARequestHasTheMarkOfItsCallAlone(t *testing.T) {
	mark := func(tool, input string) string {
		return ClaudeInput{ToolName: tool, ToolInput: json.RawMessage(input)}.callMark()
	}
	same := mark("Bash", `{"command":"ls"}`)
	if same != mark("Bash", `{"command":"ls"}`) {
		t.Error("the same call has two marks")
	}
	for _, other := range []string{mark("PowerShell", `{"command":"ls"}`), mark("Bash", `{"command":"rm"}`)} {
		if other == same {
			t.Error("different calls have the same mark")
		}
	}
}
