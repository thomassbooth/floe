package lifecycle

import (
	"errors"
	"fmt"
	"github.com/thomassbooth/floe/internal/observed"
	"slices"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
)

const day = 24 * 60 * 60.0

func (l *Lifecycle) remembered() map[string]int {
	c := l.whose
	return map[string]int{
		"runs": len(c.runs), "seats": len(c.seats), "conversations": len(c.conversations), "children": len(c.children),
		"gone": len(c.gone), "closed": len(c.closed), "lost": len(c.lost), "left": len(c.left),
		"turns": len(l.turns), "announced": len(l.announced), "details": len(l.details),
	}
}

func TestWhatIsLongOverIsNotKept(t *testing.T) {
	t.Parallel()
	const perDay = 50
	f := start(t)
	keeper := robot(1, "keeper")
	f.see(keeper, 0, "", observed.Began{})
	observe := func(who observed.Origin, sec float64, what observed.Claim) {
		if _, err := f.l.Observe(observed.Observation{Who: who, At: at(sec), What: what}); err != nil && err != ErrLate && err != ErrUnknown {
			t.Fatal(err)
		}
	}
	for i := range 1000 {
		sec := 10 + float64(i)*day/perDay
		n := func(kind string) string { return fmt.Sprint(kind, i) }
		r := robot(10+i, n("c"))
		r.Window = n("w")
		observe(r, sec, observed.PromptTaken{})
		observe(childOf(r, "k"), sec+1, observed.Began{})
		observe(r, sec+2, observed.Ended{Reason: agent.Finished})
		// Ends of what never was known to run.
		observe(observed.Origin{Process: observed.Process{PID: 9000 + i, Started: 1}}, sec, observed.Ended{Reason: agent.Finished})
		observe(remote(n("remote")), sec, observed.Ended{Reason: agent.Finished})
		observe(childOf(keeper, n("lost")), sec, observed.Ended{Reason: agent.Finished})
		observe(observed.Origin{Window: n("gone"), Harness: "robot"}, sec, observed.Ended{Reason: agent.Finished})
		// One conversation taken up again and again, each time by a new process.
		again := robot(5000+i, "again")
		observe(again, sec, observed.Began{})
		observe(again, sec+1, observed.Ended{Reason: agent.Finished})
		f.l.RetireBefore(at(sec - day))
	}
	for what, n := range f.l.remembered() {
		if n > 4*perDay+20 {
			t.Errorf("%d %s are remembered", n, what)
		}
	}
	for i := range 1000 {
		if _, kept := f.l.Agent(agent.ID(fmt.Sprintf("agent-%d", 5+i))); kept && i < 900 {
			t.Fatalf("agent-%d is kept", 5+i)
		}
	}
}

func TestWhatIsForgottenStaysGone(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", observed.PromptTaken{})
	f.see(r, 4, "", observed.Ended{Reason: agent.Finished})
	f.l.RetireBefore(at(10))
	f.want()
	for _, who := range []observed.Origin{r, remote("c1"), {Window: "w1", Harness: "robot"}, childOf(r, "k")} {
		f.refuse(ErrLate, who, 9, "", observed.Began{})
	}
	// The system uses its PID again.
	again := robot(1, "c2")
	again.Process.Started = 2
	f.see(again, 11, "", observed.Began{})
	f.want("agent-2#1 idle")

	// It does so before the old one is forgotten, too.
	f.see(observed.Origin{Process: again.Process}, 12, "", observed.Ended{Reason: agent.Crashed})
	third := robot(1, "c3")
	third.Process.Started = 3
	f.see(third, 13, "", observed.Began{})
	f.refuse(ErrLate, again, 14, "t1", observed.PromptTaken{})
	f.want("agent-2#1 exited", "agent-3#1 idle")
}

func TestALongLifeKeepsOnlyItsLastTurns(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	for i := range 2000 {
		turn := fmt.Sprint("t", i)
		f.see(r, float64(10*i), turn, observed.PromptTaken{})
		f.see(r, float64(10*i+5), turn, observed.TurnEnded{How: agent.Completed})
	}
	tr := f.l.turns["agent-1"]
	if len(tr.named) > maxRecent || len(tr.order) != len(tr.named) {
		t.Errorf("%d turns and %d names", len(tr.named), len(tr.order))
	}
	f.refuse(ErrLate, r, 3, "t0", observed.ToolBegan{Call: "x"})
	f.refuse(ErrLate, r, 5, "t0", observed.TurnEnded{How: agent.Completed})
	// The active turn stays known, whatever ends are heard of others.
	f.see(r, 30000, "last", observed.PromptTaken{})
	for i := range 2 * maxRecent {
		f.refuse(ErrLate, r, 100, fmt.Sprint("other", i), observed.TurnEnded{How: agent.Completed})
	}
	f.see(r, 30001, "last", observed.TurnEnded{How: agent.Completed})
	f.want("agent-1#1 idle")
}

