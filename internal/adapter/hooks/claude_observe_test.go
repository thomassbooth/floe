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
	"github.com/thomassbooth/floe/internal/observed"
)

// Inputs Claude Code 2.1.332 gave floe's hook in one run that started two
// Explore subagents in the foreground, trimmed of what floe does not read.
const (
	capturedAgentPre = `{"session_id":"b57ca5ae","prompt_id":"b4072919","permission_mode":"default","effort":{"level":"medium"},"hook_event_name":"PreToolUse","tool_name":"Agent","tool_input":{"description":"List text files","prompt":"Use glob to find all *.txt files in the working directory","subagent_type":"Explore","run_in_background":false},"tool_use_id":"toolu_01T3Q6V1i7nhyspqRm64gGEv"}`
	capturedSubPre   = `{"session_id":"b57ca5ae","prompt_id":"b4072919","permission_mode":"default","agent_id":"af7b4a53b10b76638","agent_type":"Explore","effort":{"level":"medium"},"hook_event_name":"PreToolUse","tool_name":"Glob","tool_input":{"pattern":"*.txt","path":"/private/tmp/hookcap"},"tool_use_id":"toolu_01CFqj9zvxpxYJfje42Vj74Z"}`
	capturedSubPost  = `{"session_id":"b57ca5ae","prompt_id":"b4072919","agent_id":"a2687dbe6f4c9c86c","agent_type":"Explore","hook_event_name":"PostToolUse","tool_name":"Read","tool_input":{"file_path":"/private/tmp/hookcap/notes.txt"},"tool_response":{"type":"text","file":{"filePath":"/private/tmp/hookcap/notes.txt","content":"hello\n","numLines":2,"startLine":1,"totalLines":2}},"tool_use_id":"toolu_019nrE6AraT1An7C2GSavocK","duration_ms":4}`
	capturedSubStop  = `{"session_id":"b57ca5ae","prompt_id":"b4072919","agent_id":"af7b4a53b10b76638","agent_type":"Explore","hook_event_name":"SubagentStop","stop_hook_active":false,"agent_transcript_path":"/x.jsonl","last_assistant_message":"The ` + "`*.txt`" + ` glob in the hookcap directory matched one file:\n\n- ` + "`/private/tmp/hookcap/notes.txt`" + `","background_tasks":[],"session_crons":[]}`
	capturedAgentEnd = `{"session_id":"b57ca5ae","prompt_id":"b4072919","hook_event_name":"PostToolUse","tool_name":"Agent","tool_input":{"description":"List text files","prompt":"Use glob","subagent_type":"Explore","run_in_background":false},"tool_response":{"status":"completed","prompt":"Use glob","agentId":"af7b4a53b10b76638","agentType":"Explore","toolsUsed":["Glob"],"content":[{"type":"text","text":"<tools-used-before-summary>Glob</tools-used-before-summary>\n"},{"type":"text","text":"The ` + "`*.txt`" + ` glob matched one file:\n\n- notes.txt"}],"totalDurationMs":2590,"canContinueAgent":true},"tool_use_id":"toolu_01T3Q6V1i7nhyspqRm64gGEv","duration_ms":2591}`
	capturedStop     = `{"session_id":"b57ca5ae","prompt_id":"b4072919","hook_event_name":"Stop","stop_hook_active":false,"last_assistant_message":"Both Explore subagents finished. The only ` + "`*.txt`" + ` file is ` + "`notes.txt`" + `, and it contains ` + "`hello`" + `.","background_tasks":[],"session_crons":[]}`
	capturedPrompt   = `{"session_id":"b57ca5ae","prompt_id":"b4072919","permission_mode":"default","hook_event_name":"UserPromptSubmit","prompt":"Launch two Explore subagents at the same time"}`
)

// Inputs of a background subagent, shaped as Claude Code sends them.
const (
	backgroundLaunched = `{"session_id":"b57ca5ae","hook_event_name":"PostToolUse","tool_name":"Agent","tool_input":{"description":"Survey the tests","prompt":"Look","subagent_type":"general-purpose","run_in_background":true},"tool_response":{"isAsync":true,"status":"async_launched","agentId":"bg1","description":"Survey the tests","prompt":"Look"},"tool_use_id":"toolu_1"}`
	backgroundStop     = `{"session_id":"b57ca5ae","hook_event_name":"Stop","stop_hook_active":false,"last_assistant_message":"# Started\n\nThe survey runs in the background.","background_tasks":[{"id":"bg1","type":"subagent","status":"running","description":"Survey the tests","agent_type":"general-purpose"},{"id":"sh1","type":"shell","status":"running","description":"npm run dev"}],"session_crons":[]}`
	subagentAsks       = `{"session_id":"b57ca5ae","agent_id":"bg1","agent_type":"general-purpose","hook_event_name":"Notification","notification_type":"permission_prompt","message":"Claude needs your permission to use Bash"}`
)

