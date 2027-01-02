package agent

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
)

// randomEvent mostly picks on what is current in r, and otherwise on anything,
// so that it often makes no sense.
func randomEvent(rng *rand.Rand, r *Roster) Event {
	ids := []ID{"a", "b", "c", "d"}
	id := func() ID { return ids[rng.IntN(len(ids))] }
	number := func() int { return 1 + rng.IntN(3) }
	ex := func() ExecutionID {
		known := r.Agents()
		if len(known) == 0 || rng.IntN(5) == 0 {
			return exec(id(), number())
		}
		return known[rng.IntN(len(known))].Execution.ID
	}
	next := func() ExecutionID {
		e := ex()
		e.Number += rng.IntN(2)
		return e
	}
	tn := func() TurnID {
		e := ex()
		a, ok := r.Agent(e.Agent)
		if !ok || rng.IntN(5) == 0 {
			return TurnID{Execution: e, Number: number()}
		}
		return TurnID{Execution: e, Number: a.Execution.Turn.Number}
	}
	place := func() Place {
		if rng.IntN(3) == 0 {
			return Place{}
		}
		return Place{Execution: ex(), Turn: rng.IntN(3)}
	}
	name := func() string { return fmt.Sprint("x", rng.IntN(3)) }
	switch rng.IntN(18) {
	case 0, 1:
		ev := AgentStarted{Execution: exec(id(), 1), Inside: place()}
		if rng.IntN(2) == 0 {
			ev.SpawnedBy = id()
		}
		return ev
	case 2, 3:
		return ExecutionStarted{Execution: next(), Inside: place()}
	case 4:
		return ExecutionExited{Execution: ex(), Reason: ExitReason(1 + rng.IntN(4))}
	case 5:
		// Rare, or soon every agent would be retired.
		if rng.IntN(4) == 0 {
			return AgentRetired{id()}
		}
		fallthrough
	case 6, 7:
		n := tn()
		n.Number += rng.IntN(2)
		return TurnStarted{n}
	case 8:
		return TurnCompleted{tn()}
	case 9:
		return TurnFailed{Turn: tn(), Failure: Failure{Why: name(), Kind: FailureKind(rng.IntN(4))}}
	case 10:
		return TurnInterrupted{tn()}
	case 11:
		return ToolStarted{tn(), ToolCall{ID: ToolCallID(name())}}
	case 12:
		t := tn()
		if a, _ := r.Agent(t.Execution.Agent); len(a.Execution.Turn.Tools) > 0 {
			return ToolEnded{t, a.Execution.Turn.Tools[0].ID}
		}
		return ToolEnded{t, ToolCallID(name())}
	case 13:
		return InputRequested{Execution: ex(), Turn: rng.IntN(3), Request: RequestID(name())}
	case 14:
		return PermissionRequested{Execution: ex(), Turn: rng.IntN(3), Request: RequestID(name())}
	case 15:
		return AttentionRequested{Execution: ex(), Turn: rng.IntN(3), Request: RequestID(name())}
	case 16:
		return TurnOver{tn()}
	}
	e, q := ex(), RequestID(name())
	if a, _ := r.Agent(e.Agent); len(a.Execution.Requests) > 0 {
		q = a.Execution.Requests[0].ID
	}
	return []Event{RequestResolved{e, q}, RequestWithdrawn{e, q}, RequestClosed{e, q}}[rng.IntN(3)]
}

