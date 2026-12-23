package lifecycle

import (
	"errors"
	"fmt"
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
	all  []Observation
}

func (h *history) id(kind string) string {
	h.made++
	return fmt.Sprint(kind, h.made)
}

func (h *history) say(who Origin, turn string, what Claim) {
	h.now = h.now.Add(time.Duration(1+h.rng.IntN(1000)) * time.Millisecond)
	h.all = append(h.all, Observation{Who: who, At: h.now, Turn: turn, What: what})
}

func (h *history) tool(who Origin, turn string, last bool) {
	call := agent.ToolCallID(h.id("tool"))
	h.say(who, turn, ToolBegan{Call: call, Tool: "shell"})
	if h.rng.IntN(3) == 0 {
		q := agent.RequestID(h.id("ask"))
		h.say(who, turn, Asked{Request: q, Kind: agent.Permission, Call: call})
		if last {
			return
		}
		if h.rng.IntN(2) == 0 {
			h.say(who, turn, Settled{Request: q})
		}
	}
	if !last {
		h.say(who, turn, ToolEnded{call})
	}
}

// live makes up a life of a few turns, the last of which may still go on.
func live(rng *rand.Rand) []Observation {
	h := &history{rng: rng, now: epoch}
	r := robot(1, "c1")
	h.say(r, "", Began{})
	turns := 1 + rng.IntN(4)
	for n := range turns {
		last := n == turns-1
		turn := h.id("turn")
		h.say(r, turn, PromptTaken{})
		var children []Origin
		for range rng.IntN(4) {
			if rng.IntN(3) == 0 {
				k := r.childOf(h.id("child"))
				h.say(r, turn, ChildAnnounced{Details{Kind: "explorer"}})
				h.say(k, "", Began{Kind: "explorer"})
				children = append(children, k)
				continue
			}
			h.tool(r, turn, false)
			if len(children) > 0 {
				h.tool(children[rng.IntN(len(children))], "", false)
			}
		}
		for _, k := range children {
			h.say(k, "", Ended{agent.Finished})
		}
		switch {
		case last && rng.IntN(2) == 0:
			h.tool(r, turn, true)
		case !last && rng.IntN(4) == 0:
			// Interrupted, which this harness says nothing of.
		default:
			h.say(r, turn, TurnEnded{How: []agent.TurnState{agent.Completed, agent.Failed, agent.Interrupted}[rng.IntN(3)]})
			if rng.IntN(4) == 0 {
				h.tool(r, turn, false)
				h.say(r, turn, TurnEnded{How: agent.Completed})
			}
		}
	}
	if rng.IntN(5) == 0 {
		h.say(r, "", Ended{agent.Crashed})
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
		out = append(out, fmt.Sprintf("status %d, turn %d, tools %v, requests %d", a.Status(), e.Turn.State, e.Turn.Tools, len(e.Requests)))
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}

func deliver(t *testing.T, seed uint64, all []Observation) *Lifecycle {
	t.Helper()
	l := New()
	for i, o := range all {
		if _, err := l.Observe(o); err != nil && !errors.Is(err, ErrLate) && !errors.Is(err, ErrUnknown) {
			t.Fatalf("seed %d, observation %d, %+v: %v", seed, i, o, err)
		}
	}
	return l
}

func TestTheOrderThingsArriveInDoesNotMatter(t *testing.T) {
	seen := make(map[string]int)
	for seed := range uint64(4000) {
		rng := rand.New(rand.NewPCG(seed, 0))
		all := live(rng)
		want := showing(deliver(t, seed, all))
		seen[want]++

		// Late by up to a few seconds, and some of it twice.
		type arrival struct {
			Observation
			at time.Time
		}
		var arrivals []arrival
		for _, o := range all {
			for range 1 + rng.IntN(4)/3 {
				arrivals = append(arrivals, arrival{o, o.At.Add(time.Duration(rng.IntN(3000)) * time.Millisecond)})
			}
		}
		slices.SortStableFunc(arrivals, func(a, b arrival) int { return a.at.Compare(b.at) })
		var mixed []Observation
		for _, a := range arrivals {
			mixed = append(mixed, a.Observation)
		}
		if got := showing(deliver(t, seed, mixed)); got != want {
			var log strings.Builder
			for _, o := range mixed {
				fmt.Fprintf(&log, "%6.3f %-7s %-8s %#v\n", o.At.Sub(epoch).Seconds(), o.Turn, o.Who.Child, o.What)
			}
			t.Fatalf("seed %d: in order:\n%s\nmixed up:\n%s\narrived:\n%s", seed, want, got, log.String())
		}
	}
	if len(seen) < 5 {
		t.Errorf("only %d different outcomes, too few to tell: %v", len(seen), seen)
	}
}
