package hooks

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// CodexInput is the part of a Codex hook's stdin that floe reads.
type CodexInput struct {
	Event string `json:"hook_event_name"`
	// LastMessage comes with Stop.
	LastMessage string `json:"last_assistant_message"`
	SessionID   string `json:"session_id"`
	// Dir is where a tool would work, which can differ from call to call.
	Dir string `json:"cwd"`
	// TurnID is that of the agent the hook is about, a subagent included.
	TurnID string `json:"turn_id"`
	// AgentID and AgentType are empty for the main agent.
	AgentID   string `json:"agent_id"`
	AgentType string `json:"agent_type"`
	Prompt    string `json:"prompt"`
	// Raw, so a tool's payload that does not fit never spoils the rest.
	ToolName     string          `json:"tool_name"`
	ToolUseID    string          `json:"tool_use_id"`
	ToolInput    json.RawMessage `json:"tool_input"`
	ToolResponse json.RawMessage `json:"tool_response"`
}

type codexToolInput struct {
	Command string `json:"command"`
	// Message is what a subagent is to do, and Target the one to close.
	Message string `json:"message"`
	Target  string `json:"target"`
}

// ParseCodexInput reads a hook's input.
func ParseCodexInput(data []byte) (CodexInput, error) {
	var in CodexInput
	if err := json.Unmarshal(data, &in); err != nil {
		return CodexInput{}, fmt.Errorf("read the hook's input: %w", err)
	}
	return in, nil
}

func readCodex(data []byte) (Report, error) {
	in, err := ParseCodexInput(data)
	if err != nil {
		return Report{}, err
	}
	return Report{Who: in.who(), Observations: CodexObservations(in), Call: CodexCall(in)}, nil
}

// CodexCall is ClaudeCall for Codex. floe can answer only for commands. What
// asks about a patch shows its files but not the changes.
func CodexCall(in CodexInput) *domain.ToolCall {
	if in.Event != "PreToolUse" || in.ToolName != "Bash" || in.ToolUseID == "" || len(in.ToolInput) > maxCallText {
		return nil
	}
	command := in.toolInput().Command
	if command == "" {
		return nil
	}
	return &domain.ToolCall{ID: in.ToolUseID, Action: domain.CallRun, Dir: in.Dir, New: command}
}

// CodexObservations is ClaudeObservations for Codex.
func CodexObservations(in CodexInput) []lifecycle.Observation {
	who := in.who()
	var out []lifecycle.Observation
	say := func(what lifecycle.Claim) {
		out = append(out, lifecycle.Observation{Who: who, Turn: in.TurnID, What: what})
	}

	switch in.Event {
	case "SessionStart":
		say(lifecycle.Began{})
	case "SubagentStart":
		say(lifecycle.Began{Kind: in.AgentType})
	case "UserPromptSubmit":
		say(lifecycle.PromptTaken{})
		if in.AgentID == "" {
			sayPrompt(say, in.Prompt)
		}
	case "PreToolUse":
		say(lifecycle.ToolBegan{Call: in.callID(), Tool: in.ToolName, Mark: in.callMark()})
		if in.calls("spawn_agent") {
			say(lifecycle.ChildAnnounced{Details: in.childDetails()})
		}
	case "PermissionRequest":
		say(lifecycle.Asked{Kind: agent.Permission, Text: "Codex needs your permission to use " + in.ToolName, Mark: in.callMark()})
	case "PostToolUse":
		if id := in.spawned(); id != "" {
			say(lifecycle.ChildDescribed{Child: id, Details: in.childDetails()})
		}
		if id := in.toolInput().Target; id != "" && in.calls("close_agent") {
			// No SubagentStop comes of it.
			child := who
			child.Child = id
			out = append(out, lifecycle.Observation{Who: child, What: lifecycle.Ended{Reason: agent.Stopped}})
		}
		say(lifecycle.ToolEnded{Call: in.callID()})
	case "SubagentStop":
		// It can be given more to do, which brings it back.
		say(lifecycle.Ended{Reason: agent.Finished})
	case "Stop":
		say(lifecycle.TurnEnded{How: agent.Completed, Said: in.LastMessage})
	case "Interrupt":
		say(lifecycle.TurnEnded{How: agent.Interrupted})
	case "SessionEnd":
		// One comes for each conversation there was, and may not be of the
		// last. When Codex itself ends is for its process to say.
		say(lifecycle.TurnEnded{How: agent.Interrupted})
	}
	return out
}

func (in CodexInput) who() lifecycle.Origin {
	return lifecycle.Origin{Harness: harness.Codex, Conversation: in.SessionID, Child: in.AgentID}
}

// calls allows for the namespace that some tool names have in front.
func (in CodexInput) calls(tool string) bool { return strings.HasSuffix(in.ToolName, tool) }

func (in CodexInput) callID() agent.ToolCallID {
	return agent.ToolCallID(cmp.Or(in.ToolUseID, in.ToolName))
}

func (in CodexInput) toolInput() codexToolInput {
	var t codexToolInput
	_ = json.Unmarshal(in.ToolInput, &t)
	return t
}

// callMark is what a request for permission has in common with its call: the
// command, as the request has more in its input, but not the call's ID.
func (in CodexInput) callMark() string {
	what := []byte(in.toolInput().Command)
	if len(what) == 0 {
		what = in.ToolInput
	}
	sum := sha256.Sum256(append([]byte(in.ToolName+" "), what...))
	return hex.EncodeToString(sum[:8])
}

// spawned returns the ID of the subagent that a call started, or "". The
// response is JSON within a JSON string.
func (in CodexInput) spawned() string {
	var text string
	var res struct {
		AgentID string `json:"agent_id"`
	}
	if !in.calls("spawn_agent") || json.Unmarshal(in.ToolResponse, &text) != nil || json.Unmarshal([]byte(text), &res) != nil {
		return ""
	}
	return res.AgentID
}

// childDetails are of a subagent, which always goes on when the turn that
// started it ends.
func (in CodexInput) childDetails() lifecycle.Details {
	about, _, _ := strings.Cut(strings.TrimSpace(in.toolInput().Message), "\n")
	return lifecycle.Details{Call: in.callID(), About: about, Background: true}
}
