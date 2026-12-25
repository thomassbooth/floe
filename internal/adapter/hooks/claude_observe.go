package hooks

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

type claudeTool struct {
	Description  string `json:"description"`
	SubagentType string `json:"subagent_type"`
	Background   bool   `json:"run_in_background"`
}

// claudeAgentResult is a finished foreground or launched background subagent.
type claudeAgentResult struct {
	Status      string `json:"status"`
	AgentID     string `json:"agentId"`
	AgentType   string `json:"agentType"`
	Description string `json:"description"`
}

type claudeBackgroundTask struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Status string `json:"status"`
}

// claudeStopped is what the tool that stops a background task returns.
type claudeStopped struct {
	ID   string `json:"task_id"`
	Type string `json:"task_type"`
}

// ClaudeObservations puts a hook event in the words of an agent's lifecycle, in
// order, leaving the time, the process and the window to the caller. It is
// about what happened alone: a hook that says how things are now, such as that
// Claude Code still sits at its prompt, says nothing here.
func ClaudeObservations(in ClaudeInput) []lifecycle.Observation {
	who := in.who()
	turn := in.PromptID
	if in.AgentID != "" {
		turn = ""
	}
	var out []lifecycle.Observation
	say := func(what lifecycle.Claim) {
		out = append(out, lifecycle.Observation{Who: who, Turn: turn, What: what})
	}
	sayOfChild := func(id string, what lifecycle.Claim) {
		child := who
		child.Child = id
		out = append(out, lifecycle.Observation{Who: child, What: what})
	}

	switch in.Event {
	case "PreToolUse":
		say(lifecycle.ToolBegan{Call: in.callID(), Tool: in.ToolName, Mark: in.callMark()})
		switch {
		case in.ToolName == claudeAsks:
			say(lifecycle.Asked{Kind: agent.Input, Text: in.question(), Call: in.callID()})
		case isClaudeAgentTool(in.ToolName):
			say(lifecycle.ChildAnnounced{Details: in.childDetails(claudeAgentResult{})})
		}
		return out
	case "PostToolUse", "PostToolUseFailure":
		if res, ok := in.agentResult(); ok {
			d := in.childDetails(res)
			switch res.Status {
			case "async_launched":
				d.Background = true
				say(lifecycle.ChildDescribed{Child: res.AgentID, Details: d})
				sayOfChild(res.AgentID, lifecycle.Began{Kind: d.Kind, Call: d.Call})
			case "completed":
				sayOfChild(res.AgentID, lifecycle.Ended{Reason: agent.Finished})
				say(lifecycle.ChildDescribed{Child: res.AgentID, Details: d})
			}
		}
		if id, ok := in.stoppedAgent(); ok {
			sayOfChild(id, lifecycle.Ended{Reason: agent.Stopped})
		}
		say(lifecycle.ToolEnded{Call: in.callID()})
		if in.AgentID == "" {
			// What is only known from a notification, such as a server's form or a
			// command that wants the network, names no call, so the end of one has to
			// settle it. Those notifications are never known to be a subagent's.
			say(lifecycle.Settled{Call: in.callID()})
		}
		return out
	case "PermissionRequest":
		if in.ToolName == claudeAsks {
			// Its question is known from the call.
			say(lifecycle.StillWaits{Kind: agent.Input, Text: in.question()})
			return out
		}
		say(lifecycle.Asked{Kind: agent.Permission, Text: "Claude needs your permission to use " + in.ToolName, Mark: in.callMark()})
		return out
	case "Notification":
		// These come once a dialog has waited for some seconds, and do not say
		// so if it is a subagent's.
		switch in.NotificationType {
		case "permission_prompt":
			say(lifecycle.StillWaits{Kind: agent.Permission, Text: in.Message})
		case "elicitation_dialog", "elicitation_url_dialog":
			say(lifecycle.StillWaits{Kind: agent.Input, Text: in.Message})
		case "":
			// Older versions have only the message.
			if strings.Contains(in.Message, "permission") {
				say(lifecycle.StillWaits{Kind: agent.Permission, Text: in.Message})
			}
		}
		return out
	}

	if in.AgentID != "" {
		switch in.Event {
		case "SubagentStart":
			say(lifecycle.Began{Kind: in.AgentType})
		case "SubagentStop":
			say(lifecycle.Ended{Reason: agent.Finished})
		}
		return out
	}
	switch in.Event {
	case "SessionStart":
		say(lifecycle.Began{})
	case "UserPromptSubmit":
		say(lifecycle.PromptTaken{})
		sayPrompt(say, in.Prompt)
	case "Stop":
		if running, known := in.runningSubagents(); known {
			say(lifecycle.ChildrenLeft{Running: running})
		}
		say(lifecycle.TurnEnded{How: agent.Completed, Said: in.LastMessage})
	case "StopFailure":
		say(lifecycle.TurnEnded{How: agent.Failed, Why: cmp.Or(in.LastMessage, in.Error)})
	case "Interrupt":
		say(lifecycle.TurnEnded{How: agent.Interrupted})
	case "SessionEnd":
		turn = "" // it has an ID that no turn had
		if in.Reason == "clear" || in.Reason == "resume" {
			// Another conversation takes over in the same process.
			say(lifecycle.TurnEnded{How: agent.Interrupted})
		} else {
			say(lifecycle.Ended{Reason: agent.Finished})
		}
	}
	return out
}

