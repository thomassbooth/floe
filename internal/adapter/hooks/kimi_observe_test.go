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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
	for _, event := range kimiEvents {
		if event == "SessionStart" || event == "SessionEnd" {
			continue // these are of the whole session
		}
		r, err := readKimi([]byte(`{"hook_event_name":"` + event + `","session_id":"s","turn_id":1,"tool_name":"Bash","tool_call_id":"c"}`))
		if err != nil || len(r.Observations) > 0 {
			t.Errorf("%s: %+v, %v", event, r.Observations, err)
		}
	}
}

// kimiHeard follows the hooks of one session, a second apart.
func kimiHeard(t *testing.T, inputs ...string) *lifecycle.Lifecycle {
	t.Helper()
	l := lifecycle.New()
	start := time.Now()
	for i, text := range inputs {
		r, err := readKimi([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range r.Observations {
			o.At = start.Add(time.Duration(i) * time.Second)
			o.Who.Process, o.Who.Window = observed.Process{PID: 1, Started: 1}, "w1"
			if _, err := l.Observe(o); err != nil && !errors.Is(err, lifecycle.ErrLate) {
				t.Fatalf("%s: %v", text, err)
			}
		}
	}
	return l
}

func TestAKimiThatAsksTwiceIsBlockedUntilBothAreAnswered(t *testing.T) {
	t.Parallel()
	hook := func(event, call string) string {
		return `{"hook_event_name":"` + event + `","session_id":"s","agent_id":"main","turn_id":0,"tool_name":"Bash","tool_call_id":"` + call + `"}`
	}
	inputs := []string{hook("TurnStarted", ""), hook("PreToolUse", "c1"), hook("PermissionRequest", "c1"), hook("PreToolUse", "c2"), hook("PermissionRequest", "c2"), hook("PermissionResult", "c1")}
	if got := shows(kimiHeard(t, inputs...)); got != "permission turn 1" {
		t.Errorf("with one answered: %s", got)
	}
	if got := shows(kimiHeard(t, append(inputs, hook("PermissionResult", "c2"))...)); got != "working turn 1" {
		t.Errorf("with both answered: %s", got)
	}
}

// The call of a question in the background ends at once, with the ID of a task
// that TaskStarted then tells of. Neither hook waits for the other.
func TestAQuestionThatKimiAsksInTheBackgroundShows(t *testing.T) {
	t.Parallel()
	const (
		turn  = `{"hook_event_name":"TurnStarted","session_id":"s","agent_id":"main","turn_id":0,"origin_kind":"user"}`
		call  = `{"hook_event_name":"PreToolUse","session_id":"s","agent_id":"main","tool_name":"AskUserQuestion","tool_call_id":"q1","tool_input":{"background":true,"questions":[{"question":"Which database?"},{"question":"Which port?"}]}}`
		ended = `{"hook_event_name":"PostToolUse","session_id":"s","agent_id":"main","tool_name":"AskUserQuestion","tool_call_id":"q1","tool_output":"task_id: task-7\nstatus: running\nnext_step: Continue your work"}`
		task  = `{"hook_event_name":"TaskStarted","session_id":"s","agent_id":"main","task_id":"task-7","kind":"question","description":"Which database? (+1 more)","status":"running","detached":true,"started_at":1}`
	)
	for name, inputs := range map[string][]string{
		"the task last":  {turn, call, ended, task},
		"the task first": {turn, call, task, ended},
	} {
		l := kimiHeard(t, inputs...)
		if got := shows(l); got != "input turn 1" {
			t.Errorf("%s: %s", name, got)
		}
		lead := l.Agents()[0]
		if asks := lead.Execution.Requests; len(asks) != 1 || asks[0].Text != "Which database? (+1 more)" {
			t.Errorf("%s: it asks %+v", name, asks)
		}
	}
	// No hook tells of the answer, so the screen has to.
	l := kimiHeard(t, turn, call, ended, task)
	gone := observed.Observation{Who: observed.Origin{Harness: "kimi", Window: "w1"}, At: time.Now().Add(time.Minute), What: observed.NobodyWaits{}}
	if _, err := l.Observe(gone); err != nil || shows(l) != "working turn 1" {
		t.Errorf("once its dialog is gone: %s, %v", shows(l), err)
	}
	// A command or a subagent in the background is a task as well.
	for _, kind := range []string{"process", "agent"} {
		l := kimiHeard(t, turn, strings.NewReplacer(`"question"`, `"`+kind+`"`).Replace(task))
		if got := shows(l); got != "working turn 1" {
			t.Errorf("a task that is a %s: %s", kind, got)
		}
	}
}

// AgentSwarm starts its subagents as there is room for them, and names each in
// a TaskStarted whose task has the ID of the subagent.
func TestTheSubagentsOfKimisSwarmHaveNames(t *testing.T) {
	t.Parallel()
	member := func(id, description string) string {
		return `{"hook_event_name":"TaskStarted","session_id":"s","agent_id":"main","task_id":"` + id + `","kind":"agent","description":"` + description + `","status":"running","detached":false,"started_at":1}`
	}
	began := func(id string) string {
		return `{"hook_event_name":"TurnStarted","session_id":"s","agent_id":"` + id + `","turn_id":0,"origin_kind":"system_trigger","origin_name":"subagent"}`
	}
	l := kimiHeard(t,
		`{"hook_event_name":"TurnStarted","session_id":"s","agent_id":"main","turn_id":0,"origin_kind":"user"}`,
		`{"hook_event_name":"PreToolUse","session_id":"s","agent_id":"main","tool_name":"AgentSwarm","tool_call_id":"w1","tool_input":{"description":"Review the packages","subagent_type":"explore","prompt_template":"Review {{item}}","items":["a","b"],"resume_agent_ids":{"agent-0":"Go on"}}}`,
		began("agent-0"), member("agent-0", "Review the packages #1 (resume)"),
		member("agent-1", "Review the packages #2 (explore)"), began("agent-1"),
		began("agent-2"), member("agent-2", "Review the packages #3 (explore)"),
	)
	want := "working turn 1, Review the packages #1 working turn 1, Review the packages #2 working turn 1, Review the packages #3 working turn 1"
	if got := shows(l); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	var kinds []string
	for _, a := range l.Agents()[1:] {
		kinds = append(kinds, l.Details(a.ID).Kind)
	}
	if !slices.Equal(kinds, []string{"", "explore", "explore"}) {
		t.Errorf("their kinds are %q", kinds)
	}
}
