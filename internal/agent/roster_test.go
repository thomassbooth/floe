package agent

import (
	"cmp"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"
)

func exec(id ID, n int) ExecutionID       { return ExecutionID{Agent: id, Number: n} }
func turn(id ID, execution, n int) TurnID { return TurnID{Execution: exec(id, execution), Number: n} }
func start(id ID) AgentStarted            { return AgentStarted{Execution: exec(id, 1), Name: string(id)} }
func exit(id ID, n int, r ExitReason) Event {
	return ExecutionExited{Execution: exec(id, n), Reason: r}
}
func permission(id ID, turn int, q RequestID) Event {
	return PermissionRequested{Execution: exec(id, 1), Turn: turn, Request: q, Text: "Allow it?"}
}

// child is spawned by, and runs inside, the first execution of parent, in the
// given turn or, with 0, in the background.
func child(id, parent ID, turn int) AgentStarted {
	ev := start(id)
	ev.SpawnedBy, ev.Inside = parent, Place{Execution: exec(parent, 1), Turn: turn}
	return ev
}

func given(t *testing.T, evs ...Event) *Roster {
	t.Helper()
	r := NewRoster()
	for _, ev := range evs {
		apply(t, r, ev)
	}
	return r
}

func apply(t *testing.T, r *Roster, ev Event) []Event {
	t.Helper()
	happened, err := r.Apply(ev)
	if err != nil {
		t.Fatal(err)
	}
	if len(happened) == 0 {
		t.Fatalf("%#v changed nothing", ev)
	}
	return happened
}

func refuses(t *testing.T, r *Roster, ev Event, want error) {
	t.Helper()
	before := dump(r)
	if happened, err := r.Apply(ev); !errors.Is(err, want) || happened != nil {
		t.Errorf("%#v: got %v, %v; want %v", ev, happened, err, want)
	}
	if after := dump(r); !reflect.DeepEqual(before, after) {
		t.Errorf("%#v was refused but changed\n%+v\nto\n%+v", ev, before, after)
	}
}

func ignores(t *testing.T, r *Roster, ev Event) {
	t.Helper()
	before := dump(r)
	if happened, err := r.Apply(ev); err != nil || happened != nil {
		t.Errorf("repeated %#v: got %v, %v", ev, happened, err)
	}
	if after := dump(r); !reflect.DeepEqual(before, after) {
		t.Errorf("repeated %#v changed\n%+v\nto\n%+v", ev, before, after)
	}
}

func dump(r *Roster) map[ID]Agent {
	out := make(map[ID]Agent)
	for id := range r.agents {
		out[id], _ = r.Agent(id)
	}
	return out
}

func get(t *testing.T, r *Roster, id ID) Agent {
	t.Helper()
	a, ok := r.Agent(id)
	if !ok {
		t.Fatalf("no agent %s", id)
	}
	return a
}

func TestAnAgentHasOneLiveExecutionAndOneActiveTurn(t *testing.T) {
	r := given(t, start("a"), TurnStarted{turn("a", 1, 1)})
	refuses(t, r, ExecutionStarted{Execution: exec("a", 2)}, ErrRunning)
	refuses(t, r, TurnStarted{turn("a", 1, 2)}, ErrTurnActive)
}

func TestWhoSpawnedAnAgentNeverChanges(t *testing.T) {
	r := given(t, start("a"), start("b"), child("c", "a", 0))
	other := child("c", "a", 0)
	other.SpawnedBy = "b"
	refuses(t, r, other, ErrKnownAgent)

	apply(t, r, exit("c", 1, Finished))
	apply(t, r, ExecutionStarted{Execution: exec("c", 2), Inside: Place{Execution: exec("b", 1)}})
	if got := get(t, r, "c").SpawnedBy; got != "a" {
		t.Errorf("spawned by %q after running inside another agent, want a", got)
	}
	refuses(t, r, AgentStarted{Execution: exec("d", 1), SpawnedBy: "nobody"}, ErrUnknownAgent)
	refuses(t, r, AgentStarted{Execution: exec("d", 1), SpawnedBy: "d"}, ErrUnknownAgent)
}

func TestAnExecutionStartsOnlyInsideWhatIsLive(t *testing.T) {
	r := given(t, start("a"), TurnStarted{turn("a", 1, 1)}, TurnCompleted{turn("a", 1, 1)})
	refuses(t, r, child("c", "a", 1), ErrNowhere)
	refuses(t, r, child("c", "a", 2), ErrNowhere)
	refuses(t, r, AgentStarted{Execution: exec("c", 1), Inside: Place{Turn: 1}}, ErrNowhere)
	apply(t, r, exit("a", 1, Finished))
	refuses(t, r, child("c", "a", 0), ErrNowhere)
}

