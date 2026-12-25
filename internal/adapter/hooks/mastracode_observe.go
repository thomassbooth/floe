package hooks

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// MastraInput is the part of a MastraCode hook's stdin that floe reads.
type MastraInput struct {
	Event     string `json:"hook_event_name"`
	SessionID string `json:"session_id"`
	Dir       string `json:"cwd"`
	// RunID is one per run of the agent, of which a turn can have several: a
	// question ends one, and its answer starts the next. Versions before 0.28.0
	// send none.
	RunID string `json:"run_id"`
	// Source says why a session started, in versions that do.
	Source     string `json:"source"`
	StopReason string `json:"stop_reason"`
	// Prompt is what the user typed. It comes before the run, so without its ID.
	Prompt string `json:"user_message"`
	// Ask is what kind of permission is wanted, and Decision what came of it.
	Ask        string `json:"permission_kind"`
	Decision   string `json:"decision"`
	ToolName   string `json:"tool_name"`
	ToolCallID string `json:"tool_call_id"`
	// Raw, so a tool's payload that does not fit never spoils the rest.
	ToolInput json.RawMessage `json:"tool_input"`
	AgentType string          `json:"agent_type"`
	Task      string          `json:"task"`
	IsError   bool            `json:"is_error"`
}

const (
	// mastraNoThread stands for the session until there is a conversation.
	mastraNoThread = "session-init"
	mastraApproval = "tool_approval"
)

// ParseMastraInput reads a hook's input.
func ParseMastraInput(data []byte) (MastraInput, error) {
	var in MastraInput
	if err := json.Unmarshal(data, &in); err != nil {
		return MastraInput{}, fmt.Errorf("read the hook's input: %w", err)
	}
	return in, nil
}

func readMastra(data []byte) (Report, error) {
	in, err := ParseMastraInput(data)
	if err != nil {
		return Report{}, err
	}
	return Report{Who: in.who(), Observations: MastraObservations(in), Dir: in.Dir, Call: MastraCall(in)}, nil
}

// MastraObservations is ClaudeObservations for MastraCode.
func MastraObservations(in MastraInput) []lifecycle.Observation {
	who := in.who()
	var out []lifecycle.Observation
	say := func(what lifecycle.Claim) {
		out = append(out, lifecycle.Observation{Who: who, What: what})
	}
	if in.Event == "SessionStart" {
		if in.Source == "thread_change" {
			// What the last conversation still does no hook tells.
			say(lifecycle.TurnEnded{How: agent.EndUnknown})
			say(lifecycle.Began{})
		}
		return out
	}
	if in.Event == "UserPromptSubmit" {
		sayPrompt(say, in.Prompt)
		return out
	}
	if in.RunID == "" {
		return nil // an older version, or one that runs without its screen
	}

	switch in.Event {
	case "AgentStart":
		say(lifecycle.PromptTaken{})
	case "PreToolUse":
		say(lifecycle.ToolBegan{Call: agent.ToolCallID(in.ToolName), Tool: in.ToolName})
	case "PostToolUse":
		say(lifecycle.ToolEnded{Call: agent.ToolCallID(in.ToolName)})
	case "PermissionRequest":
		kind, text := in.asks()
		say(lifecycle.Asked{Request: in.request(), Kind: kind, Text: text, Call: in.callID()})
	case "PermissionResult":
		say(lifecycle.Settled{Request: in.request()})
		if in.Decision == "dismissed" && in.Ask != mastraApproval {
			// If the user stopped the turn at its question nothing more may come,
			// and if it goes on it starts another run.
			say(lifecycle.TurnEnded{How: agent.EndUnknown})
		}
	case "SubagentStart":
		about, _, _ := strings.Cut(strings.TrimSpace(in.Task), "\n")
		say(lifecycle.ChildDescribed{Child: in.ToolCallID, Details: lifecycle.Details{Kind: in.AgentType, About: about}})
		who.Child = in.ToolCallID
		say(lifecycle.Began{Kind: in.AgentType})
	case "SubagentEnd":
		who.Child = in.ToolCallID
		how := agent.Finished
		if in.IsError {
			how = agent.Crashed
		}
		say(lifecycle.Ended{Reason: how})
	case "Interrupt":
		// A run that waits for an answer does not end as aborted.
		say(lifecycle.TurnEnded{How: agent.Interrupted})
	case "AgentEnd":
		switch in.StopReason {
		case "complete":
			say(lifecycle.TurnEnded{How: agent.Completed})
		case "aborted":
			say(lifecycle.TurnEnded{How: agent.Interrupted})
		case "error":
			say(lifecycle.TurnEnded{How: agent.Failed})
		case "suspended":
			// The turn waits for an answer, and goes on with it.
		}
	}
	return out
}

func (in MastraInput) who() lifecycle.Origin {
	who := lifecycle.Origin{Harness: harness.MastraCode}
	if in.SessionID != mastraNoThread {
		who.Conversation = in.SessionID
	}
	return who
}

// asks returns what a request for permission is about.
func (in MastraInput) asks() (agent.RequestKind, string) {
	var t struct {
		Question string `json:"question"`
		Path     string `json:"path"`
	}
	_ = json.Unmarshal(in.ToolInput, &t)
	switch in.Ask {
	case "ask_question":
		return agent.Input, t.Question
	case "plan_approval":
		return agent.Input, strings.TrimSpace("Review the plan " + t.Path)
	case "sandbox_access":
		return agent.Permission, strings.TrimSpace("MastraCode needs your permission to access " + t.Path)
	}
	return agent.Permission, "MastraCode needs your permission to use " + in.ToolName
}
