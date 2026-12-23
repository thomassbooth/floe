package hooks

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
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

func TestClaudeReport(t *testing.T) {
	task := func(r domain.TaskReport) domain.ReportAgent { return domain.ReportAgent{Task: &r} }
	for _, tc := range []struct {
		name string
		in   string
		want []domain.ReportAgent
	}{
		{"prompt", capturedPrompt, []domain.ReportAgent{{State: domain.AgentWorking}}},
		{"start", `{"hook_event_name":"SessionStart","source":"startup"}`, []domain.ReportAgent{{State: domain.AgentIdle, NewConversation: true}}},
		{"clear", `{"hook_event_name":"SessionStart","source":"clear"}`, []domain.ReportAgent{{State: domain.AgentIdle, NewConversation: true, Replaces: true}}},
		{"compact", `{"hook_event_name":"SessionStart","source":"compact"}`, []domain.ReportAgent{{State: domain.AgentIdle}}},
		{"starting a subagent", capturedAgentPre, []domain.ReportAgent{
			{State: domain.AgentWorking},
			task(domain.TaskReport{Kind: "Explore", Description: "List text files", State: domain.AgentWorking}),
		}},
		{"older Task tool", `{"hook_event_name":"PreToolUse","tool_name":"Task","tool_input":{"description":"Plan it","subagent_type":"Plan"}}`, []domain.ReportAgent{
			{State: domain.AgentWorking},
			task(domain.TaskReport{Kind: "Plan", Description: "Plan it", State: domain.AgentWorking}),
		}},
		{"subagent tool call", capturedSubPre, []domain.ReportAgent{
			task(domain.TaskReport{ID: "af7b4a53b10b76638", Kind: "Explore", State: domain.AgentWorking}),
		}},
		{"subagent tool done", capturedSubPost, []domain.ReportAgent{
			task(domain.TaskReport{ID: "a2687dbe6f4c9c86c", Kind: "Explore", State: domain.AgentWorking, Trailing: true}),
		}},
		{"subagent stops", capturedSubStop, []domain.ReportAgent{
			task(domain.TaskReport{ID: "af7b4a53b10b76638", Kind: "Explore", State: domain.AgentIdle}),
		}},
		{"subagent asks", subagentAsks, []domain.ReportAgent{
			task(domain.TaskReport{ID: "bg1", Kind: "general-purpose", State: domain.AgentBlocked, Message: "Claude needs your permission to use Bash"}),
		}},
		{"foreground subagent returns", capturedAgentEnd, []domain.ReportAgent{
			task(domain.TaskReport{ID: "af7b4a53b10b76638", Kind: "Explore", Description: "List text files", State: domain.AgentIdle}),
		}},
		{"background subagent launched", backgroundLaunched, []domain.ReportAgent{
			task(domain.TaskReport{ID: "bg1", Kind: "general-purpose", Description: "Survey the tests", State: domain.AgentWorking, Background: true, Trailing: true}),
		}},
		{"stop", capturedStop, []domain.ReportAgent{
			{State: domain.AgentIdle, Settled: true},
		}},
		{"stop with a subagent in the background", backgroundStop, []domain.ReportAgent{{
			State: domain.AgentIdle, Settled: true,
			Running: []domain.TaskReport{{ID: "bg1", Kind: "general-purpose", Description: "Survey the tests", State: domain.AgentWorking, Background: true}},
		}}},
		{"stop from an older version", `{"hook_event_name":"Stop"}`, []domain.ReportAgent{{State: domain.AgentIdle}}},
		{"agent result without an ID", `{"hook_event_name":"PostToolUse","tool_name":"Task","tool_response":"done"}`, []domain.ReportAgent{{State: domain.AgentWorking}}},
		{"stopping a subagent", stoppedSubagent, []domain.ReportAgent{
			{State: domain.AgentWorking}, task(domain.TaskReport{ID: "bg1", State: domain.AgentIdle}),
		}},
		{"stopping a command", stoppedCommand, []domain.ReportAgent{{State: domain.AgentWorking}}},
		{"main tool done keeps it working", `{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"ls"}}`, []domain.ReportAgent{{State: domain.AgentWorking}}},
		{"odd tool input", `{"hook_event_name":"PreToolUse","tool_name":"Read","tool_input":{"file_path":7}}`, []domain.ReportAgent{{State: domain.AgentWorking}}},
		{"blocked", `{"hook_event_name":"Notification","notification_type":"permission_prompt","message":"Allow?"}`, []domain.ReportAgent{{State: domain.AgentBlocked, Message: "Allow?"}}},
		{"subagent idle notice", `{"hook_event_name":"Notification","agent_id":"x","notification_type":"idle_prompt"}`, nil},
		{"subagent stop from an older version", `{"hook_event_name":"SubagentStop"}`, nil},
		{"auth", `{"hook_event_name":"Notification","notification_type":"auth_success"}`, nil},
	} {
		in, err := ParseClaudeInput([]byte(tc.in))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		got, ok := ClaudeReport(in)
		if ok != (tc.want != nil) || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v %s; want %s", tc.name, ok, show(got), show(tc.want))
		}
	}
}

