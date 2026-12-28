package service

import (
	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
)

// agentTurn is a turn of an agent in a conversation, which is "" if it does not tell.
type agentTurn struct {
	id           agent.TurnID
	conversation string
}

// sameAgent reports whether now is a turn of the same agent in the same conversation,
// which it may have told only since.
func (t agentTurn) sameAgent(now agentTurn) bool {
	return now.id.Execution.Agent == t.id.Execution.Agent && (now.conversation == t.conversation || t.conversation == "")
}

// turn is the last one of the agent shown in a pane.
func (a *agentService) turn(pane domain.PaneID) agentTurn {
	lead := a.lead(pane)
	known, _ := a.life.life.Agent(lead)
	return agentTurn{
		id:           agent.TurnID{Execution: agent.ExecutionID{Agent: lead, Number: known.Execution.ID.Number}, Number: known.Execution.Turn.Number},
		conversation: a.life.life.Conversation(lead),
	}
}

// waits reports whether the agent shown in a pane rests only until something
// that it left running ends.
func (a *agentService) waits(pane domain.PaneID) bool {
	lead := a.lead(pane)
	return lead != "" && a.life.life.Waits(lead)
}

// interrupted reports whether the last turn of the agent shown in a pane was
// cut short by someone.
func (a *agentService) interrupted(pane domain.PaneID) bool {
	lead := a.lead(pane)
	if lead == "" {
		return false
	}
	known, ok := a.life.life.Agent(lead)
	return ok && known.Execution.Turn.State == agent.Interrupted
}
