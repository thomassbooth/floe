package domain

import "time"

// StepKind says what happened in an AgentStep. Scripts go by these words.
type StepKind string

const (
	StepAgentStarted StepKind = "agent_started"
	StepAgentEnded   StepKind = "agent_ended"
	// StepChildStarted and StepChildEnded are of an agent that another one runs.
	StepChildStarted StepKind = "child_started"
	StepChildEnded   StepKind = "child_ended"
	StepTurnStarted  StepKind = "turn_started"
	// StepTurnEnded can come twice for a turn: first without knowing how it
	// ended, then to say so.
	StepTurnEnded   StepKind = "turn_ended"
	StepToolStarted StepKind = "tool_started"
	StepToolEnded   StepKind = "tool_ended"
	StepAsked       StepKind = "asked"
	StepSettled     StepKind = "settled"
	// StepsLost stands where steps are missing, as the client did not keep up.
	StepsLost StepKind = "steps_lost"
)

// AgentStep is one thing that happened to an agent. Only clients that sent
// FollowSteps get it. Each counts, so a newer one never replaces an older one, and
// they come in the order floe learned of them, which need not be that of At.
type AgentStep struct {
	What StepKind
	// At is when it happened.
	At          time.Time
	SessionName string
	Window      WindowID
	Pane        PaneID
	// Kind is what the agent runs on, as Agent.Kind.
	Kind string
	// Agent is floe's own ID for it, and Parent that of the agent that runs it,
	// if any. An ID is never used for another agent while the server runs.
	Agent, Parent string
	// Subagent is the ID of a subagent, as Subagent.ID.
	Subagent string
	// Turn is unique to the agent, Call within the turn, and Request to the agent.
	Turn, Call, Request string
	Tool                string
	// Asks is what is asked for: input, permission or unknown.
	Asks string
	// How says how a turn or an agent ended or a request was settled.
	How string
	// Text is what is asked, why a turn failed or what a subagent is to do.
	Text string
}

const maxStepID = 128

// Clean bounds what the agent put in the step, as it does for windows.
func (s AgentStep) Clean() AgentStep {
	s.Kind = CleanAgentText(s.Kind, maxAgentKind)
	s.Subagent = CleanAgentText(s.Subagent, maxSubagentID)
	s.Call = CleanAgentText(s.Call, maxStepID)
	s.Request = CleanAgentText(s.Request, maxStepID)
	s.Tool = CleanAgentText(s.Tool, maxStepID)
	s.Text = CleanAgentText(s.Text, maxAgentMessage)
	return s
}

// Target names the step's window for the CLI, as WindowInfo.Target does.
func (s AgentStep) Target() string {
	return WindowInfo{SessionName: s.SessionName, Window: s.Window}.Target()
}

// MaxStepsQueued bounds the steps kept for a client that is slow to read them.
const MaxStepsQueued = 1024

// IsStep reports whether ev is one of those that MaxStepsQueued is for.
func IsStep(ev Event) bool {
	_, ok := ev.(AgentStep)
	return ok
}
