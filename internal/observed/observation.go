// Package observed is the words for what is seen of an agent, or said by it:
// whose it is and what happened. Whatever observes an agent puts it in these
// words and does not say what it means; package lifecycle makes the events of
// package agent of them. It is all that those who only tell, or carry what is
// told, need to know of either.
package observed

import (
	"time"

	"github.com/thomassbooth/floe/internal/agent"
)

// Observation is one thing seen of an agent, or said by it.
type Observation struct {
	Who Origin
	// At is when it happened, not when it arrived.
	At time.Time
	// Turn is the harness's own ID for the turn of the agent in Who, or "". It
	// is never that of the agent's parent.
	Turn string
	What Claim
}

// Origin is the evidence of whose an observation is. Any of it but the harness
// can be missing.
type Origin struct {
	// Process is the harness's. Unless it is Shared, it is what tells
	// executions apart.
	Process Process
	// Shared says that Process runs several agents, as a server does, so that
	// each is told by its conversation. The end of such a process, with no
	// conversation given, is the end of them all.
	Shared bool
	// Outer are the processes Process descends from, nearest first. Without a
	// Process, one of them may be the agent, but there is no telling which.
	Outer []Process
	// Conversation is the harness's ID for it, which it never uses for another.
	// An agent with a process of its own can go from one to another, and one can
	// go on in another process.
	Conversation string
	// Child is the harness's ID for an agent that shares the process of
	// another, its lead, or "" for the lead itself. A child can have children.
	Child string
	// Parent is the harness's ID for the agent that started Child: that of
	// another child, or the Conversation for the lead. It is "" where the harness
	// does not say, and what agents say of their children has to tell.
	Parent string
	// Window is where the agent runs. Agents run by others share it.
	Window  string
	Harness string
	// Sandbox is the one that whoever says so is in, or "". Nothing that is said in one is
	// about an agent that is not, whatever conversation or process it names.
	Sandbox string
}

// Process is a process for good, as the system uses a PID again.
type Process struct {
	PID int
	// Started is when it started, in whatever measure the system has. It is
	// only ever compared.
	Started int64
}

// Known reports whether it is a process at all.
func (p Process) Known() bool { return p.PID != 0 }

// Claim is what an observation says happened. All but NowIs are for whoever
// follows an agent through its life, so that silence means nothing happened. One
// that hears only of some of it, such as the end of each turn, says NowIs.
type Claim interface {
	// Begins reports whether it is a beginning. Only those can open anything:
	// news of an end can come long after.
	Begins() bool
	// claim keeps the claims to those here, which Valid knows.
	claim()
}

// Began says an agent was seen or said to run.
type Began struct {
	// Kind and Call match a child to what its parent said of it, if known.
	Kind string
	Call agent.ToolCallID
}

// Ended says an agent is gone.
type Ended struct{ Reason agent.ExitReason }

// NowIs says what an agent does, by its own word, but not what happened. It is
// for one that reports states alone: the latest is all there is to know, and
// may be said again and again. Its children speak for themselves.
type NowIs struct {
	// Status is StatusIdle, StatusWorking or one that needs a person. An agent
	// that is gone has Ended.
	Status agent.Status
	// Text is what an agent that needs someone asks, if it says.
	Text string
}

// PromptTaken says an agent was given something to do, perhaps during a turn.
type PromptTaken struct {
	// EndUnsaid is set where the end of the turn can go without a word, as for a
	// harness that does not tell when it is interrupted.
	EndUnsaid bool
}

// Prompted says what a person last asked of an agent. It starts no turn, since a
// harness can tell of it before there is one, or of a conversation from before.
type Prompted struct{ Text string }

// TurnEnded says how a turn ended: Completed, Failed, Interrupted or EndUnknown.
type TurnEnded struct {
	How agent.TurnState
	Why string
	// Kind is that of a failure, by what the harness is sure to mean. In doubt it
	// is agent.FailureUnknown.
	Kind agent.FailureKind
	// Resets is when the limit is lifted that a failure of the kind agent.Limited
	// ran into, or zero.
	Resets time.Time
	// Said is the last thing the agent said in it, which is its answer to whoever
	// prompted it, or "" if the harness does not tell.
	Said string
	// Waits says the agent left something running that is no agent, such as a
	// command in the background, and is to go on once that ends.
	Waits bool
}

