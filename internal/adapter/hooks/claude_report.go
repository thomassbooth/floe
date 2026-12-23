package hooks

import (
	"encoding/json"

	"github.com/thomassbooth/floe/internal/domain"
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
	ID          string `json:"id"`
	Type        string `json:"type"`
	Status      string `json:"status"`
	Description string `json:"description"`
	AgentType   string `json:"agent_type"`
}

// claudeStopped is what the tool that stops a background task returns.
type claudeStopped struct {
	ID   string `json:"task_id"`
	Type string `json:"task_type"`
}

// ClaudeReport turns a hook event into the reports to send, in order, leaving
// Pane, Kind and Seq to the caller. It reports false for events that say nothing.
func ClaudeReport(in ClaudeInput) ([]domain.ReportAgent, bool) {
	if in.AgentID != "" {
		return claudeSubagentReport(in)
	}
	state, ok := ClaudeState(in)
	if !ok {
		return nil, false
	}
	r := domain.ReportAgent{State: state}
	r.Call, r.CallEnded = in.call()
	if state == domain.AgentBlocked {
		r.Message = in.Message
	}
	switch in.Event {
	case "SessionStart":
		// A fresh conversation, unless this one was only compacted.
		r.NewConversation = in.Source != "compact"
		r.Replaces = in.Source == "clear" || in.Source == "resume"
	case "PreToolUse":
		if isClaudeAgentTool(in.ToolName) {
			t := in.toolInput()
			return []domain.ReportAgent{r, {Task: &domain.TaskReport{
				Kind: t.SubagentType, Description: t.Description, State: domain.AgentWorking,
			}}}, true
		}
	case "PostToolUse":
		if isClaudeAgentTool(in.ToolName) {
			if task, ok := claudeAgentLaunched(in); ok {
				return []domain.ReportAgent{{Task: task}}, true
			}
		}
		if id, ok := in.stoppedAgent(); ok {
			return []domain.ReportAgent{r, {Task: &domain.TaskReport{ID: id, State: domain.AgentIdle}}}, true
		}
	case "Stop":
		r.Settled, r.Running = in.runningSubagents()
	}
	return []domain.ReportAgent{r}, true
}

// claudeSubagentReport leaves the parent agent's state as it was.
func claudeSubagentReport(in ClaudeInput) ([]domain.ReportAgent, bool) {
	task := domain.TaskReport{ID: in.AgentID, Kind: in.AgentType, State: domain.AgentWorking}
	switch in.Event {
	case "SubagentStart":
		// It can arrive before the hook that says which subagent has this ID,
		// and going by the kind alone would list one twice or mix two up.
		return nil, false
	case "PreToolUse":
	case "PostToolUse", "PostToolUseFailure":
		// A subagent that hands back a report stops before that tool call
		// is said to be done.
		task.Trailing = true
	case "SubagentStop":
		task.State = domain.AgentIdle
	case "Notification":
		state, ok := ClaudeState(in)
		if !ok || state != domain.AgentBlocked {
			return nil, false
		}
		task.State, task.Message = domain.AgentBlocked, in.Message
	default:
		return nil, false
	}
	r := domain.ReportAgent{Task: &task}
	r.Call, r.CallEnded = in.call()
	return []domain.ReportAgent{r}, true
}

// isClaudeAgentTool also accepts Task, the Agent tool's old name.
func isClaudeAgentTool(name string) bool { return name == "Agent" || name == "Task" }

// claudeAgentLaunched matters for background subagents, which only now say
// their ID. Without an ID floe could not tell which subagent it is about.
func claudeAgentLaunched(in ClaudeInput) (*domain.TaskReport, bool) {
	var res claudeAgentResult
	if json.Unmarshal(in.ToolResponse, &res) != nil || res.AgentID == "" {
		return nil, false
	}
	t := in.toolInput()
	task := &domain.TaskReport{ID: res.AgentID, Kind: t.SubagentType, Description: t.Description}
	if task.Kind == "" {
		task.Kind = res.AgentType
	}
	if task.Description == "" {
		task.Description = res.Description
	}
	switch res.Status {
	case "completed":
		// SubagentStop says this too, but only to hooks installed since
		// floe listened for it.
		task.State = domain.AgentIdle
	case "async_launched":
		task.State, task.Trailing, task.Background = domain.AgentWorking, true, true
	default:
		return nil, false
	}
	return task, true
}

// stoppedAgent returns the ID of the subagent that a call stopped. Claude Code
// runs no SubagentStop for it.
func (in ClaudeInput) stoppedAgent() (string, bool) {
	var res claudeStopped
	if in.Event != "PostToolUse" || in.ToolName != "TaskStop" || json.Unmarshal(in.ToolResponse, &res) != nil {
		return "", false
	}
	return res.ID, res.Type == "local_agent" && res.ID != ""
}

// runningSubagents reports false when an older Claude Code does not say.
func (in ClaudeInput) runningSubagents() (bool, []domain.TaskReport) {
	if in.BackgroundTasks == nil {
		return false, nil
	}
	var tasks []claudeBackgroundTask
	if json.Unmarshal(in.BackgroundTasks, &tasks) != nil {
		return false, nil
	}
	var running []domain.TaskReport
	for _, t := range tasks {
		if t.Type == "subagent" && t.Status == "running" && t.ID != "" {
			running = append(running, domain.TaskReport{
				ID: t.ID, Kind: t.AgentType, Description: t.Description, State: domain.AgentWorking, Background: true,
			})
		}
	}
	return true, running
}

func (in ClaudeInput) toolInput() claudeTool {
	var t claudeTool
	_ = json.Unmarshal(in.ToolInput, &t)
	return t
}
