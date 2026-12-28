package hooks

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/observed"
)

func TestWhatCodexSaysShowsWhatItDoes(t *testing.T) {
	t.Parallel()
	for name, want := range map[string][]string{
		"permission-given-refused-then-interrupted": {
			"SessionStart: idle turn 0",
			"UserPromptSubmit: working turn 1",
			"Stop: idle turn 1",
			"UserPromptSubmit: working turn 2",
			"PermissionRequest: permission turn 2",
			"PostToolUse: working turn 2",
			"Stop: idle turn 2",
			"UserPromptSubmit: working turn 3",
			"PermissionRequest: permission turn 3",
			"Interrupt: idle turn 3",
			"UserPromptSubmit: working turn 4",
			"Interrupt: idle turn 4",
		},
		"subagents-finish-ask-and-close": {
			"SessionStart: idle turn 0",
			"UserPromptSubmit: working turn 1",
			"SubagentStart: working turn 1, run: sleep 4 working turn 1",
			"Stop: idle turn 1, run: sleep 4 working turn 1",
			"SubagentStop: idle turn 1, run: sleep 4 exited turn 1",
			"UserPromptSubmit: working turn 2, run: sleep 4 exited turn 1",
			"SubagentStart: working turn 2, run: sleep 4 exited turn 1, run: touch kid.txt working turn 1",
			"Stop: idle turn 2, run: sleep 4 exited turn 1, run: touch kid.txt working turn 1",
			"PermissionRequest: idle turn 2, run: sleep 4 exited turn 1, run: touch kid.txt permission turn 1",
			"PostToolUse: idle turn 2, run: sleep 4 exited turn 1, run: touch kid.txt working turn 1",
			"SubagentStop: idle turn 2, run: sleep 4 exited turn 1, run: touch kid.txt exited turn 1",
			"UserPromptSubmit: working turn 3, run: sleep 4 exited turn 1, run: touch kid.txt exited turn 1",
			"SubagentStart: working turn 3, run: sleep 4 exited turn 1, run: touch kid.txt exited turn 1, run: sleep 30 working turn 1",
			"Stop: idle turn 3, run: sleep 4 exited turn 1, run: touch kid.txt exited turn 1, run: sleep 30 working turn 1",
			"UserPromptSubmit: working turn 4, run: sleep 4 exited turn 1, run: touch kid.txt exited turn 1, run: sleep 30 working turn 1",
			"PostToolUse: working turn 4, run: sleep 4 exited turn 1, run: touch kid.txt exited turn 1, run: sleep 30 exited turn 1",
			"Stop: idle turn 4, run: sleep 4 exited turn 1, run: touch kid.txt exited turn 1, run: sleep 30 exited turn 1",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := replayFrom(t, "codex-0.180.0", name, func(data []byte) (string, []observed.Observation, error) {
				in, err := ParseCodexInput(data)
				return in.Event, CodexObservations(in), err
			})
			if !slices.Equal(got, want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// Shaped as Codex's source has them: no version with these was run.
func TestWhatCodexSaysBySource(t *testing.T) {
	t.Parallel()
	lead := observed.Origin{Harness: "codex", Conversation: "s1"}
	kid := func(id string) observed.Origin {
		return observed.Origin{Harness: "codex", Conversation: "s1", Child: id}
	}
	for _, tc := range []struct {
		name, in string
		want     []observed.Observation
	}{
		{
			"a task with a name and a role of the second version",
			`{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"spawn_agent","tool_use_id":"c1","tool_input":{"message":"","task_name":"survey_tests","agent_type":" explorer "}}`,
			[]observed.Observation{
				{Who: lead, What: observed.ToolBegan{Call: "c1", Tool: "spawn_agent", Mark: "*"}},
				{Who: lead, What: observed.ChildAnnounced{Details: observed.Details{Call: "c1", Kind: "explorer", About: "survey_tests", Background: true}}},
			},
		},
		{
			"what it is to do comes before its name",
			`{"session_id":"s1","hook_event_name":"PreToolUse","tool_name":"spawn_agent","tool_use_id":"c1","tool_input":{"message":"Survey the tests\nAll of them","task_name":"survey_tests"}}`,
			[]observed.Observation{
				{Who: lead, What: observed.ToolBegan{Call: "c1", Tool: "spawn_agent", Mark: "*"}},
				{Who: lead, What: observed.ChildAnnounced{Details: observed.Details{Call: "c1", About: "Survey the tests", Background: true}}},
			},
		},
		{
			"waited for, some failed or are gone",
			`{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"multi_agent_v1wait_agent","tool_use_id":"c2","tool_input":{"targets":["k1","k2","k3","k4","k5"]},"tool_response":"{\"status\":{\"k1\":{\"errored\":\"no\"},\"k2\":\"shutdown\",\"k3\":\"not_found\",\"k4\":{\"completed\":\"done\"},\"k6\":\"shutdown\"},\"timed_out\":false}"}`,
			[]observed.Observation{
				{Who: kid("k1"), What: observed.Ended{Reason: agent.Crashed}},
				{Who: kid("k2"), What: observed.Ended{Reason: agent.Stopped}},
				{Who: kid("k3"), What: observed.Ended{Reason: agent.ExitUnknown}},
				{Who: lead, What: observed.ToolEnded{Call: "c2"}},
			},
		},
		{
			"the only one waited for, under another name",
			`{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"multi_agent_v1wait_agent","tool_use_id":"c2","tool_input":{"targets":["k1"]},"tool_response":"{\"status\":{\"/root/survey\":{\"errored\":\"no\"}},\"timed_out\":false}"}`,
			[]observed.Observation{
				{Who: kid("k1"), What: observed.Ended{Reason: agent.Crashed}},
				{Who: lead, What: observed.ToolEnded{Call: "c2"}},
			},
		},
		{
			"none ended in time",
			`{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"multi_agent_v1wait_agent","tool_use_id":"c2","tool_input":{"targets":["k1"]},"tool_response":"{\"status\":{},\"timed_out\":true}"}`,
			[]observed.Observation{{Who: lead, What: observed.ToolEnded{Call: "c2"}}},
		},
		{
			"the second version's, which names no agent",
			`{"session_id":"s1","hook_event_name":"PostToolUse","tool_name":"wait_agent","tool_use_id":"c2","tool_input":{"timeout_ms":1000},"tool_response":"{\"message\":\"Wait timed out.\",\"timed_out\":true}"}`,
			[]observed.Observation{{Who: lead, What: observed.ToolEnded{Call: "c2"}}},
		},
		{
			"a request to the model failed, and may be made again",
			`{"session_id":"s1","turn_id":"t1","hook_event_name":"PostModelRequest","kind":"sampling","request_id":"r1","attempt_number":1,"status":"failed","error":"stream disconnected before completion: reset","token_usage":null,"response_id":null}`,
			[]observed.Observation{{Who: lead, Turn: "t1", What: observed.PromptTaken{EndUnsaid: true}}},
		},
		{
			"one that was answered",
			`{"session_id":"s1","turn_id":"t1","hook_event_name":"PostModelRequest","kind":"sampling","request_id":"r1","attempt_number":1,"status":"completed","error":null,"token_usage":null,"response_id":"resp_1"}`,
			nil,
		},
		{
			"one that an interrupt cut short",
			`{"session_id":"s1","turn_id":"t1","hook_event_name":"PostModelRequest","kind":"sampling","request_id":"r1","attempt_number":1,"status":"cancelled","error":null,"token_usage":null,"response_id":null}`,
			nil,
		},
		{
			"a subagent's, whose end is not for the window's screen to tell",
			`{"session_id":"s1","turn_id":"k-t1","agent_id":"k1","agent_type":"default","hook_event_name":"PostModelRequest","kind":"sampling","request_id":"r1","attempt_number":1,"status":"failed","error":"no","token_usage":null,"response_id":null}`,
			nil,
		},
		{
			"one to make room behind the turn's back",
			`{"session_id":"s1","turn_id":"t1","hook_event_name":"PostModelRequest","kind":"background_compaction","request_id":"r1","attempt_number":1,"status":"failed","error":"no","token_usage":null,"response_id":null}`,
			nil,
		},
		{
			"permission that only its reviewer can give",
			`{"session_id":"s1","turn_id":"t1","hook_event_name":"PermissionRequest","permission_mode":"bypassPermissions","tool_name":"Bash","tool_input":{"command":"make"}}`,
			nil,
		},
	} {
		in, err := ParseCodexInput([]byte(tc.in))
		if err != nil {
			t.Fatal(err)
		}
		got := CodexObservations(in)
		for i := range got {
			if began, ok := got[i].What.(observed.ToolBegan); ok {
				began.Mark = "*"
				got[i].What = began
			}
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got\n%+v\nwant\n%+v", tc.name, got, tc.want)
		}
	}
}