// ToolBegan says a tool call began. An ID can be used again once its call has
// ended. A harness without IDs has the tool's name as Call, and may then have
// several with the same one open: each beginning is another call, unless it is of
// the same instant, and what is asked about any of them is settled by the end of
// the last.
type ToolBegan struct {
	Call agent.ToolCallID
	Tool string
	// Mark is for a harness whose requests do not name the call they are about:
	// anything that is the same in both, such as what the tool was given.
	Mark string
}

type ToolEnded struct{ Call agent.ToolCallID }

// Asked says an agent waits for a person.
type Asked struct {
	// Request is "" if the harness does not name it.
	Request agent.RequestID
	Kind    agent.RequestKind
	Text    string
	// Call is the tool call it asks about, if known. The request is settled
	// once that ends, or all it may be where they share an ID.
	Call agent.ToolCallID
	// Mark is that of the call, where it is not named.
	Mark string
	// AnswerUnsaid is set where the answer can go without a word, as for a
	// harness that tells of nothing until the call ends.
	AnswerUnsaid bool
}

// StillWaits is a reminder that an agent, or a child of it, waits for a person.
// It adds nothing to a request that is known, whoever's that is.
type StillWaits struct {
	Kind agent.RequestKind
	Text string
}

// Settled says a person answered a request, or that it went away.
type Settled struct {
	Request agent.RequestID
	// Call is for one who knows which call the request was about but not its
	// name. The call itself goes on.
	Call      agent.ToolCallID
	Withdrawn bool
}

// NobodyWaits says that neither an agent nor a child of it waits for a person,
// as far as can be seen, but not who did before or what the answer was.
type NobodyWaits struct{}

// ChildAnnounced says an agent is about to start a child, by a tool call. It
// does not make one, as the child may never start.
type ChildAnnounced struct{ Details }

// ChildDescribed gives the details of the child with an ID, whose parent is the
// one that says so.
type ChildDescribed struct {
	Child string
	Details
}

// ChildrenLeft says which children of an agent still run. The others are gone,
// as one that is stopped may not get to say so itself. It can name children of
// theirs, but need not: those it leaves out are for their own parent to speak
// of, as long as that runs.
type ChildrenLeft struct{ Running []string }

// Details are what a parent says of a child.
type Details struct {
	// Call is the tool call that starts it, or "".
	Call  agent.ToolCallID
	Kind  string
	About string
	// Background children go on when the turn that started them ends.
	Background bool
}

func (Began) Begins() bool          { return true }
func (NowIs) Begins() bool          { return true }
func (PromptTaken) Begins() bool    { return true }
func (ToolBegan) Begins() bool      { return true }
func (Asked) Begins() bool          { return true }
func (ChildAnnounced) Begins() bool { return true }
func (Ended) Begins() bool          { return false }
func (Prompted) Begins() bool       { return false }
func (TurnEnded) Begins() bool      { return false }
func (ToolEnded) Begins() bool      { return false }
func (Settled) Begins() bool        { return false }
func (StillWaits) Begins() bool     { return false }
func (NobodyWaits) Begins() bool    { return false }
func (ChildDescribed) Begins() bool { return false }
func (ChildrenLeft) Begins() bool   { return false }

func (Began) claim()          {}
func (NowIs) claim()          {}
func (PromptTaken) claim()    {}
func (ToolBegan) claim()      {}
func (Asked) claim()          {}
func (ChildAnnounced) claim() {}
func (Ended) claim()          {}
func (Prompted) claim()       {}
func (TurnEnded) claim()      {}
func (ToolEnded) claim()      {}
func (Settled) claim()        {}
func (StillWaits) claim()     {}
func (NobodyWaits) claim()    {}
func (ChildDescribed) claim() {}
func (ChildrenLeft) claim()   {}

// Valid reports whether a claim says something that can have happened. One that
// is missing does not, nor does the zero value of one that tells how something
// ended or what an agent does, and the wire can carry either.
func Valid(what Claim) bool {
	switch what := what.(type) {
	case Ended:
		return what.Reason > agent.Running && what.Reason <= agent.ExitUnknown
	case TurnEnded:
		return what.How >= agent.Completed && what.How <= agent.EndUnknown && what.Kind.Valid()
	case NowIs:
		switch what.Status {
		case agent.StatusIdle, agent.StatusWorking, agent.StatusNeedsInput, agent.StatusNeedsPermission, agent.StatusNeedsSomeone:
			return true
		}
		return false
	case Began, PromptTaken, Prompted, ToolBegan, ToolEnded, Asked, StillWaits, Settled, NobodyWaits,
		ChildAnnounced, ChildDescribed, ChildrenLeft:
		return true
	}
	// A pointer to a claim is one as well, by its methods, and nothing takes it.
	return false
}
