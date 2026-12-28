package lifecycle

import (
	"fmt"
	"github.com/thomassbooth/floe/internal/observed"
	"slices"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
)

func (f *fixture) happens(o observed.Observation) []Happening {
	f.t.Helper()
	happened, err := f.l.Observe(o)
	if err != nil {
		f.t.Fatalf("%#v: %v", o.What, err)
	}
	return happened
}

func brief(happened []Happening) []string {
	var out []string
	for _, h := range happened {
		out = append(out, fmt.Sprintf("%v %s %T %s%s", h.At.Sub(epoch).Seconds(), h.Agent, h.Event, h.Turn, h.Tool))
	}
	return out
}

func TestWhatHappensSaysWhenAndToWhom(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", observed.PromptTaken{})
	f.see(r, 2, "t1", observed.ToolBegan{Call: "x", Tool: "Dig"})
	f.see(r, 3, "t1", observed.ChildAnnounced{Details: observed.Details{Kind: "explorer"}})
	child := f.happens(observed.Observation{Who: childOf(r, "a"), At: at(4), What: observed.Began{Kind: "explorer"}})
	if h := child[0]; h.Parent != "agent-1" || h.Child != "a" || h.Window != "w1" || h.Harness != "robot" {
		t.Errorf("the child: %+v", h)
	}
	got := brief(f.happens(observed.Observation{Who: r, At: at(5), Turn: "t1", What: observed.TurnEnded{How: agent.Completed}}))
	want := []string{
		"5 agent-2 agent.TurnInterrupted 1.1", "5 agent-2 agent.ExecutionExited ",
		"5 agent-1 agent.ToolEnded 1.1Dig", "5 agent-1 agent.TurnCompleted 1.1",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestATurnWhoseEndCameFirstHappenedInOrder(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "", observed.Began{})
	if _, err := f.l.Observe(observed.Observation{Who: r, At: at(5), Turn: "t1", What: observed.TurnEnded{How: agent.Failed}}); err != ErrLate {
		t.Fatal(err)
	}
	got := brief(f.happens(observed.Observation{Who: r, At: at(2), Turn: "t1", What: observed.PromptTaken{}}))
	want := []string{"2 agent-1 agent.TurnStarted 1.1", "5 agent-1 agent.TurnFailed 1.1"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestTheEndOfATurnSaysWhatTheAgentSaid(t *testing.T) {
	t.Parallel()
	says := observed.TurnEnded{How: agent.Completed, Said: "Two."}
	for name, run := range map[string]func(*fixture, observed.Origin) []Happening{
		"as it ends": func(f *fixture, r observed.Origin) []Happening {
			f.see(r, 2, "t1", observed.PromptTaken{})
			f.see(r, 3, "t1", observed.ToolBegan{Call: "x", Tool: "Dig"})
			return f.happens(observed.Observation{Who: r, At: at(4), Turn: "t1", What: says})
		},
		"when its end is heard of first": func(f *fixture, r observed.Origin) []Happening {
			_, _ = f.l.Observe(observed.Observation{Who: r, At: at(4), Turn: "t1", What: says})
			return f.happens(observed.Observation{Who: r, At: at(2), Turn: "t1", What: observed.PromptTaken{}})
		},
		"when someone saw that it was over": func(f *fixture, r observed.Origin) []Happening {
			f.see(r, 2, "t1", observed.PromptTaken{})
			f.see(r, 3, "", observed.TurnEnded{How: agent.EndUnknown})
			return f.happens(observed.Observation{Who: r, At: at(4), Turn: "t1", What: says})
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			r := robot(1, "c1")
			f.see(r, 1, "", observed.Began{})
			got := run(f, r)
			for i, h := range got {
				if last := i == len(got)-1; last != (h.Said == "Two.") {
					t.Errorf("%T says %q", h.Event, h.Said)
				}
			}
		})
	}
}

func TestAChildThatMovesKeepsItsTurn(t *testing.T) {
	t.Parallel()
	f, r := lineage(t)
	b := childOf(r, "b")
	f.see(b, 3, "", observed.Began{Kind: "explorer"})
	f.see(b, 4, "", observed.ToolBegan{Call: "y", Tool: "Dig"})
	moved := f.happens(observed.Observation{Who: childOf(r, "a"), At: at(5), What: observed.ChildDescribed{Child: "b", Details: observed.Details{Kind: "explorer"}}})
	if len(moved) == 0 || slices.ContainsFunc(moved, func(h Happening) bool { return !h.Moved }) {
		t.Errorf("nothing happened to it, but: %+v", moved)
	}
	ended := f.happens(observed.Observation{Who: b, At: at(6), What: observed.ToolEnded{Call: "y"}})
	if len(ended) != 1 || ended[0].Moved || ended[0].Turn != "1.1" || ended[0].Tool != "Dig" || ended[0].Parent != "agent-2" {
		t.Errorf("got %+v", ended)
	}
}

func TestAnAgentTakenForANewOneIsStillToldApartAsItGoes(t *testing.T) {
	t.Parallel()
	f := start(t)
	f.see(robot(1, "c1"), 1, "t1", observed.PromptTaken{})
	f.see(robot(1, "c1"), 2, "", observed.Ended{Reason: agent.Finished})
	f.see(observed.Origin{Window: "w1", Harness: "robot"}, 3, "", observed.Began{})
	got := f.happens(observed.Observation{Who: robot(2, "c1"), At: at(4), What: observed.Began{}})
	if got[0].Agent != "agent-2" || got[0].Window != "w1" || got[len(got)-1].Agent != "agent-1" || got[len(got)-1].Window != "w1" {
		t.Errorf("got %+v", got)
	}
}