func TestAnAgentBeginsWithAnExecution(t *testing.T) {
	r := NewRoster()
	refuses(t, r, ExecutionStarted{Execution: exec("a", 1)}, ErrUnknownAgent)
	refuses(t, r, AgentStarted{Execution: exec("a", 0)}, ErrInvalid)
	refuses(t, r, AgentStarted{Execution: exec("", 1)}, ErrInvalid)
	apply(t, r, start("a"))
	if got := get(t, r, "a").Status(); got != StatusIdle {
		t.Errorf("status = %v, want idle", got)
	}
}

func TestAnotherExecutionBringsAnAgentBack(t *testing.T) {
	r := given(t, start("a"), TurnStarted{turn("a", 1, 1)}, exit("a", 1, Crashed))
	if got := get(t, r, "a"); got.Status() != StatusExited || got.Execution.Exit != Crashed {
		t.Fatalf("after a crash: %+v", got)
	}
	apply(t, r, ExecutionStarted{Execution: exec("a", 2), Harness: "another"})
	got := get(t, r, "a")
	if got.Status() != StatusIdle || got.Name != "a" || got.Execution.Harness != "another" {
		t.Errorf("after a restart: %+v", got)
	}
	// Late news of the first run must not touch the second.
	refuses(t, r, ToolStarted{Turn: turn("a", 1, 1), Call: ToolCall{ID: "t"}}, ErrExecutionOver)
	refuses(t, r, TurnStarted{turn("a", 1, 2)}, ErrExecutionOver)
	refuses(t, r, permission("a", 0, "q"), ErrExecutionOver)
	refuses(t, r, exit("a", 1, Finished), ErrExecutionOver)
}

func TestARetiredAgentNeverRunsAgain(t *testing.T) {
	r := given(t, start("a"), child("c", "a", 0))
	refuses(t, r, AgentRetired{"a"}, ErrRunning)
	apply(t, r, exit("a", 1, Finished))
	apply(t, r, AgentRetired{"a"})
	ignores(t, r, AgentRetired{"a"})
	refuses(t, r, ExecutionStarted{Execution: exec("a", 2)}, ErrRetired)
	refuses(t, r, start("a"), ErrKnownAgent)
	if got := r.Agents(); len(got) != 1 || got[0].ID != "c" {
		t.Errorf("agents = %+v, want only c", got)
	}
	if got := get(t, r, "a"); !got.Retired || got.Name != "a" {
		t.Errorf("a retired agent should still say who it was: %+v", got)
	}
	refuses(t, r, AgentRetired{"nobody"}, ErrUnknownAgent)
}

func TestNothingFinishedReopens(t *testing.T) {
	r := given(t, start("a"), TurnStarted{turn("a", 1, 1)},
		ToolStarted{turn("a", 1, 1), ToolCall{ID: "t"}}, ToolEnded{turn("a", 1, 1), "t"},
		permission("a", 1, "q"), RequestResolved{exec("a", 1), "q"})
	refuses(t, r, ToolStarted{turn("a", 1, 1), ToolCall{ID: "t"}}, ErrToolOver)
	refuses(t, r, permission("a", 1, "q"), ErrRequestSettled)
	refuses(t, r, RequestWithdrawn{exec("a", 1), "q"}, ErrRequestSettled)

	apply(t, r, TurnCompleted{turn("a", 1, 1)})
	refuses(t, r, TurnStarted{turn("a", 1, 1)}, ErrTurnOver)
	refuses(t, r, TurnFailed{Turn: turn("a", 1, 1)}, ErrTurnOver)
	refuses(t, r, ToolStarted{turn("a", 1, 1), ToolCall{ID: "u"}}, ErrTurnOver)
	refuses(t, r, permission("a", 1, "r"), ErrTurnOver)

	apply(t, r, exit("a", 1, Finished))
	refuses(t, r, start("a"), ErrKnownAgent)
	refuses(t, r, ExecutionStarted{Execution: exec("a", 1)}, ErrExecutionOver)
	refuses(t, r, exit("a", 1, Crashed), ErrExecutionOver)
	refuses(t, r, TurnStarted{turn("a", 1, 2)}, ErrExecutionOver)
}

