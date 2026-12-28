package hooks

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/observed"
)

func TestWhatMastraCodeSaysShowsWhatItDoes(t *testing.T) {
	t.Parallel()
	for name, want := range map[string][]string{
		"asks-fails-and-stops": {
			"AgentStart: working turn 1",
			"PermissionRequest: permission turn 1",
			"PermissionResult: working turn 1",
			"PermissionRequest: permission turn 1",
			"PermissionResult: working turn 1",
			"AgentEnd: idle turn 1",
			"AgentStart: working turn 2",
			"PermissionRequest: input turn 2",
			"PermissionResult: working turn 2",
			"PermissionRequest: input turn 2",
			"PermissionResult: working turn 2",
			"PermissionRequest: permission turn 2",
			"PermissionResult: idle turn 2",
			"AgentStart: working turn 3",
			"AgentEnd: idle turn 3",
			"AgentStart: working turn 4",
			"AgentEnd: failed turn 4",
			"AgentStart: working turn 5",
			"Interrupt: idle turn 5",
			"AgentStart: working turn 6",
			"PermissionRequest: input turn 6",
			"Interrupt: idle turn 6",
			"AgentStart: working turn 7",
			"PermissionRequest: input turn 7",
			"PermissionResult: idle turn 7",
			"AgentStart: working turn 8",
			"SessionStart: idle turn 8",
			"AgentStart: working turn 9",
		},
		"subagents": {
			"AgentStart: working turn 1",
			"SubagentStart: working turn 1, Read the docs working turn 1",
			"SubagentStart: working turn 1, Read the docs working turn 1, Survey the tests working turn 1",
			"SubagentEnd: working turn 1, Read the docs working turn 1, Survey the tests exited turn 1",
			"SubagentEnd: working turn 1, Read the docs exited turn 1, Survey the tests exited turn 1",
			"AgentEnd: idle turn 1, Read the docs exited turn 1, Survey the tests exited turn 1",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := replayFrom(t, "mastracode-0.52.3", name, func(data []byte) (string, []observed.Observation, error) {
				in, err := ParseMastraInput(data)
				return in.Event, MastraObservations(in), err
			})
			if !slices.Equal(got, want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// Its calls have no IDs but its requests do, so the end of a call does not
// answer what is asked about another.
func TestAMastraCodeCallThatEndsLeavesWhatAnotherAsks(t *testing.T) {
	t.Parallel()
	l := lifecycle.New()
	for i, step := range []struct{ hook, want string }{
		{`"AgentStart"`, "working turn 1"},
		{`"PreToolUse","tool_name":"execute_command","tool_input":{"command":"ls"}`, "working turn 1"},
		{`"PreToolUse","tool_name":"execute_command","tool_input":{"command":"make"}`, "working turn 1"},
		{`"PermissionRequest","permission_kind":"tool_approval","tool_call_id":"c2","tool_name":"execute_command"`, "permission turn 1"},
		{`"PostToolUse","tool_name":"execute_command","tool_input":{"command":"ls"}`, "permission turn 1"},
		{`"PermissionResult","permission_kind":"tool_approval","tool_call_id":"c2","tool_name":"execute_command","decision":"approved"`, "working turn 1"},
	} {
		in, err := ParseMastraInput([]byte(`{"session_id":"s","run_id":"r","hook_event_name":` + step.hook + `}`))
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range MastraObservations(in) {
			o.At = time.Unix(int64(i), 0)
			o.Who.Process, o.Who.Window = observed.Process{PID: 1, Started: 1}, "w1"
			if _, err := l.Observe(o); err != nil {
				t.Fatalf("%s: %v", step.hook, err)
			}
		}
		if got := shows(l); got != step.want {
			t.Fatalf("%s: shows %q, want %q", step.hook, got, step.want)
		}
	}
}

// Such as one before 0.28.0, which never says that a turn starts: floe would
// take it to rest for good.
func TestAMastraCodeThatDoesNotSayItAllIsLeftToItsScreen(t *testing.T) {
	t.Parallel()
	for _, event := range mastraEvents {
		r, err := readMastra([]byte(`{"hook_event_name":"` + event + `","session_id":"s","tool_name":"x"}`))
		if err != nil || len(r.Observations) > 0 {
			t.Errorf("%s: %+v, %v", event, r.Observations, err)
		}
	}
}
