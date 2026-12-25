package hooks

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// KimiInput is the part of a Kimi Code hook's stdin that floe reads.
type KimiInput struct {
	Event     string `json:"hook_event_name"`
	Response  string `json:"response_text"`
	SessionID string `json:"session_id"`
	Dir       string `json:"cwd"`
	Client    string `json:"client_type"`
	// AgentID is "main" or that of a subagent, and "" for what is about the
	// whole session.
	AgentID string `json:"agent_id"`
	// TurnID counts the turns of that agent. Tool calls and failures leave it out.
	TurnID *int `json:"turn_id"`
	// Prompt is what a turn started with, and PromptFrom is "user" for a person's.
	Prompt     string `json:"prompt"`
	PromptFrom string `json:"origin_kind"`
	// Raw, so a tool's payload that does not fit never spoils the rest.
	ToolName   string          `json:"tool_name"`
	ToolCallID string          `json:"tool_call_id"`
	ToolInput  json.RawMessage `json:"tool_input"`
	ToolOutput json.RawMessage `json:"tool_output"`
	// Display is what a request for permission shows of the call.
	Display json.RawMessage `json:"display"`
	// Error is why a tool call failed, and ErrorMessage why a turn did.
	Error        json.RawMessage `json:"error"`
	ErrorMessage string          `json:"error_message"`
}

const (
	kimiMain = "main"
	kimiAsks = "AskUserQuestion"
	kimiTask = "Agent"
)

type kimiToolInput struct {
	Description  string `json:"description"`
	SubagentType string `json:"subagent_type"`
	InBackground bool   `json:"run_in_background"`
	// Resume is the ID of a subagent to give more to do.
	Resume string `json:"resume"`
	// Background is a question that nobody waits for.
	Background bool `json:"background"`
	Questions  []struct {
		Question string `json:"question"`
	} `json:"questions"`
}

// ParseKimiInput reads a hook's input.
func ParseKimiInput(data []byte) (KimiInput, error) {
	var in KimiInput
	if err := json.Unmarshal(data, &in); err != nil {
		return KimiInput{}, fmt.Errorf("read the hook's input: %w", err)
	}
	return in, nil
}

func readKimi(data []byte) (Report, error) {
	in, err := ParseKimiInput(data)
	if err != nil {
		return Report{}, err
	}
	r := Report{Who: in.who(), Observations: KimiObservations(in), Call: KimiCall(in)}
	if in.AgentID == kimiMain {
		r.Dir = in.Dir
	}
	return r, nil
}

// KimiObservations is ClaudeObservations for Kimi Code.
func KimiObservations(in KimiInput) []lifecycle.Observation {
	who, turn := in.who(), ""
	switch in.Event {
	case "TurnStarted", "Stop", "Interrupt":
		// The rest of a turn does not all have it, and has to fit together.
		if in.TurnID != nil && in.AgentID == kimiMain {
			turn = fmt.Sprint(*in.TurnID)
		}
	}
	var out []lifecycle.Observation
	say := func(what lifecycle.Claim) {
		out = append(out, lifecycle.Observation{Who: who, Turn: turn, What: what})
	}
	if in.AgentID == "" {
		// Older versions leave it out everywhere, and then there is no telling a
		// subagent's end from that of the turn.
		if in.Event == "SessionEnd" {
			// Another session can follow in the same process.
			say(lifecycle.TurnEnded{How: agent.Interrupted})
		}
		return out
	}
	// A subagent is over once its turn is. It can be given more to do, which
	// brings it back.
	ended := func(as lifecycle.TurnEnded, child agent.ExitReason) {
		if who.Child != "" {
			say(lifecycle.Ended{Reason: child})
		} else {
			say(as)
		}
	}
	call := agent.ToolCallID(in.ToolCallID)

	switch in.Event {
	case "TurnStarted":
		if who.Child != "" {
			say(lifecycle.Began{})
		} else {
			say(lifecycle.PromptTaken{})
			if in.PromptFrom == "user" {
				sayPrompt(say, in.Prompt)
			}
		}
	case "PreToolUse":
		say(lifecycle.ToolBegan{Call: call, Tool: in.ToolName})
		t := in.toolInput()
		switch {
		case in.ToolName == kimiAsks && !t.Background && len(t.Questions) > 0:
			say(lifecycle.Asked{Kind: agent.Input, Text: t.Questions[0].Question, Call: call})
		case in.ToolName == kimiTask && t.Resume != "":
			say(lifecycle.ChildDescribed{Child: strings.TrimSpace(t.Resume), Details: in.childDetails()})
		case in.ToolName == kimiTask:
			say(lifecycle.ChildAnnounced{Details: in.childDetails()})
		}
	case "PermissionRequest":
		say(lifecycle.Asked{Kind: agent.Permission, Text: "Kimi needs your permission to use " + in.ToolName, Call: call})
	case "PermissionResult":
		say(lifecycle.Settled{Call: call})
	case "PostToolUse", "PostToolUseFailure":
		if id, background := in.spawned(); id != "" {
			d := in.childDetails()
			d.Background = background
			say(lifecycle.ChildDescribed{Child: id, Details: d})
		}
		say(lifecycle.ToolEnded{Call: call})
	case "Stop":
		ended(lifecycle.TurnEnded{How: agent.Completed, Said: in.Response}, agent.Finished)
	case "StopFailure":
		ended(lifecycle.TurnEnded{How: agent.Failed, Why: in.ErrorMessage}, agent.Crashed)
	case "Interrupt":
		ended(lifecycle.TurnEnded{How: agent.Interrupted}, agent.Stopped)
	}
	return out
}

func (in KimiInput) who() lifecycle.Origin {
	who := lifecycle.Origin{Harness: harness.Kimi, Conversation: in.SessionID}
	if in.AgentID != kimiMain {
		who.Child = in.AgentID
	}
	return who
}

func (in KimiInput) toolInput() kimiToolInput {
	var t kimiToolInput
	_ = json.Unmarshal(in.ToolInput, &t)
	return t
}

func (in KimiInput) childDetails() lifecycle.Details {
	t := in.toolInput()
	return lifecycle.Details{
		Call: agent.ToolCallID(in.ToolCallID), Kind: t.SubagentType, About: t.Description, Background: t.InBackground,
	}
}

// spawned returns the ID of the subagent that a call ran, or "", and whether it
// goes on in the background. The call's result has both at its top, as text.
func (in KimiInput) spawned() (id string, background bool) {
	var text string
	var failed struct {
		Message string `json:"message"`
	}
	if in.ToolName != kimiTask {
		return "", false
	}
	if json.Unmarshal(in.ToolOutput, &text) != nil && json.Unmarshal(in.Error, &failed) == nil {
		text = failed.Message
	}
	for line := range strings.Lines(text) {
		key, value, _ := strings.Cut(strings.TrimSpace(line), ": ")
		switch key {
		case "":
			return id, background
		case "agent_id":
			id = value
		case "status":
			background = value == "running"
		}
	}
	return id, background
}
