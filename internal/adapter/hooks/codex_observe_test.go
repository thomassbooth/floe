package hooks

import (
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/lifecycle"
)

func TestWhatCodexSaysShowsWhatItDoes(t *testing.T) {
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
			got := replayFrom(t, "codex-0.180.0", name, func(data []byte) (string, []lifecycle.Observation, error) {
				in, err := ParseCodexInput(data)
				return in.Event, CodexObservations(in), err
			})
			if !slices.Equal(got, want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}