func TestWhatNeverWasIsRefused(t *testing.T) {
	r := given(t, start("a"), TurnStarted{turn("a", 1, 1)})
	for _, c := range []struct {
		ev   Event
		want error
	}{
		{nil, ErrInvalid},
		{exit("b", 1, Finished), ErrUnknownAgent},
		{exit("a", 2, Finished), ErrNoExecution},
		{exit("a", 1, Running), ErrInvalid},
		{TurnStarted{turn("a", 1, 0)}, ErrInvalid},
		{TurnCompleted{turn("a", 1, 2)}, ErrNoTurn},
		{ToolStarted{turn("a", 1, 1), ToolCall{}}, ErrInvalid},
		{ToolEnded{turn("a", 1, 1), "t"}, ErrNoTool},
		{permission("a", 1, ""), ErrInvalid},
		{permission("a", 2, "q"), ErrNoTurn},
		{RequestResolved{exec("a", 1), "q"}, ErrNoRequest},
	} {
		refuses(t, r, c.ev, c.want)
	}
}

func TestAnIDStandsForOneThing(t *testing.T) {
	r := given(t, start("a"), TurnStarted{turn("a", 1, 1)},
		ToolStarted{turn("a", 1, 1), ToolCall{ID: "t", Tool: "shell"}}, permission("a", 1, "q"))
	refuses(t, r, ToolStarted{turn("a", 1, 1), ToolCall{ID: "t", Tool: "edit"}}, ErrDiffers)
	refuses(t, r, permission("a", 0, "q"), ErrDiffers)
	refuses(t, r, InputRequested{Execution: exec("a", 1), Turn: 1, Request: "q", Text: "Allow it?"}, ErrDiffers)
	refuses(t, r, ExecutionStarted{Execution: exec("a", 1), Harness: "another"}, ErrDiffers)
}

func TestARequestCanComeBeforeAnyTurn(t *testing.T) {
	r := given(t, start("a"), permission("a", 0, "trust"))
	if got := get(t, r, "a").Status(); got != StatusNeedsPermission {
		t.Fatalf("status = %v, want needs permission", got)
	}
	// It does not belong to the turn, so it stays when that ends.
	apply(t, r, TurnStarted{turn("a", 1, 1)})
	apply(t, r, TurnCompleted{turn("a", 1, 1)})
	if got := get(t, r, "a").Status(); got != StatusNeedsPermission {
		t.Errorf("status after a turn = %v, want needs permission", got)
	}
	apply(t, r, RequestResolved{exec("a", 1), "trust"})
	if got := get(t, r, "a").Status(); got != StatusIdle {
		t.Errorf("status once settled = %v, want idle", got)
	}
}

func TestInterruptingATurnEndsWhatItWaitedFor(t *testing.T) {
	r := given(t, start("a"), TurnStarted{turn("a", 1, 1)},
		child("waited", "a", 1), TurnStarted{turn("waited", 1, 1)},
		child("background", "a", 0), TurnStarted{turn("background", 1, 1)},
		ToolStarted{turn("a", 1, 1), ToolCall{ID: "t"}}, permission("a", 1, "q"))
	want := []Event{
		TurnInterrupted{turn("waited", 1, 1)},
		exit("waited", 1, Stopped),
		ToolEnded{turn("a", 1, 1), "t"},
		RequestWithdrawn{exec("a", 1), "q"},
		TurnInterrupted{turn("a", 1, 1)},
	}
	if got := apply(t, r, TurnInterrupted{turn("a", 1, 1)}); !slices.Equal(got, want) {
		t.Errorf("got\n%#v\nwant\n%#v", got, want)
	}
	if got := get(t, r, "a").Status(); got != StatusIdle {
		t.Errorf("agent = %v, want idle", got)
	}
	if got := get(t, r, "background").Status(); got != StatusWorking {
		t.Errorf("background = %v, want working", got)
	}
	if got := r.TeamStatus("a").State; got != TeamWorking {
		t.Errorf("team = %v, want working", got)
	}
}

