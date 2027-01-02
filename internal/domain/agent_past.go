package domain

import (
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

// PastAgents asks for what agents did of late, which comes in Result.Past.
type PastAgents struct{}

func (PastAgents) command() {}

// AgentPast is what agents did since the user was last away for a while.
type AgentPast struct {
	// From and To are when the user was away last. From is zero if they were
	// not, and To while they are.
	From, To time.Time
	Agents   []PastAgent
}

// PastAgent is what the agent in one window did, which may be gone by now.
type PastAgent struct {
	WindowInfo
	// Spans are in order. The first can have begun before From.
	Spans []AgentSpan
}

// AgentSpan is a time in which an agent did one thing, until the next begins.
type AgentSpan struct {
	At time.Time
	// State is AgentNone once the agent has gone.
	State   AgentState
	Failed  bool
	Message heard.Text
}

// CameBack tells a client that its user is back after a while in which agents
// did something.
type CameBack struct{}

func (CameBack) event() {}