// What TaskStop returns, from Claude Code 2.1.355.
const (
	stoppedSubagent = `{"session_id":"b57ca5ae","hook_event_name":"PostToolUse","tool_name":"TaskStop","tool_use_id":"x","tool_input":{"task_id":"bg1"},"tool_response":{"message":"Successfully stopped task: bg1 (Survey)","task_id":"bg1","task_type":"local_agent","command":"Survey"}}`
	stoppedCommand  = `{"session_id":"b57ca5ae","hook_event_name":"PostToolUse","tool_name":"TaskStop","tool_use_id":"x","tool_input":{"task_id":"b1"},"tool_response":{"task_id":"b1","task_type":"local_bash","command":"sleep 100"}}`
)

// replay is replayFrom for Claude Code. Some events can be left out, as an older
// version or older hooks would.
func replay(t *testing.T, name string, without ...string) []string {
	t.Helper()
	return replayFrom(t, "claude-2.1.355", name, func(data []byte) (string, []observed.Observation, error) {
		in, err := ParseClaudeInput(data)
		if slices.Contains(without, in.Event) {
			return in.Event, nil, err
		}
		return in.Event, ClaudeObservations(in), err
	})
}

// replayFrom plays what a real agent gave its hooks on macOS, without paths,
// prompts and answers, and returns each change in what shows of it.
func replayFrom(t *testing.T, version, name string, read func([]byte) (event string, says []observed.Observation, err error)) []string {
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
			o.Who.Process, o.Who.Window = observed.Process{PID: 1, Started: 1}, "w1"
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
		agent.StatusExited: "exited", agent.StatusNeedsPermission: "permission", agent.StatusNeedsInput: "input", agent.StatusNeedsSomeone: "someone",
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
	t.Parallel()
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
	t.Parallel()
	got := replay(t, "background-subagent-asks", "SubagentStart")
	want := "PostToolUse: working turn 1, Run touch probe-h1.txt working turn 1"
	if !slices.Contains(got, want) {
		t.Errorf("got\n%s\nwant among them\n%s", strings.Join(got, "\n"), want)
	}
}

// Without PermissionRequest, what is left is a reminder, which does not say
// that it is the subagent's. It must not stir the parent, which is done.
func TestAReminderDoesNotStirAnAgentThatIsDone(t *testing.T) {
	t.Parallel()
	for _, s := range replay(t, "background-subagent-asks", "PermissionRequest") {
		if strings.Contains(s, "permission") || strings.HasPrefix(s, "Notification") {
			t.Errorf("the reminder changed what shows: %s", s)
		}
	}
	got := replay(t, "permission-given-then-refused", "PermissionRequest")
	i := slices.Index(got, "Notification: permission turn 1")
	if i < 0 || got[i+1] != "PostToolUse: working turn 1" {
		t.Errorf("it is not settled by the call's end:\n%s", strings.Join(got, "\n"))
	}
}

// A form of an MCP server's has no request that names the call it is in.
func TestAServersFormIsOverWithItsCall(t *testing.T) {
	t.Parallel()
	const base = `{"session_id":"c1","prompt_id":"p1","tool_name":"mcp__crm__find","tool_use_id":"x","hook_event_name":`
	claude, _ := HarnessNamed("claude")
	wantFollows(t, claude, []string{
		base + `"UserPromptSubmit"}`, base + `"PreToolUse"}`,
		base + `"Notification","notification_type":"elicitation_dialog","message":"Which account?"}`,
		base + `"PostToolUse"}`,
	}, "working turn 1", "input turn 1", "working turn 1")
}

