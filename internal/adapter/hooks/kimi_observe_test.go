package hooks

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/observed"
)

func TestWhatKimiSaysShowsWhatItDoes(t *testing.T) {
	for name, want := range map[string][]string{
		"asks-fails-and-stops": {
			"TurnStarted: working turn 1",
			"PermissionRequest: permission turn 1",
			"PermissionResult: working turn 1",
			"Stop: idle turn 1",
			"TurnStarted: working turn 2",
			"PermissionRequest: permission turn 2",
			"PermissionResult: working turn 2",
			"PreToolUse: input turn 2",
			"PostToolUse: working turn 2",
			"Stop: idle turn 2",
			"TurnStarted: working turn 3",
			"StopFailure: failed turn 3",
			"TurnStarted: working turn 4",
			"PermissionRequest: permission turn 4",
			"Interrupt: idle turn 4",
			"TurnStarted: working turn 5",
			"SessionEnd: idle turn 5",
			"TurnStarted: working turn 6",
		},
		"subagents": {
			"TurnStarted: working turn 1",
			"TurnStarted: working turn 1, Read the docs working turn 1",
			"PermissionRequest: working turn 1, Read the docs permission turn 1",
			"PermissionResult: working turn 1, Read the docs working turn 1",
			"Stop: working turn 1, Read the docs exited turn 1",
			"TurnStarted: working turn 1, Read the docs exited turn 1, Survey the tests working turn 1",
			"Stop: idle turn 1, Read the docs exited turn 1, Survey the tests working turn 1",
			"Stop: idle turn 1, Read the docs exited turn 1, Survey the tests exited turn 1",
			"TurnStarted: working turn 2, Read the docs exited turn 1, Survey the tests exited turn 1",
			"Stop: idle turn 2, Read the docs exited turn 1, Survey the tests exited turn 1",
			"TurnStarted: working turn 3, Read the docs exited turn 1, Survey the tests exited turn 1",
			"PreToolUse: working turn 3, Read more exited turn 1, Survey the tests exited turn 1",
			"TurnStarted: working turn 3, Read more working turn 1, Survey the tests exited turn 1",
			"StopFailure: working turn 3, Read more exited turn 1, Survey the tests exited turn 1",
			"Stop: idle turn 3, Read more exited turn 1, Survey the tests exited turn 1",
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := replayFrom(t, "kimi-2.11.0", name, func(data []byte) (string, []observed.Observation, error) {
				in, err := ParseKimiInput(data)
				return in.Event, KimiObservations(in), err
			})
			if !slices.Equal(got, want) {
				t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
		})
	}
}

// Kimi Code does not wait for the hook of TurnStarted.
func TestATurnOfKimiCanBeHeardOfAfterItsFirstCall(t *testing.T) {
	l := lifecycle.New()
	start := time.Now()
	for i, in := range []struct {
		after time.Duration
		text  string
	}{
		{2, `{"hook_event_name":"PreToolUse","session_id":"s","agent_id":"main","tool_name":"Bash","tool_call_id":"c"}`},
		{1, `{"hook_event_name":"TurnStarted","session_id":"s","agent_id":"main","turn_id":7}`},
		{3, `{"hook_event_name":"PostToolUse","session_id":"s","agent_id":"main","tool_name":"Bash","tool_call_id":"c"}`},
		{4, `{"hook_event_name":"Stop","session_id":"s","agent_id":"main","turn_id":7}`},
	} {
		r, err := readKimi([]byte(in.text))
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range r.Observations {
			o.At = start.Add(in.after * time.Second)
			o.Who.Process, o.Who.Window = observed.Process{PID: 1, Started: 1}, "w1"
			if _, err := l.Observe(o); err != nil && !errors.Is(err, lifecycle.ErrLate) {
				t.Fatal(err)
			}
		}
		if want := "working turn 1"; (i == 1 || i == 2) && shows(l) != want {
			t.Errorf("after %d: %s", i, shows(l))
		}
	}
	if shows(l) != "idle turn 1" {
		t.Errorf("at the end: %s", shows(l))
	}
}

func TestAKimiThatDoesNotSayWhichAgentIsNotGuessedAt(t *testing.T) {
	for _, event := range kimiEvents {
		if event == "SessionEnd" {
			continue
		}
		r, err := readKimi([]byte(`{"hook_event_name":"` + event + `","session_id":"s","turn_id":1,"tool_name":"Bash","tool_call_id":"c"}`))
		if err != nil || len(r.Observations) > 0 {
			t.Errorf("%s: %+v, %v", event, r.Observations, err)
		}
	}
}
