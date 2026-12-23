package lifecycle

import (
	"fmt"
	"testing"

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
	const perDay = 50
	f := start(t)
	keeper := robot(1, "keeper")
	f.see(keeper, 0, "", Began{})
	observe := func(who Origin, sec float64, what Claim) {
		if _, err := f.l.Observe(Observation{Who: who, At: at(sec), What: what}); err != nil && err != ErrLate && err != ErrUnknown {
			t.Fatal(err)
		}
	}
	for i := range 1000 {
		sec := 10 + float64(i)*day/perDay
		n := func(kind string) string { return fmt.Sprint(kind, i) }
		r := robot(10+i, n("c"))
		r.Window = n("w")
		observe(r, sec, PromptTaken{})
		observe(r.childOf("k"), sec+1, Began{})
		observe(r, sec+2, Ended{agent.Finished})
		// Ends of what never was known to run.
		observe(Origin{Process: Process{PID: 9000 + i, Started: 1}}, sec, Ended{agent.Finished})
		observe(remote(n("remote")), sec, Ended{agent.Finished})
		observe(keeper.childOf(n("lost")), sec, Ended{agent.Finished})
		observe(Origin{Window: n("gone"), Harness: "robot"}, sec, Ended{agent.Finished})
		// One conversation taken up again and again, each time by a new process.
		again := robot(5000+i, "again")
		observe(again, sec, Began{})
		observe(again, sec+1, Ended{agent.Finished})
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
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "t1", PromptTaken{})
	f.see(r, 4, "", Ended{agent.Finished})
	f.l.RetireBefore(at(10))
	f.want()
	for _, who := range []Origin{r, remote("c1"), {Window: "w1", Harness: "robot"}, r.childOf("k")} {
		f.refuse(ErrLate, who, 9, "", Began{})
	}
	// The system uses its PID again.
	again := robot(1, "c2")
	again.Process.Started = 2
	f.see(again, 11, "", Began{})
	f.want("agent-2#1 idle")

	// It does so before the old one is forgotten, too.
	f.see(Origin{Process: again.Process}, 12, "", Ended{agent.Crashed})
	third := robot(1, "c3")
	third.Process.Started = 3
	f.see(third, 13, "", Began{})
	f.refuse(ErrLate, again, 14, "t1", PromptTaken{})
	f.want("agent-2#1 exited", "agent-3#1 idle")
}

func TestAProcessThatItsAgentLeftIsRememberedToHaveEnded(t *testing.T) {
	f := start(t)
	f.see(robot(1, "c1"), 1, "", Began{})
	f.see(robot(1, "c1"), 2, "", Ended{agent.Finished})
	f.see(robot(2, "c1"), 3, "", Began{})
	f.l.RetireBefore(at(2.5)) // the agent goes on, so what it left is dropped
	if n := len(f.l.whose.seats); n != 1 {
		t.Errorf("%d seats, want the one it has", n)
	}
	f.want("agent-1#2 idle")
}

func TestALongLifeKeepsOnlyItsLastTurns(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	for i := range 2000 {
		turn := fmt.Sprint("t", i)
		f.see(r, float64(10*i), turn, PromptTaken{})
		f.see(r, float64(10*i+5), turn, TurnEnded{How: agent.Completed})
	}
	tr := f.l.turns["agent-1"]
	if len(tr.named) > maxRecent || len(tr.order) != len(tr.named) {
		t.Errorf("%d turns and %d names", len(tr.named), len(tr.order))
	}
	f.refuse(ErrLate, r, 3, "t0", ToolBegan{Call: "x"})
	f.refuse(ErrLate, r, 5, "t0", TurnEnded{How: agent.Completed})
	// The active turn stays known, whatever ends are heard of others.
	f.see(r, 30000, "last", PromptTaken{})
	for i := range 2 * maxRecent {
		f.refuse(ErrLate, r, 100, fmt.Sprint("other", i), TurnEnded{How: agent.Completed})
	}
	f.see(r, 30001, "last", TurnEnded{How: agent.Completed})
	f.want("agent-1#1 idle")
}
