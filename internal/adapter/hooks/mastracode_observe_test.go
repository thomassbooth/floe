package hooks

import (
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/lifecycle"
)

func TestWhatMastraCodeSaysShowsWhatItDoes(t *testing.T) {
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
			got := replayFrom(t, "mastracode-0.52.3", name, func(data []byte) (string, []lifecycle.Observation, error) {
				in, err := ParseMastraInput(data)
				return in.Event, MastraObservations(in), err
			})
			if !slices.Equal(got, want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// Such as one before 0.28.0, which never says that a turn starts: floe would
// take it to rest for good.
func TestAMastraCodeThatDoesNotSayItAllIsLeftToItsScreen(t *testing.T) {
	for _, event := range mastraEvents {
		r, err := readMastra([]byte(`{"hook_event_name":"` + event + `","session_id":"s","tool_name":"x"}`))
		if err != nil || len(r.Observations) > 0 {
			t.Errorf("%s: %+v, %v", event, r.Observations, err)
		}
	}
}
