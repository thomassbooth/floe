package hooks

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/observed"
)

// CodexInput is the part of a Codex hook's stdin that floe reads.
type CodexInput struct {
	Event string `json:"hook_event_name"`
	// LastMessage comes with Stop.
	LastMessage string `json:"last_assistant_message"`
	SessionID   string `json:"session_id"`
	// Source is why a session starts, such as "resume".
	Source string `json:"source"`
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
	// PermissionMode is "bypassPermissions" where Codex may ask nobody.
	PermissionMode string `json:"permission_mode"`
	// Request and Status come with PostModelRequest: which kind of request to
	// the model it was, and "completed", "failed" or "cancelled".
	Request string `json:"kind"`
	Status  string `json:"status"`
}

type codexToolInput struct {
	Command string `json:"command"`
	// Message is what a subagent is to do, and Target the one to close.
	Message string `json:"message"`
	Target  string `json:"target"`
	// TaskName and AgentType are the short name and the role of a subagent.
	// Only the second version of the tools for subagents has a name.
	TaskName  string `json:"task_name"`
	AgentType string `json:"agent_type"`
	// Targets are the subagents to wait for.
	Targets []string `json:"targets"`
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
	r := Report{Who: in.who(), Observations: CodexObservations(in), Call: CodexCall(in)}
	if in.Event == "SessionStart" && in.AgentID == "" && startsWithoutNote(in.Source) {
		r.Context = claudeNote()
	}
	return r, nil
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
func CodexObservations(in CodexInput) []observed.Observation {
	who := in.who()
	var out []observed.Observation
	say := func(what observed.Claim) {
		out = append(out, observed.Observation{Who: who, Turn: in.TurnID, What: what})
	}

	switch in.Event {
	case "SessionStart":
		say(observed.Began{})
	case "SubagentStart":
		say(observed.Began{Kind: in.AgentType})
	case "UserPromptSubmit":
		say(observed.PromptTaken{})
		if in.AgentID == "" {
			sayPrompt(say, in.Prompt)
		}
	case "PreToolUse":
		say(observed.ToolBegan{Call: in.callID(), Tool: in.ToolName, Mark: in.callMark()})
		if in.calls("spawn_agent") {
			say(observed.ChildAnnounced{Details: in.childDetails()})
		}
	case "PermissionRequest":
		// It runs before Codex's own reviewer decides, which nothing here tells
		// from a person. Only where no person may be asked is it known to be
		// the reviewer, and a dialog that shows after all is seen on the screen.
		if in.PermissionMode == "bypassPermissions" {
			break
		}
		say(observed.Asked{Kind: agent.Permission, Text: "Codex needs your permission to use " + in.ToolName, Mark: in.callMark(), AnswerUnsaid: true})
	case "PostToolUse":
		if id := in.spawned(); id != "" {
			say(observed.ChildDescribed{Child: id, Details: in.childDetails()})
		}
		// No SubagentStop comes of these.
		ended := func(id string, how agent.ExitReason) {
			child := who
			child.Child = id
			out = append(out, observed.Observation{Who: child, What: observed.Ended{Reason: how}})
		}
		if id := in.toolInput().Target; id != "" && in.calls("close_agent") {
			ended(id, agent.Stopped)
		}
		for _, w := range in.waited() {
			ended(w.id, w.how)
		}
		say(observed.ToolEnded{Call: in.callID()})
	case "PostModelRequest":
		// No hook runs when a turn fails, and a request that failed may be made
		// again, so from here on only the screen tells whether the turn goes on.
		if in.Status == "failed" && in.AgentID == "" && in.Request != "background_compaction" {
			say(observed.PromptTaken{EndUnsaid: true})
		}
	case "SubagentStop":
		// It can be given more to do, which brings it back.
		say(observed.Ended{Reason: agent.Finished})
	case "Stop":
		say(observed.TurnEnded{How: agent.Completed, Said: in.LastMessage})
	case "Interrupt":
		say(observed.TurnEnded{How: agent.Interrupted})
	case "SessionEnd":
		// One comes for each conversation there was, and may not be of the
		// last. When Codex itself ends is for its process to say.
		say(observed.TurnEnded{How: agent.Interrupted})
	}
	return out
}

func (in CodexInput) who() observed.Origin {
	return observed.Origin{Harness: harness.Codex, Conversation: in.SessionID, Child: in.AgentID}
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
// started it ends. Its kind is the role it was asked to have, which its own
// hooks name too.
func (in CodexInput) childDetails() observed.Details {
	t := in.toolInput()
	about, _, _ := strings.Cut(strings.TrimSpace(t.Message), "\n")
	return observed.Details{Call: in.callID(), Kind: strings.TrimSpace(t.AgentType), About: cmp.Or(about, t.TaskName), Background: true}
}

type codexWaited struct {
	id  string
	how agent.ExitReason
}

// waited returns the subagents that a call to wait for some found to be gone
// for good, in the order they were asked for. One that completed says so
// itself, and one that was interrupted is not in the answer. The second version
// of the tool names none.
func (in CodexInput) waited() []codexWaited {
	var text string
	var res struct {
		Status map[string]json.RawMessage `json:"status"`
	}
	if !in.calls("wait_agent") || json.Unmarshal(in.ToolResponse, &text) != nil || json.Unmarshal([]byte(text), &res) != nil {
		return nil
	}
	targets := in.toolInput().Targets
	var out []codexWaited
	for name, status := range res.Status {
		// An agent can be listed by a path instead of its ID, which says whose
		// the status is only if no other was waited for.
		id := name
		if !slices.Contains(targets, name) {
			if len(targets) != 1 || len(res.Status) != 1 {
				continue
			}
			id = targets[0]
		}
		if how, gone := codexGone(status); gone {
			out = append(out, codexWaited{id, how})
		}
	}
	slices.SortFunc(out, func(a, b codexWaited) int {
		return cmp.Compare(slices.Index(targets, a.id), slices.Index(targets, b.id))
	})
	return out
}

// codexGone reads the status of a subagent: a word, or for one that failed
// {"errored": why}.
func codexGone(status json.RawMessage) (agent.ExitReason, bool) {
	var word string
	var with map[string]json.RawMessage
	switch {
	case json.Unmarshal(status, &word) == nil:
		switch word {
		case "shutdown":
			return agent.Stopped, true
		case "not_found":
			return agent.ExitUnknown, true
		}
	case json.Unmarshal(status, &with) == nil:
		if _, failed := with["errored"]; failed {
			return agent.Crashed, true
		}
	}
	return 0, false
}
