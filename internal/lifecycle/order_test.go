package lifecycle

import (
	"errors"
	"fmt"
	"github.com/thomassbooth/floe/internal/observed"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
)

// history makes up what a robot does, in the order it does it.
type history struct {
	rng  *rand.Rand
	now  time.Time
	made int
	all  []observed.Observation
}

func (h *history) id(kind string) string {
	h.made++
	return fmt.Sprint(kind, h.made)
}

func (h *history) say(who observed.Origin, turn string, what observed.Claim) {
	h.now = h.now.Add(time.Duration(1+h.rng.IntN(1000)) * time.Millisecond)
	h.all = append(h.all, observed.Observation{Who: who, At: h.now, Turn: turn, What: what})
}

func (h *history) tool(who observed.Origin, turn string, last bool) {
	call := agent.ToolCallID(h.id("tool"))
	h.say(who, turn, observed.ToolBegan{Call: call, Tool: "shell"})
	if h.rng.IntN(3) == 0 {
		q := agent.RequestID(h.id("ask"))
		h.say(who, turn, observed.Asked{Request: q, Kind: []agent.RequestKind{agent.Permission, agent.Input, agent.KindUnknown}[h.rng.IntN(3)], Call: call})
		if last {
			return
		}
		if h.rng.IntN(2) == 0 {
			h.say(who, turn, observed.Settled{Request: q})
		}
	}
	if !last {
		h.say(who, turn, observed.ToolEnded{Call: call})
	}
}

// family has a child start one of its own, and that perhaps another. Not all of
// them say that they end, as each does with the one that waits for it.
func (h *history) family(parent observed.Origin, deep int) {
	k := childOf(parent, h.id("child"))
	k.Parent = parent.Child
	h.say(parent, "", observed.ChildAnnounced{Details: observed.Details{Kind: "explorer"}})
	h.say(k, "", observed.Began{Kind: "explorer"})
	h.tool(k, "", false)
	if deep > 1 {
		h.family(k, deep-1)
	}
	switch h.rng.IntN(3) {
	case 0:
		h.say(k, "", observed.Ended{Reason: agent.Finished})
	case 1:
		h.tool(k, "", true)
	}
}

// live makes up a life of a few turns, the last of which may still go on. A
// plain one has nothing that only a turn's ID can tell: a turn that goes on
// after its end, or gave way to the next without a word.
func live(rng *rand.Rand, r observed.Origin, plain bool) []observed.Observation {
	h := &history{rng: rng, now: epoch}
	h.say(r, "", observed.Began{})
	turns := 1 + rng.IntN(4)
	for n := range turns {
		last := n == turns-1
		turn := h.id("turn")
		h.say(r, turn, observed.PromptTaken{})
		var children []observed.Origin
		for range rng.IntN(4) {
			if rng.IntN(3) == 0 {
				k := childOf(r, h.id("child"))
				k.Parent = r.Conversation
				h.say(r, turn, observed.ChildAnnounced{Details: observed.Details{Kind: "explorer"}})
				h.say(k, "", observed.Began{Kind: "explorer"})
				if rng.IntN(2) == 0 {
					h.family(k, 1+rng.IntN(2))
				}
				if rng.IntN(6) == 0 {
					h.say(k, "", observed.Ended{Reason: agent.Stopped})
					continue
				}
				children = append(children, k)
				continue
			}
			h.tool(r, turn, false)
			if len(children) > 0 {
				h.tool(children[rng.IntN(len(children))], "", false)
			}
		}
		for _, k := range children {
			h.say(k, "", observed.Ended{Reason: agent.Finished})
		}
		switch {
		case last && rng.IntN(2) == 0:
			h.tool(r, turn, true)
		case !last && !plain && rng.IntN(4) == 0:
			// Interrupted, which this harness says nothing of.
		default:
			h.say(r, turn, observed.TurnEnded{How: []agent.TurnState{agent.Completed, agent.Failed, agent.Interrupted, agent.EndUnknown}[rng.IntN(4)]})
			if !plain && rng.IntN(4) == 0 {
				h.tool(r, turn, false)
				h.say(r, turn, observed.TurnEnded{How: agent.Completed})
			}
		}
	}
	if rng.IntN(5) == 0 {
		h.say(r, "", observed.Ended{Reason: agent.Crashed})
	}
	return h.all
}

