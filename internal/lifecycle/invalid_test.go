package lifecycle

import (
	"errors"
	"github.com/thomassbooth/floe/internal/observed"
	"testing"

	"github.com/thomassbooth/floe/internal/agent"
)

// invalid are claims that say nothing that can have happened, as a wrong
// adapter or client could send them. The zero value of each claim that has a
// reason, a way or a status in it is among them.
func invalid() map[string]observed.Claim {
	return map[string]observed.Claim{
		"no claim":                  nil,
		"an end without a reason":   observed.Ended{},
		"an end that still runs":    observed.Ended{Reason: agent.Running},
		"an end past all reasons":   observed.Ended{Reason: agent.ExitUnknown + 1},
		"a turn's end without how":  observed.TurnEnded{},
		"a turn's end still active": observed.TurnEnded{How: agent.Active},
		"a turn's end past all":     observed.TurnEnded{How: agent.EndUnknown + 1},
		"a failure past all kinds":  observed.TurnEnded{How: agent.Failed, Kind: agent.NeedsPerson + 1},
		"a failure before all":      observed.TurnEnded{How: agent.Failed, Kind: -1},
		"a state of one gone":       observed.NowIs{},
		"a state nobody can say":    observed.NowIs{Status: agent.StatusFailed},
		"a state past all":          observed.NowIs{Status: agent.StatusIdle + 1},
		"a pointer to a claim":      &observed.Ended{Reason: agent.Finished},
		"no claim behind a pointer": (*observed.Ended)(nil),
	}
}

// A client's observations come off the wire, where a claim can be missing.
func TestAnInvalidClaimIsRefusedForAnAgentThatIsKnown(t *testing.T) {
	t.Parallel()
	for name, what := range invalid() {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			r := robot(1, "c1")
			f.see(r, 1, "", observed.Began{})
			f.see(r, 2, "t1", observed.PromptTaken{})
			f.refuse(ErrInvalid, r, 3, "t1", what)
			f.refuse(ErrInvalid, childOf(r, "k1"), 3, "", what)
			f.refuse(ErrInvalid, observed.Origin{Conversation: "c1", Harness: "robot"}, 3, "", what)
			f.want("agent-1#1 working")
		})
	}
}

func TestAnInvalidClaimStartsNoAgent(t *testing.T) {
	t.Parallel()
	for name, what := range invalid() {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			f.refuse(ErrInvalid, robot(1, "c1"), 1, "t1", what)
			f.refuse(ErrInvalid, childOf(robot(1, "c1"), "k1"), 1, "", what)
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
	t.Parallel()
	for name, end := range map[string]observed.Claim{"by its own word": observed.Ended{Reason: agent.Finished}, "by its process": observed.Ended{Reason: agent.ExitUnknown}} {
		t.Run(name, func(t *testing.T) {
			f := start(t)
			r := robot(1, "c1")
			f.see(r, 1, "", observed.Began{})
			f.see(r, 2, "t1", observed.PromptTaken{})
			f.refuse(ErrInvalid, r, 3, "", observed.Ended{})
			f.see(observed.Origin{Process: r.Process, Harness: "robot"}, 4, "", end)
			f.want("agent-1#1 exited")
		})
	}
}

// Nothing of it is kept for the turn it names, which is yet to begin.
func TestATurnStillEndsAfterAnEndThatDoesNotSayHow(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := robot(1, "c1")
	f.see(r, 1, "", observed.Began{})
	f.refuse(ErrInvalid, r, 2, "t1", observed.TurnEnded{})
	f.see(r, 3, "t1", observed.PromptTaken{})
	f.see(childOf(r, "k1"), 4, "", observed.Began{})
	f.want("agent-1#1 working", "agent-2#1 working")
	f.see(r, 5, "t1", observed.TurnEnded{How: agent.Completed})
	f.want("agent-1#1 idle", "agent-2#1 exited")
}

// Its time was kept as that of the last state said, so that all before it was late.
func TestAStateStillCountsAfterOneThatIsInvalid(t *testing.T) {
	t.Parallel()
	f := start(t)
	r := teller("robot")
	f.see(r, 1, "", observed.NowIs{Status: agent.StatusWorking})
	f.refuse(ErrInvalid, r, 3, "", observed.NowIs{Status: agent.StatusFailed})
	f.see(r, 2, "", observed.NowIs{Status: agent.StatusIdle})
	f.want("agent-1#1 idle")
}

func TestEveryValidClaimIsNotRefusedAsInvalid(t *testing.T) {
	t.Parallel()
	var valid []observed.Claim
	for reason := agent.Finished; reason <= agent.ExitUnknown; reason++ {
		valid = append(valid, observed.Ended{Reason: reason})
	}
	for how := agent.Completed; how <= agent.EndUnknown; how++ {
		valid = append(valid, observed.TurnEnded{How: how})
	}
	for kind := agent.FailureUnknown; kind <= agent.NeedsPerson; kind++ {
		valid = append(valid, observed.TurnEnded{How: agent.Failed, Kind: kind})
	}
	for _, status := range []agent.Status{agent.StatusIdle, agent.StatusWorking, agent.StatusNeedsInput, agent.StatusNeedsPermission, agent.StatusNeedsSomeone} {
		valid = append(valid, observed.NowIs{Status: status})
	}
	valid = append(valid, observed.Began{}, observed.PromptTaken{}, observed.Prompted{}, observed.ToolBegan{}, observed.ToolEnded{}, observed.Asked{}, observed.StillWaits{}, observed.Settled{}, observed.NobodyWaits{},
		observed.ChildAnnounced{}, observed.ChildDescribed{}, observed.ChildrenLeft{})
	for _, what := range valid {
		if _, err := New().Observe(observed.Observation{Who: robot(1, "c1"), At: at(1), What: what}); errors.Is(err, ErrInvalid) {
			t.Errorf("%#v is refused as invalid", what)
		}
	}
}
