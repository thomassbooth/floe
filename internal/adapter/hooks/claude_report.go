package hooks

import (
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// claudeTool is the part of a tool call's input that floe reads to say
// what the agent is doing, or to learn about a subagent it starts. Each
// tool fills in a few of these.
type claudeTool struct {
	Description  string `json:"description"`
	Command      string `json:"command"`
	FilePath     string `json:"file_path"`
	NotebookPath string `json:"notebook_path"`
	Pattern      string `json:"pattern"`
	URL          string `json:"url"`
	Query        string `json:"query"`
	Skill        string `json:"skill"`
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
	Content     []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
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
		r.Doing = claudeDoing(in.ToolName, in.toolInput())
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
		r.Doing = summary(in.LastAssistantMessage)
		r.Settled, r.Running = in.runningSubagents()
	}
	return []domain.ReportAgent{r}, true
}

// claudeSubagentReport says what an event from inside a subagent means
// for that subagent. The agent that started it carries on as it was.
func claudeSubagentReport(in ClaudeInput) ([]domain.ReportAgent, bool) {
	task := domain.TaskReport{ID: in.AgentID, Kind: in.AgentType, State: domain.AgentWorking}
	switch in.Event {
	case "SubagentStart", "PostToolUse", "PostToolUseFailure":
	case "PreToolUse":
		task.Doing = claudeDoing(in.ToolName, in.toolInput())
	case "SubagentStop":
		task.State = domain.AgentIdle
		task.Doing = summary(in.LastAssistantMessage)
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
		task.State = domain.AgentIdle
		// SubagentStop says this too, but only to hooks installed since
		// floe listened for it. The last text is its answer; those before
		// it are notes from Claude Code.
		for _, c := range res.Content {
			if c.Type == "text" && c.Text != "" {
				task.Doing = summary(c.Text)
			}
		}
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

// claudeTools says what a call of each of Claude Code's own tools is doing,
// from its input. Any of them may come back empty for input it does not
// expect, and the call is then just using the tool.
var claudeTools = map[string]func(claudeTool) string{
	"Bash": func(t claudeTool) string {
		if t.Description != "" {
			return t.Description
		}
		return withText("Running ", firstLine(t.Command))
	},
	"Read":         func(t claudeTool) string { return withText("Reading ", base(t.FilePath)) },
	"Edit":         func(t claudeTool) string { return withText("Editing ", base(t.FilePath)) },
	"MultiEdit":    func(t claudeTool) string { return withText("Editing ", base(t.FilePath)) },
	"Write":        func(t claudeTool) string { return withText("Writing ", base(t.FilePath)) },
	"NotebookEdit": func(t claudeTool) string { return withText("Editing ", base(t.NotebookPath)) },
	"Grep":         func(t claudeTool) string { return withText("Searching for ", t.Pattern) },
	"Glob":         func(t claudeTool) string { return withText("Finding ", t.Pattern) },
	"WebFetch":     func(t claudeTool) string { return withText("Reading ", host(t.URL)) },
	"WebSearch":    func(t claudeTool) string { return withText("Searching the web for ", t.Query) },
	"TodoWrite":    func(claudeTool) string { return "Updating its plan" },
	"Skill": func(t claudeTool) string {
		if t.Skill == "" {
			return ""
		}
		return "Using the " + t.Skill + " skill"
	},
	"Agent": agentDoing,
	"Task":  agentDoing,
}

// agentDoing says what an agent starting a subagent is doing. The
// subagent itself, with what it was asked to do, shows as a task, so this
// only says that the agent has handed work off; its next tool call says
// what it does meanwhile.
func agentDoing(claudeTool) string {
	return "Running subagents"
}

// claudeDoing says in a few words what a call of a tool is doing.
func claudeDoing(tool string, input claudeTool) string {
	if f, ok := claudeTools[tool]; ok {
		if s := f(input); strings.TrimSpace(s) != "" {
			return s
		}
	}
	// MCP tools are named mcp__<server>__<tool>.
	if rest, ok := strings.CutPrefix(tool, "mcp__"); ok {
		if server, name, ok := strings.Cut(rest, "__"); ok && server != "" && name != "" {
			return "Using " + name + " from " + server
		}
	}
	if tool == "" {
		return ""
	}
	return "Using " + tool
}

// withText puts prefix before s, or gives "" when there is no s, so the
// caller falls back to naming the tool.
func withText(prefix, s string) string {
	if s = strings.TrimSpace(s); s == "" {
		return ""
	}
	return prefix + s
}

// firstLine is the first line of s with text in it.
func firstLine(s string) string {
	for line := range strings.Lines(s) {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// base is a path's last element.
func base(path string) string {
	if path == "" {
		return ""
	}
	return filepath.Base(path)
}

// host is the host a URL points to, or the URL itself if it has none.
func host(raw string) string {
	if u, err := url.Parse(raw); err == nil && u.Host != "" {
		return u.Host
	}
	return raw
}

// summary picks the gist of what an agent said when it finished: its first
// line with text, without the Markdown that marks it up, which shows as
// clutter in a line of plain text.
func summary(message string) string {
	line := firstLine(message)
	line = strings.TrimLeft(line, "#>")
	line = strings.TrimSpace(line)
	for _, bullet := range []string{"- ", "* ", "+ "} {
		line = strings.TrimPrefix(line, bullet)
	}
	line = strings.NewReplacer("**", "", "__", "", "`", "").Replace(line)
	return strings.TrimSpace(line)
}
