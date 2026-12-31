package observed

import (
	"time"

	"github.com/thomassbooth/floe/internal/agent"
)

// Standing is how it stands with an agent that runs, for whoever goes on observing it
// from there: who it is and what is open, but not what is over. Its IDs are floe's own.
type Standing struct {
	Agent     agent.ID
	Execution int
	Name      string
	Inside    agent.Place
	Who       Origin
	// Lead is the agent whose process a child shares, and Parent whose child it is.
	Lead, Parent agent.ID
	// Details are what was said of a child.
	Details Details
	Tells   Tells
	// Turn is the last one, or one with the number 0 if it had none.
	Turn     StandingTurn
	Tools    []OpenTool
	Requests []OpenRequest
	// Answered is when a request was last settled, and Said when the agent last said
	// what it does.
	Answered, Said time.Time
	Prompt         LastPrompt
	// Made counts the IDs that were made up for its calls and requests.
	Made int
}

// Tells is what an agent has been known to tell of itself.
type Tells struct {
	Events, EndsUnsaid, AnswersUnsaid, Work, Rest, Requests bool
}

// StandingTurn is a turn that goes on or was the last.
type StandingTurn struct {
	Number int
	State  agent.TurnState
	// Failure is why one that failed did.
	Failure agent.Failure
	// Name is the harness's ID for it, and Conversation that of what it is in.
	Name, Conversation string
	// Lively is when something last began in it, and Ended when the last that is over
	// ended.
	Lively, Ended time.Time
	Waits         bool
}

// OpenTool is a call that goes on. Tool, Call and the marks are the harness's words.
type OpenTool struct {
	ID, Call agent.ToolCallID
	Tool     string
	Marks    []string
	Began    time.Time
}

// OpenRequest is what an agent still waits for.
type OpenRequest struct {
	ID    agent.RequestID
	Asked Asked
	At    time.Time
	// Seen is set for one that only a look at the window told of, and InTurn for one that
	// ends with the turn.
	Seen, InTurn bool
}

// LastPrompt is what a person last asked of an agent.
type LastPrompt struct {
	Text, Conversation string
	At                 time.Time
}