// showing is what one sees of the agents that run, which is all that can be the
// same whatever was missed on the way.
func showing(l *Lifecycle) string {
	var out []string
	for _, a := range l.Agents() {
		e := a.Execution
		if !e.Running() {
			continue
		}
		out = append(out, fmt.Sprintf("status %d, turn %d, tools %d, requests %d", a.Status(), e.Turn.State, len(e.Turn.Tools), len(e.Requests)))
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}

func deliver(t *testing.T, seed uint64, all []observed.Observation) *Lifecycle {
	t.Helper()
	l := New()
	for i, o := range all {
		if _, err := l.Observe(o); err != nil && !errors.Is(err, ErrLate) && !errors.Is(err, ErrUnknown) {
			t.Fatalf("seed %d, observation %d, %+v: %v", seed, i, o, err)
		}
	}
	return l
}

// shape is a way for a harness to differ from the robot, which says all.
type shape struct {
	name string
	// says reports whether it says such a thing at all, or everything if nil.
	says func(observed.Observation) bool
	// as puts an observation of the robot's the way it says it.
	as func(observed.Observation) observed.Observation
	// plain is for one that has no way to say what live leaves out of a plain
	// life.
	plain bool
	// inOrder is for one that says too little to tell what comes late.
	inOrder bool
}

func onlyTurns(o observed.Observation) bool {
	switch o.What.(type) {
	case observed.Began, observed.Ended, observed.PromptTaken, observed.TurnEnded:
		return o.Who.Child == ""
	}
	return false
}

var shapes = []shape{
	{name: "says all", as: func(o observed.Observation) observed.Observation { return o }},
	{name: "one process for all", as: func(o observed.Observation) observed.Observation {
		o.Who.Process, o.Who.Shared = pid(1), true
		return o
	}},
	{name: "one process and window for all", as: func(o observed.Observation) observed.Observation {
		o.Who.Process, o.Who.Shared, o.Who.Window = pid(1), true, "w1"
		return o
	}},
	{name: "nothing but a conversation", as: func(o observed.Observation) observed.Observation {
		o.Who = observed.Origin{Conversation: o.Who.Conversation, Child: o.Who.Child, Parent: o.Who.Parent, Harness: o.Who.Harness}
		return o
	}},
	{name: "nothing but a window", inOrder: true, as: func(o observed.Observation) observed.Observation {
		if o.Who.Parent == o.Who.Conversation {
			o.Who.Parent = ""
		}
		o.Who.Process, o.Who.Conversation = observed.Process{}, ""
		return o
	}},
	{name: "no turn IDs", plain: true, inOrder: true, as: func(o observed.Observation) observed.Observation {
		o.Turn = ""
		return o
	}},
	{name: "no IDs", plain: true, inOrder: true, as: func(o observed.Observation) observed.Observation {
		o.Turn = ""
		switch what := o.What.(type) {
		case observed.ToolBegan:
			what.Call = "shell"
			o.What = what
		case observed.ToolEnded:
			o.What = observed.ToolEnded{Call: "shell"}
		case observed.Asked:
			what.Request, what.Call = "", "shell"
			o.What = what
		case observed.Settled:
			o.What = observed.Settled{}
		}
		return o
	}},
	{name: "requests that do not name their call", as: func(o observed.Observation) observed.Observation {
		switch what := o.What.(type) {
		case observed.ToolBegan:
			what.Mark = "given " + string(what.Call)
			o.What = what
		case observed.Asked:
			what.Mark, what.Call = "given "+string(what.Call), ""
			o.What = what
		}
		return o
	}},
	{name: "children that do not say whose they are", inOrder: true, as: func(o observed.Observation) observed.Observation {
		o.Who.Parent = ""
		return o
	}},
	{name: "no announcements", says: func(o observed.Observation) bool {
		_, announces := o.What.(observed.ChildAnnounced)
		return !announces
	}, as: func(o observed.Observation) observed.Observation { return o }},
	{name: "turns alone", says: onlyTurns, plain: true, as: func(o observed.Observation) observed.Observation { return o }},
	{name: "turns alone without IDs", says: onlyTurns, plain: true, as: func(o observed.Observation) observed.Observation {
		o.Turn = ""
		return o
	}},
}

// TestEveryShapeOfHarnessShowsTheSame compares each with the robot, which says
// the same things with all the evidence there is and in order.
func TestEveryShapeOfHarnessShowsTheSame(t *testing.T) {
	t.Parallel()
	for _, s := range shapes {
		t.Run(s.name, func(t *testing.T) {
			t.Parallel()
			seen := make(map[string]int)
			for seed := range uint64(4000) {
				rng := rand.New(rand.NewPCG(seed, 0))
				var robots, all []observed.Observation
				for n := range 1 + rng.IntN(3) {
					who := robot(1+n, fmt.Sprint("c", n))
					who.Window = fmt.Sprint("w", n)
					robots = append(robots, live(rng, who, s.plain)...)
				}
				if s.says != nil {
					robots = slices.DeleteFunc(robots, func(o observed.Observation) bool { return !s.says(o) })
				}
				slices.SortStableFunc(robots, func(a, b observed.Observation) int { return a.At.Compare(b.At) })
				for _, o := range robots {
					all = append(all, s.as(o))
				}
				want := showing(deliver(t, seed, robots))
				seen[want]++
				check(t, seed, "in order", all, want)
				if !s.inOrder {
					check(t, seed, "mixed up", mixUp(rng, all), want)
				}
			}
			if len(seen) < 5 {
				t.Errorf("only %d different outcomes, too few to tell: %v", len(seen), seen)
			}
		})
	}
}

// mixUp has each observation late by up to a few seconds, and some of it twice.
func mixUp(rng *rand.Rand, all []observed.Observation) []observed.Observation {
	type arrival struct {
		observed.Observation
		at time.Time
	}
	var arrivals []arrival
	for _, o := range all {
		for range 1 + rng.IntN(4)/3 {
			arrivals = append(arrivals, arrival{o, o.At.Add(time.Duration(rng.IntN(3000)) * time.Millisecond)})
		}
	}
	slices.SortStableFunc(arrivals, func(a, b arrival) int { return a.at.Compare(b.at) })
	var mixed []observed.Observation
	for _, a := range arrivals {
		mixed = append(mixed, a.Observation)
	}
	return mixed
}

func check(t *testing.T, seed uint64, how string, arrived []observed.Observation, want string) {
	t.Helper()
	got := showing(deliver(t, seed, arrived))
	if got == want {
		return
	}
	var log strings.Builder
	for _, o := range arrived {
		fmt.Fprintf(&log, "%6.3f %-3s %-7s %-8s %-8s %#v\n", o.At.Sub(epoch).Seconds(), o.Who.Conversation, o.Turn, o.Who.Child, o.Who.Parent, o.What)
	}
	t.Fatalf("seed %d, %s: want:\n%s\ngot:\n%s\narrived:\n%s", seed, how, want, got, log.String())
}

// What only looks at an agent can find a turn over before word comes of how it
// ended.
func TestHowATurnEndedCanBeToldAfterItIsKnownToBeOver(t *testing.T) {
	t.Parallel()
	seen := observed.Origin{Window: "w1"}
	failed := observed.TurnEnded{How: agent.Failed, Why: "overloaded"}
	for _, turn := range []string{"t1", ""} {
		f := start(t)
		r := robot(1, "c1")
		f.see(r, 1, turn, observed.PromptTaken{})
		f.see(seen, 3, "", observed.TurnEnded{How: agent.EndUnknown})
		f.want("agent-1#1 idle")
		f.see(r, 4, turn, failed)
		f.want("agent-1#1 failed")
		if why, _ := f.l.Failure("agent-1"); why.Why != "overloaded" {
			t.Errorf("turn %q failed for %q", turn, why.Why)
		}
		// It ended in one way only.
		f.refuse(ErrLate, r, 5, turn, observed.TurnEnded{How: agent.Completed})
		f.refuse(ErrLate, r, 3.5, turn, observed.PromptTaken{})
		f.see(r, 6, "", observed.PromptTaken{})
		f.want("agent-1#1 working")

		// Word of it can be from before it was seen to be over, which only its
		// ID tells from the end of an earlier turn.
		f = start(t)
		f.see(r, 1, turn, observed.PromptTaken{})
		f.see(seen, 3, "", observed.TurnEnded{How: agent.EndUnknown})
		if turn == "" {
			f.refuse(ErrLate, r, 2, turn, failed)
			f.want("agent-1#1 idle")
		} else {
			f.see(r, 2, turn, failed)
			f.want("agent-1#1 failed")
		}

		// Another turn's end says nothing of it.
		f = start(t)
		f.see(r, 2, "t2", observed.PromptTaken{})
		f.see(seen, 3, "", observed.TurnEnded{How: agent.EndUnknown})
		f.refuse(ErrLate, r, 4, "t1", failed)
		f.refuse(ErrLate, r, 1, "", failed)
		f.want("agent-1#1 idle")
	}
}