// Nothing is made out to be cut short, or left without an answer, that may have
// gone well unheard.
func TestWhatIsLeftOpenEndsAsFarAsIsKnown(t *testing.T) {
	over, a := RequestClosed{exec("a", 1), "q"}, turn("a", 1, 1)
	withdrawn := RequestWithdrawn{exec("a", 1), "q"}
	for name, c := range map[string]struct {
		ev   Event
		want []Event
	}{
		"over somehow": {TurnOver{a}, []Event{TurnOver{turn("c", 1, 1)}, exit("c", 1, ExitUnknown), over, TurnOver{a}}},
		"completed":    {TurnCompleted{a}, []Event{TurnInterrupted{turn("c", 1, 1)}, exit("c", 1, Stopped), over, TurnCompleted{a}}},
		"failed":       {TurnFailed{Turn: a}, []Event{TurnInterrupted{turn("c", 1, 1)}, exit("c", 1, Stopped), withdrawn, TurnFailed{Turn: a}}},
		"it finished":  {exit("a", 1, Finished), []Event{TurnInterrupted{turn("c", 1, 1)}, exit("c", 1, Stopped), over, TurnOver{a}, exit("a", 1, Finished)}},
		"it is gone":   {exit("a", 1, ExitUnknown), []Event{TurnOver{turn("c", 1, 1)}, exit("c", 1, ExitUnknown), over, TurnOver{a}, exit("a", 1, ExitUnknown)}},
		"it was stopped": {exit("a", 1, Stopped),
			[]Event{TurnInterrupted{turn("c", 1, 1)}, exit("c", 1, Stopped), withdrawn, TurnInterrupted{a}, exit("a", 1, Stopped)}},
	} {
		r := given(t, start("a"), TurnStarted{a}, child("c", "a", 1), TurnStarted{turn("c", 1, 1)}, permission("a", 1, "q"))
		if got := apply(t, r, c.ev); !slices.Equal(got, c.want) {
			t.Errorf("%s: got\n%#v\nwant\n%#v", name, got, c.want)
		}
	}
}

func TestACrashTakesDownAllInsideButNotAgentsOnTheirOwn(t *testing.T) {
	alone := start("alone")
	alone.SpawnedBy = "a"
	r := given(t, start("a"), TurnStarted{turn("a", 1, 1)}, alone,
		child("waited", "a", 1), TurnStarted{turn("waited", 1, 1)},
		child("deep", "waited", 0), child("background", "a", 0))
	want := []Event{
		TurnFailed{Turn: turn("waited", 1, 1)},
		exit("deep", 1, Crashed),
		exit("waited", 1, Crashed),
		TurnFailed{Turn: turn("a", 1, 1)},
		exit("background", 1, Crashed),
		exit("a", 1, Crashed),
	}
	if got := apply(t, r, exit("a", 1, Crashed)); !slices.Equal(got, want) {
		t.Errorf("got\n%#v\nwant\n%#v", got, want)
	}
	if got := get(t, r, "alone").Status(); got != StatusIdle {
		t.Errorf("alone = %v, want idle", got)
	}
}

func TestAFailureSaidAgainIsNoNews(t *testing.T) {
	resets := time.Date(2026, 1, 31, 9, 30, 0, 0, time.UTC)
	limited := func(at time.Time) Event {
		return TurnFailed{turn("a", 1, 1), Failure{Kind: Limited, Resets: at}}
	}
	r := given(t, start("a"), TurnStarted{turn("a", 1, 1)}, limited(resets))
	if got, err := r.Apply(limited(resets.In(time.FixedZone("", 3600)))); err != nil || got != nil {
		t.Fatalf("the same moment in another zone: %v, %v", got, err)
	}
	refuses(t, r, limited(resets.Add(time.Hour)), ErrTurnOver)
	refuses(t, r, TurnFailed{turn("a", 1, 1), Failure{Kind: NeedsPerson + 1}}, ErrInvalid)
}

func TestAFailureIsOnlyThatOfItsTurn(t *testing.T) {
	r := given(t, start("a"), TurnStarted{turn("a", 1, 1)}, TurnFailed{turn("a", 1, 1), Failure{Why: "overloaded", Kind: Passing}})
	if got := get(t, r, "a").Execution.Turn.Failure; got.Why != "overloaded" {
		t.Fatalf("the turn that failed has %+v", got)
	}
	apply(t, r, TurnStarted{turn("a", 1, 2)})
	if got := get(t, r, "a").Execution.Turn; got.State != Active || !got.Failure.Equal(Failure{}) {
		t.Errorf("the next turn is %+v", got)
	}
}

// Whoever feeds the roster can be wrong about a turn, or a subagent, having
// ended. More of it goes on as something new.
func TestWhatWasWronglyEndedGoesOnAnew(t *testing.T) {
	r := given(t, start("a"), TurnStarted{turn("a", 1, 1)}, child("c", "a", 1), TurnInterrupted{turn("a", 1, 1)})
	apply(t, r, TurnStarted{turn("a", 1, 2)})
	apply(t, r, ExecutionStarted{Execution: exec("c", 2), Inside: Place{Execution: exec("a", 1), Turn: 2}})
	apply(t, r, TurnStarted{turn("c", 2, 1)})
	if a, c := get(t, r, "a").Status(), get(t, r, "c").Status(); a != StatusWorking || c != StatusWorking {
		t.Errorf("agent %v and child %v, want both working", a, c)
	}
}