func TestClaudeObservations(t *testing.T) {
	t.Parallel()
	lead := observed.Origin{Harness: "claude", Conversation: "b57ca5ae"}
	child := func(id string) observed.Origin {
		who := lead
		who.Child = id
		return who
	}
	const turn = "b4072919"
	for _, tc := range []struct {
		name string
		in   string
		want []observed.Observation
	}{
		{"a turn that failed", `{"session_id":"b57ca5ae","prompt_id":"b4072919","hook_event_name":"StopFailure","error":"rate_limit","last_assistant_message":"API Error: Rate limit reached"}`,
			[]observed.Observation{{Who: lead, Turn: turn, What: observed.TurnEnded{How: agent.Failed, Why: "API Error: Rate limit reached"}}}},
		{"a turn that failed without a message", `{"session_id":"b57ca5ae","hook_event_name":"StopFailure","error":"rate_limit"}`,
			[]observed.Observation{{Who: lead, What: observed.TurnEnded{How: agent.Failed, Why: "rate_limit"}}}},
		{"clearing", `{"session_id":"b57ca5ae","prompt_id":"other","hook_event_name":"SessionEnd","reason":"clear"}`,
			[]observed.Observation{{Who: lead, What: observed.TurnEnded{How: agent.Interrupted}}}},
		{"resuming another", `{"session_id":"b57ca5ae","prompt_id":"other","hook_event_name":"SessionEnd","reason":"resume"}`,
			[]observed.Observation{{Who: lead, What: observed.TurnEnded{How: agent.Interrupted}}}},
		{"quitting", `{"session_id":"b57ca5ae","prompt_id":"other","hook_event_name":"SessionEnd","reason":"other"}`,
			[]observed.Observation{{Who: lead, What: observed.Ended{Reason: agent.Finished}}}},
		{"a tool that failed", `{"session_id":"b57ca5ae","prompt_id":"b4072919","hook_event_name":"PostToolUseFailure","tool_name":"Bash","tool_use_id":"x"}`,
			[]observed.Observation{{Who: lead, Turn: turn, What: observed.ToolEnded{Call: "x"}}, {Who: lead, Turn: turn, What: observed.Settled{Call: "x"}}}},
		{"a tool without an ID", `{"session_id":"b57ca5ae","hook_event_name":"PostToolUse","tool_name":"Bash"}`,
			[]observed.Observation{{Who: lead, What: observed.ToolEnded{Call: "Bash"}}, {Who: lead, What: observed.Settled{Call: "Bash"}}}},
		{"a subagent that returns", capturedAgentEnd, []observed.Observation{
			{Who: child("af7b4a53b10b76638"), What: observed.Ended{Reason: agent.Finished}},
			{Who: lead, Turn: turn, What: observed.ChildDescribed{Child: "af7b4a53b10b76638", Details: observed.Details{
				Call: "toolu_01T3Q6V1i7nhyspqRm64gGEv", Kind: "Explore", About: "List text files",
			}}},
			{Who: lead, Turn: turn, What: observed.ToolEnded{Call: "toolu_01T3Q6V1i7nhyspqRm64gGEv"}}, {Who: lead, Turn: turn, What: observed.Settled{Call: "toolu_01T3Q6V1i7nhyspqRm64gGEv"}},
		}},
		{"starting a subagent", capturedAgentPre, []observed.Observation{
			{Who: lead, Turn: turn, What: observed.ToolBegan{Call: "toolu_01T3Q6V1i7nhyspqRm64gGEv", Tool: "Agent", Mark: "4e1c011ad7b3d453"}},
			{Who: lead, Turn: turn, What: observed.ChildAnnounced{Details: observed.Details{
				Call: "toolu_01T3Q6V1i7nhyspqRm64gGEv", Kind: "Explore", About: "List text files",
			}}},
		}},
		{"a subagent sent to the background", backgroundLaunched, []observed.Observation{
			{Who: lead, What: observed.ChildDescribed{Child: "bg1", Details: observed.Details{
				Call: "toolu_1", Kind: "general-purpose", About: "Survey the tests", Background: true,
			}}},
			{Who: child("bg1"), What: observed.Began{Kind: "general-purpose", Call: "toolu_1"}},
			{Who: lead, What: observed.ToolEnded{Call: "toolu_1"}}, {Who: lead, What: observed.Settled{Call: "toolu_1"}},
		}},
		{"a subagent's own subagent", `{"session_id":"b57ca5ae","agent_id":"bg1","hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"x","tool_response":{"status":"completed","agentId":"bg2"}}`,
			[]observed.Observation{
				{Who: child("bg2"), What: observed.Ended{Reason: agent.Finished}},
				{Who: child("bg1"), What: observed.ChildDescribed{Child: "bg2", Details: observed.Details{Call: "x"}}},
				{Who: child("bg1"), What: observed.ToolEnded{Call: "x"}},
			}},
		{"a subagent's tool, in its parent's turn", capturedSubPost, []observed.Observation{
			{Who: child("a2687dbe6f4c9c86c"), What: observed.ToolEnded{Call: "toolu_019nrE6AraT1An7C2GSavocK"}},
		}},
		{"a subagent that stops", capturedSubStop, []observed.Observation{
			{Who: child("af7b4a53b10b76638"), What: observed.Ended{Reason: agent.Finished}},
		}},
		{"stopping a subagent", stoppedSubagent, []observed.Observation{
			{Who: child("bg1"), What: observed.Ended{Reason: agent.Stopped}},
			{Who: lead, What: observed.ToolEnded{Call: "x"}}, {Who: lead, What: observed.Settled{Call: "x"}},
		}},
		{"stopping a command", stoppedCommand, []observed.Observation{{Who: lead, What: observed.ToolEnded{Call: "x"}}, {Who: lead, What: observed.Settled{Call: "x"}}}},
		{"a turn that ends with a subagent and a command in the background", backgroundStop, []observed.Observation{
			{Who: lead, What: observed.ChildrenLeft{Running: []string{"bg1"}}},
			{Who: lead, What: observed.TurnEnded{How: agent.Completed, Said: "# Started\n\nThe survey runs in the background.", Waits: true}},
		}},
		{"a turn that ends in an older version", `{"session_id":"b57ca5ae","hook_event_name":"Stop"}`,
			[]observed.Observation{{Who: lead, What: observed.TurnEnded{How: agent.Completed}}}},
		{"a server that asks", `{"session_id":"b57ca5ae","prompt_id":"b4072919","hook_event_name":"Notification","notification_type":"elicitation_dialog","message":"Which account?"}`,
			[]observed.Observation{{Who: lead, Turn: turn, What: observed.StillWaits{Kind: agent.Input, Text: "Which account?"}}}},
		{"a permission prompt in an older version", `{"session_id":"b57ca5ae","hook_event_name":"Notification","message":"Claude needs your permission to use Bash"}`,
			[]observed.Observation{{Who: lead, What: observed.StillWaits{Kind: agent.Permission, Text: "Claude needs your permission to use Bash"}}}},
		{"at its prompt in an older version", `{"session_id":"b57ca5ae","hook_event_name":"Notification","message":"Claude is waiting for your input"}`, nil},
		{"signing in", `{"session_id":"b57ca5ae","hook_event_name":"Notification","notification_type":"auth_success"}`, nil},
		{"odd tool input", `{"session_id":"b57ca5ae","hook_event_name":"PostToolUse","tool_name":"Read","tool_use_id":"x","tool_input":{"file_path":7}}`,
			[]observed.Observation{{Who: lead, What: observed.ToolEnded{Call: "x"}}, {Who: lead, What: observed.Settled{Call: "x"}}}},
		{"a subagent that returns without its ID", `{"session_id":"b57ca5ae","hook_event_name":"PostToolUse","tool_name":"Task","tool_use_id":"x","tool_response":"done"}`,
			[]observed.Observation{{Who: lead, What: observed.ToolEnded{Call: "x"}}, {Who: lead, What: observed.Settled{Call: "x"}}}},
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
	t.Parallel()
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

// SubagentStart runs beside the hook that tells the subagent's ID and what it
// was asked to do, so the two arrive in either order.
func TestAStartedSubagentIsListedOnceUnderWhatItWasAskedToDo(t *testing.T) {
	t.Parallel()
	const (
		preA   = `{"session_id":"c","hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"ta","tool_input":{"description":"Map the auth flow"}}`
		preB   = `{"session_id":"c","hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"tb","tool_input":{"description":"Read the notes"}}`
		startA = `{"session_id":"c","hook_event_name":"SubagentStart","agent_id":"a","agent_type":"general-purpose"}`
		startB = `{"session_id":"c","hook_event_name":"SubagentStart","agent_id":"b","agent_type":"general-purpose"}`
		postA  = `{"session_id":"c","hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"ta","tool_input":{"description":"Map the auth flow"},"tool_response":{"status":"async_launched","agentId":"a"}}`
		postB  = `{"session_id":"c","hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"tb","tool_input":{"description":"Read the notes"},"tool_response":{"status":"async_launched","agentId":"b"}}`
	)
	typed := func(hook string) string {
		return strings.Replace(hook, `"description"`, `"subagent_type":"general-purpose","description"`, 1)
	}
	for name, order := range map[string][]string{
		"in order":                   {preA, startA, postA, preB, startB, postB},
		"started after it is named":  {preA, postA, startA, preB, postB, startB},
		"started before its call":    {startA, preA, postA, startB, preB, postB},
		"side by side, second first": {preA, preB, startB, startA, postB, postA},
	} {
		for _, kind := range []string{"", "general-purpose"} {
			l := lifecycle.New()
			who := observed.Origin{Harness: "claude", Conversation: "c", Window: "w1", Process: observed.Process{PID: 1, Started: 1}}
			at := time.Unix(1, 0)
			see := func(o observed.Observation) {
				at = at.Add(time.Millisecond)
				o.At, o.Who.Window, o.Who.Process = at, who.Window, who.Process
				if _, err := l.Observe(o); err != nil && !errors.Is(err, lifecycle.ErrLate) {
					t.Fatalf("%s: %#v: %v", name, o, err)
				}
			}
			see(observed.Observation{Who: who, What: observed.PromptTaken{}})
			for _, hook := range order {
				if kind != "" {
					hook = typed(hook)
				}
				in, err := ParseClaudeInput([]byte(hook))
				if err != nil {
					t.Fatal(err)
				}
				for _, o := range ClaudeObservations(in) {
					see(o)
				}
			}
			got := make(map[string]string)
			children := l.Children(l.In("w1")[0])
			for _, id := range children {
				got[l.ChildID(id)] = l.Details(id).About
			}
			if want := map[string]string{"a": "Map the auth flow", "b": "Read the notes"}; len(children) != 2 || !reflect.DeepEqual(got, want) {
				t.Errorf("%s, of kind %q: got %+v", name, kind, got)
			}
		}
	}
}

// Made up of what is recorded: the tool a subagent starts with, and the ID that
// all the hooks of a subagent have.
func TestASubagentsOwnSubagentIsKnownToBeIts(t *testing.T) {
	t.Parallel()
	claude := func(data []byte) ([]observed.Observation, error) {
		in, err := ParseClaudeInput(data)
		return ClaudeObservations(in), err
	}
	codex := func(data []byte) ([]observed.Observation, error) {
		in, err := ParseCodexInput(data)
		return CodexObservations(in), err
	}
	for name, tc := range map[string]struct {
		read  func([]byte) ([]observed.Observation, error)
		hooks []string
		// by is who started the inner one, as far as was known when it came.
		by     agent.ID
		inside agent.ID
	}{
		"claude, waited for": {claude, []string{
			`{"session_id":"c","hook_event_name":"UserPromptSubmit","prompt_id":"p"}`,
			`{"session_id":"c","hook_event_name":"SubagentStart","agent_id":"a","agent_type":"Plan"}`,
			`{"session_id":"c","hook_event_name":"PreToolUse","agent_id":"a","tool_name":"Agent","tool_use_id":"x","tool_input":{"description":"Map it","subagent_type":"Explore"}}`,
			`{"session_id":"c","hook_event_name":"SubagentStart","agent_id":"b","agent_type":"Explore"}`,
		}, "agent-2", "agent-2"},
		"claude, in the background": {claude, []string{
			`{"session_id":"c","hook_event_name":"UserPromptSubmit","prompt_id":"p"}`,
			`{"session_id":"c","hook_event_name":"SubagentStart","agent_id":"a","agent_type":"Plan"}`,
			`{"session_id":"c","hook_event_name":"PostToolUse","agent_id":"a","tool_name":"Agent","tool_use_id":"x","tool_input":{"description":"Map it","subagent_type":"Explore"},"tool_response":{"status":"async_launched","agentId":"b"}}`,
		}, "agent-2", "agent-1"},
		"codex": {codex, []string{
			`{"session_id":"c","hook_event_name":"UserPromptSubmit","turn_id":"1"}`,
			`{"session_id":"c","hook_event_name":"SubagentStart","turn_id":"2","agent_id":"a","agent_type":"default"}`,
			`{"session_id":"c","hook_event_name":"PostToolUse","turn_id":"2","agent_id":"a","tool_name":"spawn_agent","tool_use_id":"x","tool_input":{"message":"Map it"},"tool_response":"{\"agent_id\":\"b\"}"}`,
			`{"session_id":"c","hook_event_name":"SubagentStart","turn_id":"3","agent_id":"b","agent_type":"default"}`,
		}, "agent-2", "agent-1"},
	} {
		t.Run(name, func(t *testing.T) {
			l := lifecycle.New()
			at := time.Unix(1, 0)
			for _, hook := range tc.hooks {
				says, err := tc.read([]byte(hook))
				if err != nil {
					t.Fatal(err)
				}
				for _, o := range says {
					at = at.Add(time.Millisecond)
					o.At, o.Who.Window, o.Who.Process = at, "w1", observed.Process{PID: 1, Started: 1}
					if _, err := l.Observe(o); err != nil && !errors.Is(err, lifecycle.ErrLate) {
						t.Fatalf("%#v: %v", o, err)
					}
				}
			}
			inner, _ := l.Agent("agent-3")
			if inner.SpawnedBy != tc.by || inner.Execution.Inside.Execution.Agent != tc.inside || l.Details("agent-3").About != "Map it" {
				t.Errorf("got %+v, about %q", inner, l.Details("agent-3").About)
			}
		})
	}
}

// Hooks of an agent team, shaped after Claude Code's hooks reference and what
// its changelog says of 2.1.290. None was recorded, as a team needs a login.
const (
	teamPrompt      = `{"session_id":"c","prompt_id":"p1","hook_event_name":"UserPromptSubmit","prompt":"Start a team"}`
	teammatePre     = `{"session_id":"c","prompt_id":"p1","hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"tm","tool_input":{"name":"researcher","description":"Study the cache","prompt":"Look","subagent_type":"general-purpose"}}`
	teammateStart   = `{"session_id":"c","prompt_id":"p1","hook_event_name":"SubagentStart","agent_id":"a1f","agent_type":"general-purpose"}`
	teammateSpawned = `{"session_id":"c","prompt_id":"p1","hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"tm","tool_input":{"name":"researcher","description":"Study the cache","prompt":"Look","subagent_type":"general-purpose"},"tool_response":{"status":"teammate_spawned","agent_id":"a1f","teammate_id":"researcher@session-a1b2","name":"researcher"}}`
	teamStop        = `{"session_id":"c","prompt_id":"p1","hook_event_name":"Stop","last_assistant_message":"The team is at work.","background_tasks":[{"id":"t9k","type":"teammate","status":"running","description":"researcher"}],"session_crons":[]}`
	teammateIdle    = `{"session_id":"c","prompt_id":"p1","hook_event_name":"TeammateIdle","agent_id":"a1f","teammate_name":"researcher","team_name":"session-a1b2"}`
	teamGone        = `{"session_id":"c","prompt_id":"p2","hook_event_name":"Stop","last_assistant_message":"Done.","background_tasks":[],"session_crons":[]}`
)

// The list of what runs behind a lead that rests names a teammate by its task,
// which may not be the ID its hooks have, so it must not end the teammate.
func TestATeammateWorksOnWhenItsLeadRests(t *testing.T) {
	t.Parallel()
	claude, _ := HarnessNamed("claude")
	for name, hooks := range map[string][]string{
		"started before its call ends": {teamPrompt, teammatePre, teammateStart, teammateSpawned, teamStop},
		"started after its call ends":  {teamPrompt, teammatePre, teammateSpawned, teammateStart, teamStop},
	} {
		got := follows(t, claude, hooks...)
		if want := "idle turn 1, Study the cache working turn 1"; got[len(got)-1] != want {
			t.Errorf("%s: got\n%q\nwant at the end\n%q", name, got, want)
		}
	}
}

// A teammate takes one message after another. Each is a turn of work that ends
// when it goes idle, and a team that is gone leaves none at work.
func TestATeammateRestsBetweenMessages(t *testing.T) {
	t.Parallel()
	claude, _ := HarnessNamed("claude")
	wantFollows(t, claude, []string{teamPrompt, teammatePre, teammateStart, teammateSpawned, teamStop, teammateIdle, teammateStart},
		"working turn 1", "working turn 1, Study the cache working turn 1", "idle turn 1, Study the cache working turn 1",
		"idle turn 1, Study the cache exited turn 1", "idle turn 1, Study the cache working turn 1")
	got := follows(t, claude, teamPrompt, teammatePre, teammateStart, teammateSpawned, teamStop, teamGone)
	if want := "idle turn 1, Study the cache exited turn 1"; got[len(got)-1] != want {
		t.Errorf("a teammate outlives its team: got\n%q\nwant at the end\n%q", got, want)
	}
}

// Hooks of an MCP server's form, shaped after Claude Code's hooks reference.
const (
	formBase   = `{"session_id":"c1","prompt_id":"p1","tool_name":"mcp__crm__find","tool_use_id":"x","hook_event_name":`
	formAsked  = `{"session_id":"c1","prompt_id":"p1","hook_event_name":"Elicitation","mcp_server_name":"crm","message":"Which account?","mode":"form","requested_schema":{"type":"object","properties":{"account":{"type":"string"}}}}`
	formGiven  = `{"session_id":"c1","prompt_id":"p1","hook_event_name":"ElicitationResult","mcp_server_name":"crm","action":"accept","content":{"account":"acme"},"mode":"form"}`
	formRemind = formBase + `"Notification","notification_type":"elicitation_dialog","message":"Which account?"}`
	linkAsked  = `{"session_id":"c1","prompt_id":"p1","hook_event_name":"Elicitation","mcp_server_name":"crm","message":"Please authenticate","mode":"url","url":"https://auth.example.com/login","elicitation_id":"e1"}`
	linkGiven  = `{"session_id":"c1","prompt_id":"p1","hook_event_name":"ElicitationResult","mcp_server_name":"crm","action":"accept","mode":"url","elicitation_id":"e1"}`
)

// The form's own hooks come as it opens and as it is answered. The reminder is
// seconds late, and the call goes on long after the answer.
func TestAServersFormShowsFromWhenItOpensUntilItIsAnswered(t *testing.T) {
	t.Parallel()
	claude, _ := HarnessNamed("claude")
	for name, hooks := range map[string][]string{
		"a form":                  {formBase + `"UserPromptSubmit"}`, formBase + `"PreToolUse"}`, formAsked, formRemind, formGiven, formBase + `"PostToolUse"}`},
		"a form declined":         {formBase + `"UserPromptSubmit"}`, formBase + `"PreToolUse"}`, formAsked, strings.Replace(formGiven, "accept", "decline", 1)},
		"a link to open":          {formBase + `"UserPromptSubmit"}`, formBase + `"PreToolUse"}`, linkAsked, linkGiven, formBase + `"PostToolUse"}`},
		"answered by a hook":      {formBase + `"UserPromptSubmit"}`, formBase + `"PreToolUse"}`, formAsked, formBase + `"Notification","notification_type":"elicitation_response","message":"sent"}`},
		"a second form in a call": {formBase + `"UserPromptSubmit"}`, formBase + `"PreToolUse"}`, formAsked, formGiven, formAsked, formGiven},
	} {
		want := []string{"working turn 1", "input turn 1", "working turn 1"}
		if name == "a second form in a call" {
			want = append(want, "input turn 1", "working turn 1")
		}
		if got := follows(t, claude, hooks...); !slices.Equal(got, want) {
			t.Errorf("%s: got\n%q\nwant\n%q", name, got, want)
		}
	}
}

func TestAServersFormShowsWhatItAsks(t *testing.T) {
	t.Parallel()
	in, err := ParseClaudeInput([]byte(formAsked))
	if err != nil {
		t.Fatal(err)
	}
	got := ClaudeObservations(in)
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	if ask, ok := got[0].What.(observed.Asked); !ok || ask.Kind != agent.Input || ask.Text != "Which account?" {
		t.Errorf("got %+v", got[0].What)
	}
}

// Before 2.1.290 the result gave a teammate's address in its team, which no hook
// carries, and TeammateIdle did not say which teammate it was.
func TestAnOlderTeamSaysNothingThatCannotBePlaced(t *testing.T) {
	t.Parallel()
	claude, _ := HarnessNamed("claude")
	saysNothing(t, claude, `{"session_id":"c","hook_event_name":"TeammateIdle","teammate_name":"researcher","team_name":"session-a1b2"}`)
	in, err := ParseClaudeInput([]byte(strings.Replace(teammateSpawned, `"agent_id":"a1f"`, `"agent_id":"researcher@session-a1b2"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range ClaudeObservations(in) {
		if _, ok := o.What.(observed.ChildDescribed); ok {
			t.Errorf("it describes a child that no hook will name: %+v", o.What)
		}
	}
}
