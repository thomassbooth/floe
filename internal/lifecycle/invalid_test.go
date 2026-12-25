package lifecycle

import (
	"errors"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
)

// invalid are claims that say nothing that can have happened, as a wrong
// adapter or client could send them. The zero value of each claim that has a
// reason, a way or a status in it is among them.
func invalid() map[string]Claim {
	return map[string]Claim{
		"no claim":                  nil,
		"an end without a reason":   Ended{},
		"an end that still runs":    Ended{Reason: agent.Running},
		"an end past all reasons":   Ended{Reason: agent.ExitUnknown + 1},
		"a turn's end without how":  TurnEnded{},
		"a turn's end still active": TurnEnded{How: agent.Active},
		"a turn's end past all":     TurnEnded{How: agent.EndUnknown + 1},
		"a state of one gone":       NowIs{},
		"a state nobody can say":    NowIs{Status: agent.StatusFailed},
		"a state past all":          NowIs{Status: agent.StatusIdle + 1},
		"a pointer to a claim":      &Ended{Reason: agent.Finished},
		"no claim behind a pointer": (*Ended)(nil),
	}
}

// A client's observations come off the wire, where a claim can be missing.
func TestAnInvalidClaimIsRefusedForAnAgentThatIsKnown(t *testing.T) {
	for name, what := range invalid() {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			r := robot(1, "c1")
			f.see(r, 1, "", Began{})
			f.see(r, 2, "t1", PromptTaken{})
			f.refuse(ErrInvalid, r, 3, "t1", what)
			f.refuse(ErrInvalid, r.childOf("k1"), 3, "", what)
			f.refuse(ErrInvalid, Origin{Conversation: "c1", Harness: "robot"}, 3, "", what)
			f.want("agent-1#1 working")
		})
	}
}

func TestAnInvalidClaimStartsNoAgent(t *testing.T) {
	for name, what := range invalid() {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			f.refuse(ErrInvalid, robot(1, "c1"), 1, "t1", what)
			f.refuse(ErrInvalid, robot(1, "c1").childOf("k1"), 1, "", what)
			f.want()
			for what, n := range f.l.remembered() {
				if n > 0 {
					t.Fatalf("%d %s are remembered", n, what)
				}
			}
		})
	}
}

// Its process was taken for gone, so that all that came later was late.
func TestAnAgentStillEndsAfterAnEndWithoutAReason(t *testing.T) {
	for name, end := range map[string]Claim{"by its own word": Ended{Reason: agent.Finished}, "by its process": Ended{Reason: agent.ExitUnknown}} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			r := robot(1, "c1")
			f.see(r, 1, "", Began{})
			f.see(r, 2, "t1", PromptTaken{})
			f.refuse(ErrInvalid, r, 3, "", Ended{})
			f.see(Origin{Process: r.Process, Harness: "robot"}, 4, "", end)
			f.want("agent-1#1 exited")
		})
	}
}

// Nothing of it is kept for the turn it names, which is yet to begin.
func TestATurnStillEndsAfterAnEndThatDoesNotSayHow(t *testing.T) {
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "", Began{})
	f.refuse(ErrInvalid, r, 2, "t1", TurnEnded{})
	f.see(r, 3, "t1", PromptTaken{})
	f.see(r.childOf("k1"), 4, "", Began{})
	f.want("agent-1#1 working", "agent-2#1 working")
	f.see(r, 5, "t1", TurnEnded{How: agent.Completed})
	f.want("agent-1#1 idle", "agent-2#1 exited")
}

// Its time was kept as that of the last state said, so that all before it was late.
func TestAStateStillCountsAfterOneThatIsInvalid(t *testing.T) {
	f := start(t)
	r := teller("robot")
	f.see(r, 1, "", NowIs{Status: agent.StatusWorking})
	f.refuse(ErrInvalid, r, 3, "", NowIs{Status: agent.StatusFailed})
	f.see(r, 2, "", NowIs{Status: agent.StatusIdle})
	f.want("agent-1#1 idle")
}

func TestEveryValidClaimIsNotRefusedAsInvalid(t *testing.T) {
	var valid []Claim
	for reason := agent.Finished; reason <= agent.ExitUnknown; reason++ {
		valid = append(valid, Ended{Reason: reason})
	}
	for how := agent.Completed; how <= agent.EndUnknown; how++ {
		valid = append(valid, TurnEnded{How: how})
	}
	for _, status := range []agent.Status{agent.StatusIdle, agent.StatusWorking, agent.StatusNeedsInput, agent.StatusNeedsPermission, agent.StatusNeedsSomeone} {
		valid = append(valid, NowIs{Status: status})
	}
	valid = append(valid, Began{}, PromptTaken{}, Prompted{}, ToolBegan{}, ToolEnded{}, Asked{}, StillWaits{}, Settled{}, NobodyWaits{},
		ChildAnnounced{}, ChildDescribed{}, ChildrenLeft{})
	for _, what := range valid {
		if _, err := New().Observe(Observation{Who: robot(1, "c1"), At: at(1), What: what}); errors.Is(err, ErrInvalid) {
			t.Errorf("%#v is refused as invalid", what)
		}
	}
}