func TestNoOrderOfEventsBreaksTheRules(t *testing.T) {
	took := make(map[string]int)
	for seed := range uint64(1500) {
		rng := rand.New(rand.NewPCG(seed, 0))
		r, replayed := NewRoster(), NewRoster()
		for step := range 80 {
			ev := randomEvent(rng, r)
			before := dump(r)
			kept := dump(r)
			happened, err := r.Apply(ev)
			after := dump(r)
			fail := func(format string, args ...any) {
				t.Helper()
				t.Fatalf("seed %d step %d, %#v: %s", seed, step, ev, fmt.Sprintf(format, args...))
			}

			if !reflect.DeepEqual(before, kept) {
				fail("an agent already handed out changed")
			}
			if len(happened) == 0 {
				if !reflect.DeepEqual(before, after) {
					fail("changed something without saying so (%v)", err)
				}
				continue
			}
			took[fmt.Sprintf("%T", ev)]++
			if happened[len(happened)-1] != ev {
				fail("ends with %#v", happened[len(happened)-1])
			}
			if again, err := r.Apply(ev); again != nil || err != nil {
				fail("a repeat gave %v, %v", again, err)
			}
			// What it says happened is the whole of it, in an order that
			// never breaks a rule itself.
			for _, h := range happened {
				if got, err := replayed.Apply(h); err != nil || !slices.Equal(got, []Event{h}) {
					fail("replaying %#v gave %v, %v", h, got, err)
				}
			}
			if got := dump(replayed); !reflect.DeepEqual(got, after) {
				fail("replayed to\n%+v\nwant\n%+v", got, after)
			}
			var running []ID
			for _, a := range r.Agents() {
				if a.Execution.Running() {
					running = append(running, a.ID)
				}
			}
			if live := r.Live(); !slices.Equal(live, running) {
				fail("%v are said to run, but %v do", live, running)
			}
			for _, outer := range r.Agents() {
				var within []ID
				for _, a := range r.Agents() {
					if a.Execution.Running() && a.Execution.Inside.Execution == outer.Execution.ID {
						within = append(within, a.ID)
					}
				}
				if got := ids(r.inside(outer.Execution.ID)); !slices.Equal(got, within) {
					fail("%v are said to run inside %v, but %v do", got, outer.ID, within)
				}
			}
			if err := broken(before, after); err != "" {
				fail("%s", err)
			}
		}
	}
	for _, ev := range []Event{AgentStarted{}, ExecutionStarted{}, ExecutionExited{}, AgentRetired{}, TurnStarted{}, TurnCompleted{}, TurnFailed{}, TurnInterrupted{}, TurnOver{}, ToolStarted{}, ToolEnded{}, InputRequested{}, PermissionRequested{}, AttentionRequested{}, RequestResolved{}, RequestWithdrawn{}, RequestClosed{}} {
		if name := fmt.Sprintf("%T", ev); took[name] < 20 {
			t.Errorf("%s took effect only %d times, too few to tell", name, took[name])
		}
	}
}

// broken says which rule the agents break, if any.
func broken(before, after map[ID]Agent) string {
	for id, was := range before {
		is := after[id]
		we, ie := was.Execution, is.Execution
		if w, i := &we.Turn, ie.Turn; w.State == EndUnknown && we.Running() && ie.ID == we.ID && i.Number == w.Number {
			// How it ended may still be told, but nothing else of it.
			w.State, w.Failure = i.State, i.Failure
			if i.State == Active {
				return fmt.Sprintf("%s took up a finished turn", id)
			}
		}
		switch {
		case is.ID != was.ID || is.SpawnedBy != was.SpawnedBy:
			return fmt.Sprintf("%s changed who it is", id)
		case was.Retired && !reflect.DeepEqual(was, is):
			return fmt.Sprintf("%s changed after it retired", id)
		case ie.ID.Number < we.ID.Number || ie.ID == we.ID && !we.Running() && !reflect.DeepEqual(we, ie):
			return fmt.Sprintf("%s changed a finished execution", id)
		case ie.ID == we.ID && ie.Inside != we.Inside:
			return fmt.Sprintf("%s moved while running", id)
		case ie.ID == we.ID && (ie.Turn.Number < we.Turn.Number || ie.Turn.Number == we.Turn.Number && we.Turn.State != Active && !reflect.DeepEqual(we.Turn, ie.Turn)):
			return fmt.Sprintf("%s changed a finished turn", id)
		}
	}
	for id, a := range after {
		e := a.Execution
		if e.Turn.State != Active && len(e.Turn.Tools) > 0 {
			return fmt.Sprintf("%s has tool calls open outside a turn", id)
		}
		if !e.Running() && (e.Turn.State == Active || len(e.Requests) > 0) {
			return fmt.Sprintf("%s has something open after its exit", id)
		}
		for _, q := range e.Requests {
			if q.Turn != 0 && (q.Turn != e.Turn.Number || e.Turn.State != Active) {
				return fmt.Sprintf("%s still asks for a turn that is over", id)
			}
		}
		if in := e.Inside; e.Running() && in != (Place{}) {
			outer := after[in.Execution.Agent].Execution
			if outer.ID != in.Execution || !outer.Running() || in.Turn != 0 && (outer.Turn.Number != in.Turn || outer.Turn.State != Active) {
				return fmt.Sprintf("%s outlived what it runs inside", id)
			}
		}
	}
	return ""
}