// show prints reports with what their tasks say, not where they are.
func show(rs []domain.ReportAgent) string {
	var b strings.Builder
	for _, r := range rs {
		t := r.Task
		r.Task = nil
		fmt.Fprintf(&b, "%+v", r)
		if t != nil {
			fmt.Fprintf(&b, " task %+v", *t)
		}
		b.WriteString("; ")
	}
	return b.String()
}

func TestInstallsWithoutSubagentStopAreOutOfDate(t *testing.T) {
	installed, err := AddClaude(nil, newest)
	if err != nil {
		t.Fatal(err)
	}
	// Hooks installed by a floe from before it listened for SubagentStop.
	root, hooks, err := parseSettings(installed)
	if err != nil {
		t.Fatal(err)
	}
	hooks.remove("SubagentStop")
	older := root.encode()

	st, err := ClaudeStatus(older, newest)
	if err != nil || st.Current() || st.None() || !reflect.DeepEqual(st.Missing, []string{"SubagentStop"}) {
		t.Fatalf("status = %+v, %v; want only SubagentStop missing", st, err)
	}
	updated, err := AddClaude(older, newest)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := ClaudeStatus(updated, newest); !st.Current() {
		t.Fatalf("after an update: %+v", st)
	}
	if _, n, _ := RemoveClaude(updated); n != len(claudeEvents) {
		t.Fatalf("the update left %d hooks, want one per event: %d", n, len(claudeEvents))
	}
}

// SubagentStart runs beside the hook that tells the subagent's ID and what it
// was asked to do, so the two arrive in either order.
func TestAStartedSubagentIsListedOnceUnderWhatItWasAskedToDo(t *testing.T) {
	const (
		preA   = `{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"ta","tool_input":{"description":"Map the auth flow"}}`
		preB   = `{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"tb","tool_input":{"description":"Read the notes"}}`
		startA = `{"hook_event_name":"SubagentStart","agent_id":"a","agent_type":"general-purpose"}`
		startB = `{"hook_event_name":"SubagentStart","agent_id":"b","agent_type":"general-purpose"}`
		postA  = `{"hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"ta","tool_input":{"description":"Map the auth flow"},"tool_response":{"status":"async_launched","agentId":"a"}}`
		postB  = `{"hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"tb","tool_input":{"description":"Read the notes"},"tool_response":{"status":"async_launched","agentId":"b"}}`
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
			var tasks []domain.Task
			for _, hook := range order {
				if kind != "" {
					hook = typed(hook)
				}
				in, err := ParseClaudeInput([]byte(hook))
				if err != nil {
					t.Fatal(err)
				}
				reports, _ := ClaudeReport(in)
				for _, r := range reports {
					if r.Task != nil {
						tasks = domain.UpdateTasks(tasks, *r.Task, time.Unix(0, 0))
					}
				}
			}
			got := make(map[string]string)
			for _, task := range tasks {
				got[task.ID] = task.Description
			}
			if want := map[string]string{"a": "Map the auth flow", "b": "Read the notes"}; len(tasks) != 2 || !reflect.DeepEqual(got, want) {
				t.Errorf("%s, of kind %q: got %+v", name, kind, tasks)
			}
		}
	}
}
