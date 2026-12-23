package agent

import "slices"

// Status is what one agent is doing, whatever others inside its execution do.
type Status int

const (
	// StatusExited means no execution is live, not that the agent is gone:
	// another can bring it back unless it is retired.
	StatusExited Status = iota
	StatusNeedsPermission
	StatusNeedsInput
	// StatusNeedsSomeone means it waits for a person, but not what for.
	StatusNeedsSomeone
	StatusWorking
	// StatusFailed means its last turn failed.
	StatusFailed
	StatusIdle
)

// Status is worked out from what is open, so the two can never disagree.
func (a Agent) Status() Status {
	e := a.Execution
	asks := func(k RequestKind) bool {
		return slices.ContainsFunc(e.Requests, func(r Request) bool { return r.Kind == k })
	}
	switch {
	case !e.Running():
		return StatusExited
	case asks(Permission):
		return StatusNeedsPermission
	case asks(Input):
		return StatusNeedsInput
	case len(e.Requests) > 0:
		return StatusNeedsSomeone
	case e.Turn.State == Active:
		return StatusWorking
	case e.Turn.State == Failed:
		return StatusFailed
	}
	return StatusIdle
}

// TeamStatus is what a team is doing: an agent, its lead, and every agent
// whose live execution runs inside the lead's. Who spawned whom plays no part.
type TeamStatus struct {
	State TeamState
	// Needs are the open requests a waiting team waits for, the lead's first.
	Needs []Need
}

// TeamState has no failure: that of a member is for its lead to deal with, and
// the lead's own shows in its Status.
type TeamState int

const (
	TeamExited TeamState = iota
	TeamWaiting
	TeamWorking
	TeamAtRest
)

// Need is a request and who makes it.
type Need struct {
	Agent   ID
	Request Request
}

// TeamStatus works out what lead's team is doing.
func (r *Roster) TeamStatus(lead ID) TeamStatus {
	first, ok := r.running(lead)
	if !ok {
		return TeamStatus{State: TeamExited}
	}
	team := TeamStatus{State: TeamAtRest}
	members := []*record{first}
	for i := 0; i < len(members); i++ {
		e := members[i].agent.Execution
		for _, q := range e.Requests {
			team.Needs = append(team.Needs, Need{Agent: e.ID.Agent, Request: q})
		}
		if e.Turn.State == Active {
			team.State = TeamWorking
		}
		members = append(members, r.inside(e.ID)...)
	}
	if len(team.Needs) > 0 {
		team.State = TeamWaiting
	}
	return team
}
