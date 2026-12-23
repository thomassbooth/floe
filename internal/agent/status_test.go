package agent

import (
	"slices"
	"testing"
)

func TestStatusShowsWhatMattersMost(t *testing.T) {
	live := Execution{ID: exec("a", 1)}
	with := func(change func(*Execution)) Execution {
		e := live
		change(&e)
		return e
	}
	in, perm, some := Request{ID: "i", Kind: Input}, Request{ID: "p", Kind: Permission}, Request{ID: "s", Kind: KindUnknown}
	for name, c := range map[string]struct {
		e    Execution
		want Status
	}{
		"never ran":           {Execution{}, StatusExited},
		"no turn yet":         {live, StatusIdle},
		"exited while asking": {with(func(e *Execution) { e.Exit, e.Requests = Crashed, []Request{perm} }), StatusExited},
		"asks for both":       {with(func(e *Execution) { e.Requests = []Request{in, perm} }), StatusNeedsPermission},
		"asks who knows what": {with(func(e *Execution) { e.Requests, e.Turn.State = []Request{some}, Active }), StatusNeedsSomeone},
		"asks more than that": {with(func(e *Execution) { e.Requests = []Request{some, in} }), StatusNeedsInput},
		"asks in a turn":      {with(func(e *Execution) { e.Requests, e.Turn.State = []Request{in}, Active }), StatusNeedsInput},
		"active":              {with(func(e *Execution) { e.Turn.State = Active }), StatusWorking},
		"completed":           {with(func(e *Execution) { e.Turn.State = Completed }), StatusIdle},
		"failed":              {with(func(e *Execution) { e.Turn.State = Failed }), StatusFailed},
		"interrupted":         {with(func(e *Execution) { e.Turn.State = Interrupted }), StatusIdle},
		"over somehow":        {with(func(e *Execution) { e.Turn.State = EndUnknown }), StatusIdle},
	} {
		if got := (Agent{ID: "a", Execution: c.e}).Status(); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestATeamIsWhatRunsInsideItsLead(t *testing.T) {
	alone := start("alone")
	alone.SpawnedBy = "a"
	stranger := child("stranger", "a", 0)
	stranger.SpawnedBy = "alone"

	for name, c := range map[string]struct {
		evs  []Event
		want TeamState
	}{
		"no one works":                 {nil, TeamAtRest},
		"the lead works":               {[]Event{TurnStarted{turn("a", 1, 1)}}, TeamWorking},
		"a member works":               {[]Event{child("c", "a", 0), TurnStarted{turn("c", 1, 1)}}, TeamWorking},
		"a member's member works":      {[]Event{child("c", "a", 0), child("d", "c", 0), TurnStarted{turn("d", 1, 1)}}, TeamWorking},
		"a member failed":              {[]Event{child("c", "a", 0), TurnStarted{turn("c", 1, 1)}, TurnFailed{Turn: turn("c", 1, 1)}}, TeamAtRest},
		"a member exited at work":      {[]Event{child("c", "a", 0), TurnStarted{turn("c", 1, 1)}, exit("c", 1, Crashed)}, TeamAtRest},
		"a child on its own works":     {[]Event{alone, TurnStarted{turn("alone", 1, 1)}}, TeamAtRest},
		"another's child works inside": {[]Event{alone, stranger, TurnStarted{turn("stranger", 1, 1)}}, TeamWorking},
		"the lead exited":              {[]Event{alone, TurnStarted{turn("alone", 1, 1)}, exit("a", 1, Finished)}, TeamExited},
	} {
		r := given(t, append([]Event{start("a")}, c.evs...)...)
		if got := r.TeamStatus("a"); got.State != c.want || len(got.Needs) > 0 {
			t.Errorf("%s: %+v, want %v", name, got, c.want)
		}
	}
	if got := NewRoster().TeamStatus("nobody").State; got != TeamExited {
		t.Errorf("unknown lead: %v, want exited", got)
	}
}

func TestAWaitingTeamSaysWhoAsksForWhat(t *testing.T) {
	r := given(t, start("a"), TurnStarted{turn("a", 1, 1)}, child("c", "a", 1), TurnStarted{turn("c", 1, 1)},
		permission("c", 1, "q"), InputRequested{Execution: exec("a", 1), Request: "i", Text: "Which one?"})
	got := r.TeamStatus("a")
	want := []Need{
		{Agent: "a", Request: Request{ID: "i", Kind: Input, Text: "Which one?"}},
		{Agent: "c", Request: Request{ID: "q", Kind: Permission, Text: "Allow it?", Turn: 1}},
	}
	if got.State != TeamWaiting || !slices.Equal(got.Needs, want) {
		t.Errorf("got %+v, want waiting for %+v", got, want)
	}
	if got := get(t, r, "c").Status(); got != StatusNeedsPermission {
		t.Errorf("the member itself: %v, want needs permission", got)
	}
}
