package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// stepJSON is a line of agent events --steps --json. Only these have an event.
type stepJSON struct {
	Time    time.Time `json:"time"`
	Event   string    `json:"event"`
	Target  string    `json:"target,omitempty"`
	Session string    `json:"session,omitempty"`
	Window  int       `json:"window,omitempty"`
	Pane    int       `json:"pane,omitempty"`
	// Agent is missing from steps_lost alone.
	Agent   *stepAgentJSON `json:"agent,omitempty"`
	Turn    string         `json:"turn,omitempty"`
	Call    string         `json:"call,omitempty"`
	Tool    string         `json:"tool,omitempty"`
	Request string         `json:"request,omitempty"`
	// Kind is what an asked wants: input, permission or unknown.
	Kind string `json:"kind,omitempty"`
	How  string `json:"how,omitempty"`
	// One of these is the step's text, by what happened.
	Why         string `json:"why,omitempty"`
	Message     string `json:"message,omitempty"`
	Description string `json:"description,omitempty"`
}

type stepAgentJSON struct {
	ID     string `json:"id"`
	Kind   string `json:"kind,omitempty"`
	Parent string `json:"parent,omitempty"`
	// Subagent is the id that list --json gives it under subagents.
	Subagent string `json:"subagent,omitempty"`
}

func toStepJSON(s domain.AgentStep, now time.Time) stepJSON {
	if s.What == domain.StepsLost {
		return stepJSON{Time: now, Event: string(s.What)}
	}
	out := stepJSON{
		Time: s.At, Event: string(s.What),
		Agent: &stepAgentJSON{ID: s.Agent, Kind: s.Kind, Parent: s.Parent, Subagent: s.Subagent},
		Turn:  s.Turn, Call: s.Call, Tool: s.Tool, Request: s.Request, Kind: s.Asks, How: s.How,
	}
	if s.Pane != 0 {
		out.Target, out.Session, out.Window, out.Pane = s.Target(), s.SessionName, int(s.Window), int(s.Pane)
	}
	switch s.What {
	case domain.StepAsked:
		out.Message = s.Text
	case domain.StepChildStarted:
		out.Description = s.Text
	default:
		out.Why = s.Text
	}
	return out
}

func stepLine(s domain.AgentStep, now time.Time) string {
	if s.What == domain.StepsLost {
		return now.Format("15:04:05") + " " + string(s.What)
	}
	target, who := "-", orDash(s.Kind)
	if s.Pane != 0 {
		target = s.Target()
	}
	switch {
	case s.Subagent != "":
		who += "/" + s.Subagent
	case s.Parent != "":
		who += "/" + s.Agent
	}
	words := []string{s.At.Local().Format("15:04:05"), target, who, string(s.What)}
	for _, w := range []string{s.Tool, s.Asks, s.How, s.Text} {
		if w != "" {
			words = append(words, w)
		}
	}
	return strings.Join(words, " ")
}

func printStep(w io.Writer, s domain.AgentStep, asJSON bool, now time.Time) error {
	if asJSON {
		return json.NewEncoder(w).Encode(toStepJSON(s, now))
	}
	_, err := fmt.Fprintln(w, stepLine(s, now))
	return err
}