func TestARepeatChangesNothing(t *testing.T) {
	r := NewRoster()
	for _, ev := range []Event{
		start("a"),
		TurnStarted{turn("a", 1, 1)},
		child("c", "a", 1),
		ToolStarted{turn("a", 1, 1), ToolCall{ID: "t"}},
		ToolEnded{turn("a", 1, 1), "t"},
		permission("a", 1, "q"),
		RequestResolved{exec("a", 1), "q"},
		permission("a", 1, "r"),
		RequestWithdrawn{exec("a", 1), "r"},
		AttentionRequested{Execution: exec("a", 1), Request: "s"},
		RequestClosed{exec("a", 1), "s"},
		TurnFailed{turn("a", 1, 1), Failure{Why: "why"}},
		TurnStarted{turn("a", 1, 2)},
		TurnOver{turn("a", 1, 2)},
		exit("a", 1, Finished),
		ExecutionStarted{Execution: exec("a", 2)},
		exit("a", 2, ExitUnknown),
		AgentRetired{"a"},
	} {
		apply(t, r, ev)
		ignores(t, r, ev)
	}
}

func TestAnAgentHandedOutIsACopy(t *testing.T) {
	r := given(t, start("a"), TurnStarted{turn("a", 1, 1)},
		ToolStarted{turn("a", 1, 1), ToolCall{ID: "t"}}, permission("a", 1, "q"))
	for _, got := range []Agent{get(t, r, "a"), r.Agents()[0]} {
		got.Execution.Turn.Tools[0].ID = "changed"
		got.Execution.Requests[0].ID = "changed"
		if e := get(t, r, "a").Execution; e.Turn.Tools[0].ID != "t" || e.Requests[0].ID != "q" {
			t.Fatalf("changing a copy changed the agent: %+v", e)
		}
	}
}

func TestOnlyARetiredAgentCanBeForgotten(t *testing.T) {
	r := NewRoster()
	apply(t, r, AgentStarted{Execution: exec("a", 1)})
	apply(t, r, AgentStarted{Execution: exec("b", 1), SpawnedBy: "a"})
	apply(t, r, ExecutionExited{Execution: exec("a", 1), Reason: Finished})
	r.Forget("a")
	get(t, r, "a")
	apply(t, r, AgentRetired{"a"})
	r.Forget("a")
	r.Forget("nobody")
	if _, ok := r.Agent("a"); ok {
		t.Error("it is still known")
	}
	if got := get(t, r, "b"); got.SpawnedBy != "a" {
		t.Errorf("who started b changed: %+v", got)
	}
}

func TestOnlySoManyCallsAndRequestsThatAreOverAreRemembered(t *testing.T) {
	for _, most := range []int{0, 20} {
		remembersOver(t, most)
	}
}

func remembersOver(t *testing.T, most int) {
	t.Helper()
	const came = 2000
	want := cmp.Or(most, came)
	r := NewRoster()
	r.Remember(func(ID) int { return most })
	id := ExecutionID{Agent: "a", Number: 1}
	turn := TurnID{Execution: id, Number: 1}
	apply := func(ev Event) error { _, err := r.Apply(ev); return err }
	if err := errors.Join(apply(AgentStarted{Execution: id}), apply(TurnStarted{Turn: turn})); err != nil {
		t.Fatal(err)
	}
	for n := range came {
		name := fmt.Sprint(n)
		if err := errors.Join(
			apply(ToolStarted{Turn: turn, Call: ToolCall{ID: ToolCallID(name), Tool: "x"}}), apply(ToolEnded{Turn: turn, Call: ToolCallID(name)}),
			apply(InputRequested{Execution: id, Request: RequestID(name)}), apply(RequestResolved{Execution: id, Request: RequestID(name)}),
		); err != nil {
			t.Fatal(err)
		}
	}
	rec := r.agents["a"]
	if len(rec.endedTools) != want || len(rec.settled) != want {
		t.Errorf("of %d it remembers %d calls and %d requests", want, len(rec.endedTools), len(rec.settled))
	}
	last := fmt.Sprint(came - 1)
	if err := apply(ToolStarted{Turn: turn, Call: ToolCall{ID: ToolCallID(last), Tool: "x"}}); !errors.Is(err, ErrToolOver) {
		t.Errorf("the last call began late: %v", err)
	}
	if err := apply(InputRequested{Execution: id, Request: RequestID(last)}); !errors.Is(err, ErrRequestSettled) {
		t.Errorf("the last request came late: %v", err)
	}
}
