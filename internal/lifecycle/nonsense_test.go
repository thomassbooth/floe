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

// nonsense is an observation that need not agree with any other, as an adapter
// that is wrong could make it.
func nonsense(rng *rand.Rand, now float64) observed.Observation {
	pick := func(of ...string) string { return of[rng.IntN(len(of))] }
	maybe := func() bool { return rng.IntN(2) == 0 }
	who := observed.Origin{Harness: pick("robot", "robot", "", "android"), Window: pick("w1", "w1", "w2", ""), Conversation: pick("", "c1", "c2", "c3")}
	if rng.IntN(3) > 0 {
		who.Process = pid(1 + rng.IntN(3))
	} else if maybe() {
		who.Outer = []observed.Process{pid(1 + rng.IntN(3)), pid(1 + rng.IntN(3))}
	}
	who.Shared = rng.IntN(6) == 0
	if who.Child = pick("", "", "k1", "k2", "k3"); who.Child != "" {
		who.Parent = pick("", "", "k1", "k2", "k3", "c1")
	}
	tool := pick("shell", "read")
	call := agent.ToolCallID(pick("x", "y", tool))
	details := observed.Details{Call: call, Kind: pick("", "explorer"), Background: maybe()}
	claims := []observed.Claim{
		observed.Began{}, observed.Began{Kind: "explorer", Call: call}, observed.Ended{Reason: agent.ExitReason(1 + rng.IntN(4))},
		observed.Prompted{Text: "Fix it"}, observed.PromptTaken{EndUnsaid: maybe()}, observed.TurnEnded{How: agent.TurnState(2 + rng.IntN(4))},
		observed.ToolBegan{Call: call, Tool: tool, Mark: pick("", "m")}, observed.ToolEnded{Call: call},
		observed.Asked{Request: agent.RequestID(pick("", "q")), Kind: agent.RequestKind(1 + rng.IntN(3)), Call: agent.ToolCallID(pick("", "x", "shell")), Mark: pick("", "m")},
		observed.StillWaits{Kind: agent.Permission}, observed.NobodyWaits{},
		observed.Settled{Request: agent.RequestID(pick("", "q")), Call: agent.ToolCallID(pick("", "x")), Withdrawn: maybe()},
		observed.ChildAnnounced{Details: details}, observed.ChildDescribed{Child: pick("k1", "k2", "k3"), Details: details},
		observed.ChildrenLeft{Running: []string{pick("k1", "k2")}}, observed.NowIs{Status: agent.Status(1 + rng.IntN(6))},
	}
	return observed.Observation{Who: who, At: at(now + float64(rng.IntN(9)-6)), Turn: pick("", "", "t1", "t2", "t3"), What: claims[rng.IntN(len(claims))]}
}

// TestNoNonsenseHangsOrStaysForGood has all kinds of claims contradict each
// other. Whatever came of it, the next turn that ends leaves nobody at work who
// is waited for.
func TestNoNonsenseHangsOrStaysForGood(t *testing.T) {
	t.Parallel()
	const steps = 150
	done, looks := make(chan string, 1), make(chan struct{})
	go func() {
		rested := 0
		for seed := range uint64(500) {
			n, wrong := bearNonsense(seed, steps)
			if wrong != "" {
				done <- wrong
				return
			}
			rested += n
			looks <- struct{}{}
		}
		if rested < 1000 {
			done <- fmt.Sprintf("only %d agents came to rest, too few to tell", rested)
		}
		close(done)
	}()
	for seed := 0; ; seed++ {
		select {
		case <-looks:
		case wrong := <-done:
			if wrong != "" {
				t.Fatal(wrong)
			}
			return
		case <-time.After(20 * time.Second):
			t.Fatalf("seed %d hangs", seed)
		}
	}
}

