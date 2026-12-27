// Package agent is floe's own model of agents and their lifecycle. It knows
// no particular program that agents run on: whatever talks to one turns what
// it says into this package's events.
//
// An agent is a logical worker. It outlasts the programs that run it, the
// windows they are in and the work it is given.
package agent

import (
	"slices"
	"time"
)

// ID names an agent for good.
type ID string

// ExecutionID names one run of an agent. An agent's runs are numbered upwards
// from 1, so one that is over can never be taken for a new one.
type ExecutionID struct {
	Agent  ID
	Number int
}

// TurnID names a turn of an execution, numbered as executions are.
type TurnID struct {
	Execution ExecutionID
	Number    int
}

type (
	// ToolCallID is unique within a turn.
	ToolCallID string
	// RequestID is unique within an execution.
	RequestID string
)

// Agent is a worker as it is now.
type Agent struct {
	ID   ID
	Name string
	// SpawnedBy is the agent that started this one, or "". It says where the
	// agent came from, not who answers for it or whose execution it runs in.
	SpawnedBy ID
	// Retired agents never run again.
	Retired bool
	// Execution is the one running, else the last.
	Execution Execution
}

// Execution is one run of an agent.
type Execution struct {
	ID ExecutionID
	// Harness is what the agent runs on. It is only a label.
	Harness string
	Inside  Place
	// Exit is Running until the execution is over.
	Exit ExitReason
	// Turn is the active one, else the last, or zero before the first.
	Turn Turn
	// Requests are those still open, oldest first.
	Requests []Request
}

// Running reports whether the execution is live.
func (e Execution) Running() bool { return e.ID.Number > 0 && e.Exit == Running }

// Place is what an execution runs inside, and ends with: another agent's
// execution or, if Turn is not 0, only that turn of it. The zero Place is an
// execution that stands on its own.
type Place struct {
	Execution ExecutionID
	Turn      int
}

// ExitReason says how an execution ended.
type ExitReason int

const (
	Running ExitReason = iota
	Finished
	Crashed
	// Stopped by someone, or along with what it ran inside.
	Stopped
	// ExitUnknown is an execution known only to have gone.
	ExitUnknown
)

// Turn is one stretch of work, until the agent rests. That it completed does
// not say that the work is done.
type Turn struct {
	Number int
	State  TurnState
	// Failure is that of a failed turn, as far as known.
	Failure Failure
	// Tools are the calls still open, oldest first.
	Tools []ToolCall
}

// TurnState is where a turn is. The zero state is that of no turn.
type TurnState int

const (
	NoTurn TurnState = iota
	Active
	Completed
	Failed
	Interrupted
	// EndUnknown is a turn known only to be over.
	EndUnknown
)

// Failure is why a turn failed.
type Failure struct {
	// Why is in the harness's words, or "".
	Why  string
	Kind FailureKind
	// Resets is when the limit of a Limited one is lifted, or zero if not known.
	Resets time.Time
}

// Equal reports whether f and o say the same about a failure.
func (f Failure) Equal(o Failure) bool {
	return f.Why == o.Why && f.Kind == o.Kind && f.Resets.Equal(o.Resets)
}

// FailureKind says what it takes for the same work to go well.
type FailureKind int

const (
	// FailureUnknown is also for what is known to be none of the others.
	FailureUnknown FailureKind = iota
	// Passing means only time, as when the model is overloaded or the network
	// is down. It is never a guess, as work can be tried again because of it.
	Passing
	// Limited means a usage limit is used up until it resets.
	Limited
	// NeedsPerson means someone has to see to the account: sign in, pay or be
	// given access.
	NeedsPerson
)

// Valid reports whether it is one of those above.
func (k FailureKind) Valid() bool { return k >= FailureUnknown && k <= NeedsPerson }

// ToolCall is one use of a tool.
type ToolCall struct {
	ID   ToolCallID
	Tool string
}

// Request is something only a person can settle.
type Request struct {
	ID   RequestID
	Kind RequestKind
	Text string
	// Turn is the number of the turn it holds up, or 0 for one made outside
	// any, such as to sign in.
	Turn int
}

// RequestKind says what a request is for.
type RequestKind int

const (
	Input RequestKind = iota + 1
	Permission
	// KindUnknown is a request known only to need a person.
	KindUnknown
)

// clone shares nothing with a that could change.
func (a Agent) clone() Agent {
	a.Execution.Turn.Tools = slices.Clone(a.Execution.Turn.Tools)
	a.Execution.Requests = slices.Clone(a.Execution.Requests)
	return a
}
