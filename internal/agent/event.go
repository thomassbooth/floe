package agent

// Event is something that happened to an agent. None sets a status, which
// follows from what the events leave open.
type Event interface{ event() }

// AgentStarted brings in a new agent with its first execution.
type AgentStarted struct {
	Execution ExecutionID
	Name      string
	SpawnedBy ID
	Harness   string
	Inside    Place
}

// ExecutionStarted runs a known agent again. Only send it where that is known
// to be the same worker, never because it looks alike.
type ExecutionStarted struct {
	Execution ExecutionID
	Harness   string
	Inside    Place
}

// ExecutionExited ends an execution and everything inside it.
type ExecutionExited struct {
	Execution ExecutionID
	Reason    ExitReason
}

// AgentRetired says an agent that is not running never will again.
type AgentRetired struct {
	Agent ID
}

type TurnStarted struct {
	Turn TurnID
}

// TurnCompleted says the agent came to rest by itself.
type TurnCompleted struct {
	Turn TurnID
}

type TurnFailed struct {
	Turn TurnID
	Why  string
}

type TurnInterrupted struct {
	Turn TurnID
}

// TurnOver says a turn is over, but not how it ended. One of the others can
// still follow to say so.
type TurnOver struct {
	Turn TurnID
}

type ToolStarted struct {
	Turn TurnID
	Call ToolCall
}

type ToolEnded struct {
	Turn TurnID
	Call ToolCallID
}

// InputRequested says the agent waits for a person to tell it something.
type InputRequested struct {
	Execution ExecutionID
	// Turn is the number of the active turn, or 0 outside any.
	Turn    int
	Request RequestID
	Text    string
}

// PermissionRequested says the agent waits for a person to allow something.
type PermissionRequested struct {
	Execution ExecutionID
	// Turn is the number of the active turn, or 0 outside any.
	Turn    int
	Request RequestID
	Text    string
}

// AttentionRequested says the agent waits for a person, but not what for.
type AttentionRequested struct {
	Execution ExecutionID
	// Turn is the number of the active turn, or 0 outside any.
	Turn    int
	Request RequestID
	Text    string
}

// RequestResolved says a person settled a request, whatever the answer.
type RequestResolved struct {
	Execution ExecutionID
	Request   RequestID
}

// RequestWithdrawn says a request went away without an answer.
type RequestWithdrawn struct {
	Execution ExecutionID
	Request   RequestID
}

// RequestClosed says a request is no longer open, but not whether anyone
// answered it.
type RequestClosed struct {
	Execution ExecutionID
	Request   RequestID
}

func (AgentStarted) event()        {}
func (AgentRetired) event()        {}
func (ExecutionStarted) event()    {}
func (ExecutionExited) event()     {}
func (TurnStarted) event()         {}
func (TurnCompleted) event()       {}
func (TurnFailed) event()          {}
func (TurnInterrupted) event()     {}
func (TurnOver) event()            {}
func (ToolStarted) event()         {}
func (ToolEnded) event()           {}
func (InputRequested) event()      {}
func (PermissionRequested) event() {}
func (AttentionRequested) event()  {}
func (RequestResolved) event()     {}
func (RequestWithdrawn) event()    {}
func (RequestClosed) event()       {}