func TestAWindowHasOnlySoMuchGoingOnAtOnce(t *testing.T) {
	t.Parallel()
	begins := map[string]func(n int) (child string, what observed.Claim){
		"children": func(n int) (string, observed.Claim) { return fmt.Sprint("k", n), observed.Began{} },
		"calls": func(n int) (string, observed.Claim) {
			return "", observed.ToolBegan{Call: agent.ToolCallID(fmt.Sprint("k", n)), Tool: "x"}
		},
		"questions": func(n int) (string, observed.Claim) {
			return "", observed.Asked{Request: agent.RequestID(fmt.Sprint("k", n)), Kind: agent.Input}
		},
	}
	for name, begin := range begins {
		l, at := New(), time.Unix(1000, 0)
		l.Bound(func(window string) int { return map[string]int{"1": 5}[window] }, alone)
		say := func(window, child string, what observed.Claim) error {
			at = at.Add(time.Second)
			_, err := l.Observe(observed.Observation{At: at, What: what, Who: observed.Origin{Window: window, Harness: "h", Conversation: "c" + window, Child: child}})
			return err
		}
		for _, window := range []string{"1", "2"} {
			if err := errors.Join(say(window, "", observed.Began{}), say(window, "", observed.PromptTaken{})); err != nil {
				t.Fatal(err)
			}
			for n := range 10 {
				child, what := begin(n)
				var want error
				if window == "1" && n >= 4 { // besides the agent itself
					want = ErrFull
				}
				if err := say(window, child, what); !errors.Is(err, want) {
					t.Errorf("%s: number %d in window %s: %v, want %v", name, n, window, err, want)
				}
			}
		}
		// What is there goes on, and its end makes room.
		if err := errors.Join(say("1", "", observed.TurnEnded{How: agent.Completed}), say("1", "", observed.NobodyWaits{})); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if name == "children" {
			if err := say("1", "k0", observed.Ended{Reason: agent.Finished}); err != nil && !errors.Is(err, ErrLate) {
				t.Error(err)
			}
		}
		if err := say("1", "", observed.PromptTaken{}); err != nil {
			t.Fatal(err)
		}
		child, what := begin(20)
		if err := say("1", child, what); err != nil {
			t.Errorf("%s: nothing fits though others ended: %v", name, err)
		}
	}
}

func TestTrimForgetsThoseOfOneWindowThatEndedFirst(t *testing.T) {
	t.Parallel()
	l, at := New(), time.Unix(1000, 0)
	process := make(map[string]observed.Process)
	say := func(window, conversation string, what observed.Claim) {
		at = at.Add(time.Second)
		if _, err := l.Observe(observed.Observation{At: at, What: what, Who: observed.Origin{Window: window, Harness: "h", Conversation: conversation, Process: process[conversation]}}); err != nil {
			t.Fatal(err)
		}
	}
	for i, c := range []string{"a", "b", "c"} {
		process[c], process["other "+c] = observed.Process{PID: 10 + i}, observed.Process{PID: 20 + i}
		say("1", c, observed.Began{})
		say("2", "other "+c, observed.Began{})
	}
	for _, c := range []string{"b", "a"} {
		say("1", c, observed.Ended{Reason: agent.Finished})
		say("2", "other "+c, observed.Ended{Reason: agent.Finished})
	}
	l.Trim([]string{"1"}, 1)
	var left []string
	for id := range l.whose.runs {
		left = append(left, l.Conversation(id))
	}
	slices.Sort(left)
	if want := []string{"a", "c", "other a", "other b", "other c"}; !slices.Equal(left, want) {
		t.Errorf("left are %q, want %q", left, want)
	}
	if len(l.whose.closed) != 0 {
		t.Errorf("it remembers %v", l.whose.closed)
	}
}

func TestEndsWithoutABeginningAreRememberedForAWhile(t *testing.T) {
	t.Parallel()
	// All of them where any number can go on at once, and else only the last.
	for most, want := range map[int]int{0: 3 * maxRecent, 50: maxRecent} {
		remembersLost(t, most, want)
	}
}

func remembersLost(t *testing.T, most, want int) {
	t.Helper()
	l, at := New(), time.Unix(1000, 0)
	l.Bound(func(string) int { return most }, alone)
	who := observed.Origin{Window: "1", Harness: "h", Conversation: "c"}
	_, _ = l.Observe(observed.Observation{At: at, Who: who, What: observed.Began{}})
	for n := range 3 * maxRecent {
		who.Child = fmt.Sprint("k", n)
		_, _ = l.Observe(observed.Observation{At: at.Add(time.Second), Who: who, What: observed.Ended{Reason: agent.Finished}})
	}
	for _, r := range l.whose.lost {
		if len(r.ended) != want || len(r.order) != want {
			t.Errorf("with a bound of %d it remembers %d of them", most, len(r.ended))
		}
	}
	if _, err := l.Observe(observed.Observation{At: at, Who: who, What: observed.Began{}}); !errors.Is(err, ErrLate) {
		t.Errorf("the last began late: %v", err)
	}
}

func TestOnlyWhereSoManyCanGoOnAreCallsThatAreOverForgotten(t *testing.T) {
	t.Parallel()
	for most, forgets := range map[int]bool{0: false, 50: true} {
		l := New()
		l.Bound(func(string) int { return most }, alone)
		who := observed.Origin{Window: "1", Harness: "h", Conversation: "c"}
		for _, what := range []observed.Claim{observed.Began{}, observed.PromptTaken{}} {
			if _, err := l.Observe(observed.Observation{At: time.Unix(1000, 0), Who: who, What: what}); err != nil {
				t.Fatal(err)
			}
		}
		a, _ := l.agents.Agent(l.In("1")[0])
		turn := agent.TurnID{Execution: a.Execution.ID, Number: a.Execution.Turn.Number}
		first := agent.ToolStarted{Turn: turn, Call: agent.ToolCall{ID: "0", Tool: "x"}}
		for n := range maxOver + 1 {
			id := agent.ToolCallID(fmt.Sprint(n))
			_, began := l.agents.Apply(agent.ToolStarted{Turn: turn, Call: agent.ToolCall{ID: id, Tool: "x"}})
			_, ended := l.agents.Apply(agent.ToolEnded{Turn: turn, Call: id})
			if err := errors.Join(began, ended); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := l.agents.Apply(first); (err == nil) != forgets {
			t.Errorf("with a bound of %d the first call begins again with %v", most, err)
		}
	}
}

func alone(window string) []string { return []string{window} }
