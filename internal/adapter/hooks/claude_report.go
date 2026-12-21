package hooks

import (
	"encoding/json"

	"github.com/thomassbooth/floe/internal/domain"
)

// claudeTool is the part of the Agent tool's input that floe reads to
// learn about a subagent it starts.
type claudeTool struct {
	Description  string `json:"description"`
	SubagentType string `json:"subagent_type"`
}

// claudeAgentResult is what the Agent tool returns: a finished subagent
// when it ran in the foreground, or the one it just launched in the
// background.
type claudeAgentResult struct {
	Status      string `json:"status"`
	AgentID     string `json:"agentId"`
	AgentType   string `json:"agentType"`
	Description string `json:"description"`
}

// claudeBackgroundTask is one of the tasks Claude Code says are still
// running in the background when it stops.
type claudeBackgroundTask struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	Status      string `json:"status"`
	Description string `json:"description"`
	AgentType   string `json:"agent_type"`
}

// ClaudeReport says what a hook event means for the agent and its
// subagents, as the reports to send in order. Each report is about the
// agent itself or about one subagent; Pane, Kind and Seq are left for the
// caller. It reports false for events that say nothing, such as a
// notification that a login worked.
func ClaudeReport(in ClaudeInput) ([]domain.ReportAgent, bool) {
	if in.AgentID != "" {
		return claudeSubagentReport(in)
	}
	state, ok := ClaudeState(in)
	if !ok {
		return nil, false
	}
	r := domain.ReportAgent{State: state}
	if state == domain.AgentBlocked {
		r.Message = in.Message
	}
	switch in.Event {
	case "UserPromptSubmit":
		// What it does next is not known yet, and the prompt itself is
		// the user's to show, not floe's.
		r.NewTurn = true
	case "SessionStart":
		// A fresh conversation, unless this one was only compacted.
		r.NewTurn = in.Source != "compact"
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
	case "Stop":
		r.Settled, r.Running = in.runningSubagents()
	}
	return []domain.ReportAgent{r}, true
}

// claudeSubagentReport says what an event from inside a subagent means
// for that subagent. The agent that started it carries on as it was.
func claudeSubagentReport(in ClaudeInput) ([]domain.ReportAgent, bool) {
	task := domain.TaskReport{ID: in.AgentID, Kind: in.AgentType, State: domain.AgentWorking}
	switch in.Event {
	case "SubagentStart", "PreToolUse", "PostToolUse", "PostToolUseFailure":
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
	return []domain.ReportAgent{{Task: &task}}, true
}

// isClaudeAgentTool reports whether a tool starts a subagent. Claude Code
// called it Task before it called it Agent.
func isClaudeAgentTool(name string) bool { return name == "Agent" || name == "Task" }

// claudeAgentLaunched reads what the Agent tool returned: a subagent that
// finished in the foreground, or one launched in the background, which
// only now says its ID. It reports false for a result without an ID,
// since floe could not tell which subagent it is about.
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
		task.State = domain.AgentWorking
	default:
		return nil, false
	}
	return task, true
}

// runningSubagents reads the subagents a stopping agent says still run in
// the background. It reports false when the event does not say, as from a
// Claude Code too old to.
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
				ID: t.ID, Kind: t.AgentType, Description: t.Description, State: domain.AgentWorking,
			})
		}
	}
	return true, running
}

// toolInput reads the input of the tool the event is about. Tools take
// all sorts of input, so what does not fit is left out.
func (in ClaudeInput) toolInput() claudeTool {
	var t claudeTool
	_ = json.Unmarshal(in.ToolInput, &t)
	return t
}