func (in ClaudeInput) who() lifecycle.Origin {
	return lifecycle.Origin{Harness: harness.Claude, Conversation: in.SessionID, Child: in.AgentID}
}

// claudeAsks is the tool that asks the user a question.
const claudeAsks = "AskUserQuestion"

// callID is the tool's name for versions that send no ID.
func (in ClaudeInput) callID() agent.ToolCallID {
	return agent.ToolCallID(cmp.Or(in.ToolUseID, in.ToolName))
}

// callMark is what a request for permission has in common with its call, as it
// does not have the call's ID. It is a hash, as a call can hold a whole file.
func (in ClaudeInput) callMark() string {
	sum := sha256.Sum256(append([]byte(in.ToolName+" "), in.ToolInput...))
	return hex.EncodeToString(sum[:8])
}

func (in ClaudeInput) question() string {
	var t claudeCallInput
	if json.Unmarshal(in.ToolInput, &t) != nil || len(t.Questions) == 0 {
		return ""
	}
	return t.Questions[0].Question
}

// agentResult reports false for all but what the Agent tool returned, to the
// main agent or to a subagent that has its own.
func (in ClaudeInput) agentResult() (claudeAgentResult, bool) {
	var res claudeAgentResult
	if !isClaudeAgentTool(in.ToolName) || json.Unmarshal(in.ToolResponse, &res) != nil {
		return claudeAgentResult{}, false
	}
	return res, res.AgentID != ""
}

func (in ClaudeInput) childDetails(res claudeAgentResult) lifecycle.Details {
	t := in.toolInput()
	return lifecycle.Details{
		Call: in.callID(), Kind: cmp.Or(t.SubagentType, res.AgentType),
		About: cmp.Or(t.Description, res.Description), Background: t.Background,
	}
}

// isClaudeAgentTool also accepts Task, the Agent tool's old name.
func isClaudeAgentTool(name string) bool { return name == "Agent" || name == "Task" }

// stoppedAgent returns the ID of the subagent that a call stopped. Claude Code
// runs no SubagentStop for it.
func (in ClaudeInput) stoppedAgent() (string, bool) {
	var res claudeStopped
	if in.Event != "PostToolUse" || in.ToolName != "TaskStop" || json.Unmarshal(in.ToolResponse, &res) != nil {
		return "", false
	}
	return res.ID, res.Type == "local_agent" && res.ID != ""
}

// runningSubagents returns the IDs of those in the background. It reports false
// when an older Claude Code does not say.
func (in ClaudeInput) runningSubagents() (ids []string, known bool) {
	var tasks []claudeBackgroundTask
	if in.BackgroundTasks == nil || json.Unmarshal(in.BackgroundTasks, &tasks) != nil {
		return nil, false
	}
	for _, t := range tasks {
		if t.Type == "subagent" && t.Status == "running" && t.ID != "" {
			ids = append(ids, t.ID)
		}
	}
	return ids, true
}

func (in ClaudeInput) toolInput() claudeTool {
	var t claudeTool
	_ = json.Unmarshal(in.ToolInput, &t)
	return t
}