func bearNonsense(seed uint64, steps int) (rested int, wrong string) {
	rng := rand.New(rand.NewPCG(seed, 7))
	l := New()
	var log strings.Builder
	fail := func(format string, args ...any) (int, string) {
		return 0, fmt.Sprintf("seed %d: %s, after\n%s", seed, fmt.Sprintf(format, args...), log.String())
	}
	defer func() {
		if p := recover(); p != nil {
			rested, wrong = fail("panic: %v", p)
		}
	}()
	for i := range steps {
		o := nonsense(rng, float64(i))
		fmt.Fprintf(&log, "%v %+v %q %#v\n", o.At.Sub(epoch).Seconds(), o.Who, o.Turn, o.What)
		if _, err := l.Observe(o); err != nil && !errors.Is(err, ErrLate) && !errors.Is(err, ErrUnknown) && !errors.Is(err, ErrInvalid) &&
			!errors.Is(err, agent.ErrDiffers) { // one call with two tools
			return fail("%v", err)
		}
		if id := loops(l); id != "" {
			return fail("%s is its own ancestor", id)
		}
		if wrong := mislaid(l); wrong != "" {
			return fail("%s", wrong)
		}
		if rng.IntN(40) == 0 {
			l.RetireBefore(at(float64(i - 20)))
		}
	}
	later := float64(steps + 100)
	for _, a := range l.Agents() {
		r := l.whose.runs[a.ID]
		if r.isChild() || r.over {
			continue
		}
		who := l.Origin(a.ID)
		who.Harness = r.harness
		if _, err := l.Observe(observed.Observation{Who: who, At: at(later), What: observed.PromptTaken{}}); err != nil || !l.turns[a.ID].lively.Equal(at(later)) {
			continue // it cannot be told from another in its window or conversation
		}
		if _, err := l.Observe(observed.Observation{Who: who, At: at(later + 1), What: observed.TurnEnded{How: agent.Interrupted}}); err != nil {
			return fail("the turn of %s does not end: %v", a.ID, err)
		}
		rested++
		for _, id := range l.Children(a.ID) {
			if waitedFor(l, id, a.ID) {
				return fail("%s still runs though %s rests", id, a.ID)
			}
		}
		if l.Status(a.ID) == agent.StatusWorking {
			return fail("%s still works", a.ID)
		}
	}
	return rested, ""
}

// mislaid compares what is found by window and by team with what going through all agents finds.
func mislaid(l *Lifecycle) string {
	all := func(which func(*run) bool) (out []agent.ID) {
		for _, id := range l.agents.Live() {
			if which(l.whose.runs[id]) {
				out = append(out, id)
			}
		}
		return out
	}
	for _, w := range []string{"w1", "w2", ""} {
		if got, want := l.AllIn(w), all(func(r *run) bool { return r.window == w }); !slices.Equal(got, want) {
			return fmt.Sprintf("in window %q are %q, want %q", w, got, want)
		}
	}
	for _, a := range l.Agents() {
		below := all(func(r *run) bool { return l.whose.under(r, a.ID) })
		if got := l.Children(a.ID); !slices.Equal(got, below) {
			return fmt.Sprintf("the children of %s are %q, want %q", a.ID, got, below)
		}
		if got := all(func(r *run) bool { return l.IsChild(r.id.Agent, a.ID) }); !slices.Equal(got, below) {
			return fmt.Sprintf("%q say that they are children of %s, want %q", got, a.ID, below)
		}
	}
	return ""
}

// waitedFor reports whether nothing between a child and its lead is in the background.
func waitedFor(l *Lifecycle, id, lead agent.ID) bool {
	for ; id != lead; id = l.whose.runs[id].inside.Execution.Agent {
		if l.Details(id).Background {
			return false
		}
	}
	return true
}

// loops returns an agent that is below itself, or "".
func loops(l *Lifecycle) agent.ID {
	for id, r := range l.whose.runs {
		seen := make(map[agent.ID]bool)
		for ; r != nil && r.isChild(); r = l.whose.runs[r.parent] {
			if seen[r.id.Agent] {
				return id
			}
			seen[r.id.Agent] = true
		}
	}
	return ""
}
