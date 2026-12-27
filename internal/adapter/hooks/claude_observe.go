package hooks

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/observed"
)

type claudeTool struct {
	Description  string `json:"description"`
	SubagentType string `json:"subagent_type"`
	Background   bool   `json:"run_in_background"`
}

// claudeAgentResult is a finished foreground or launched background subagent,
// or a teammate of an agent team that was started.
type claudeAgentResult struct {
	Status  string `json:"status"`
	AgentID string `json:"agentId"`
	// TeammateAgentID is where a teammate has the ID that its hooks carry, since
	// 2.1.290. Before that it held its address in the team, name@team.
	TeammateAgentID string `json:"agent_id"`
	AgentType       string `json:"agentType"`
	Description     string `json:"description"`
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
func ClaudeObservations(in ClaudeInput) []observed.Observation {
	who := in.who()
	turn := in.PromptID
	if in.AgentID != "" {
		turn = ""
	}
	var out []observed.Observation
	say := func(what observed.Claim) {
		out = append(out, observed.Observation{Who: who, Turn: turn, What: what})
	}
	sayOfChild := func(id string, what observed.Claim) {
		child := who
		child.Child = id
		out = append(out, observed.Observation{Who: child, What: what})
	}

	switch in.Event {
	case "PreToolUse":
		say(observed.ToolBegan{Call: in.callID(), Tool: in.ToolName, Mark: in.callMark()})
		switch {
		case in.ToolName == claudeAsks:
			say(observed.Asked{Kind: agent.Input, Text: in.question(), Call: in.callID()})
		case isClaudeAgentTool(in.ToolName):
			say(observed.ChildAnnounced{Details: in.childDetails(claudeAgentResult{})})
		}
		return out
	case "PostToolUse", "PostToolUseFailure":
		if res, ok := in.agentResult(); ok {
			d := in.childDetails(res)
			switch res.Status {
			case "async_launched":
				d.Background = true
				say(observed.ChildDescribed{Child: res.AgentID, Details: d})
				sayOfChild(res.AgentID, observed.Began{Kind: d.Kind, Call: d.Call})
			case "teammate_spawned":
				// It begins anew with each message it takes, which its own hooks say.
				d.Background = true
				say(observed.ChildDescribed{Child: res.AgentID, Details: d})
			case "completed":
				sayOfChild(res.AgentID, observed.Ended{Reason: agent.Finished})
				say(observed.ChildDescribed{Child: res.AgentID, Details: d})
			}
		}
		if id, ok := in.stoppedAgent(); ok {
			sayOfChild(id, observed.Ended{Reason: agent.Stopped})
		}
		say(observed.ToolEnded{Call: in.callID()})
		if in.AgentID == "" {
			// What is only known from a notification, such as a server's form or a
			// command that wants the network, names no call, so the end of one has to
			// settle it. Those notifications are never known to be a subagent's.
			say(observed.Settled{Call: in.callID()})
		}
		return out
	case "PermissionRequest":
		if in.ToolName == claudeAsks {
			// Its question is known from the call.
			say(observed.StillWaits{Kind: agent.Input, Text: in.question()})
			return out
		}
		say(observed.Asked{Kind: agent.Permission, Text: "Claude needs your permission to use " + in.ToolName, Mark: in.callMark()})
		return out
	case "Notification":
		// These come once a dialog has waited for some seconds, and do not say
		// so if it is a subagent's.
		switch in.NotificationType {
		case "permission_prompt":
			say(observed.StillWaits{Kind: agent.Permission, Text: in.Message})
		case "elicitation_dialog", "elicitation_url_dialog":
			say(observed.StillWaits{Kind: agent.Input, Text: in.Message})
		case "elicitation_response", "elicitation_complete":
			// Another hook may have answered, and then ElicitationResult does not run.
			say(observed.Settled{Request: claudeForm})
		case "":
			// Older versions have only the message.
			if strings.Contains(in.Message, "permission") {
				say(observed.StillWaits{Kind: agent.Permission, Text: in.Message})
			}
		}
		return out
	case "Elicitation":
		say(observed.Asked{Request: claudeForm, Kind: agent.Input, Text: in.Message})
		return out
	case "ElicitationResult":
		say(observed.Settled{Request: claudeForm})
		return out
	}

	if in.AgentID != "" {
		switch in.Event {
		case "SubagentStart":
			say(observed.Began{Kind: in.AgentType})
		case "SubagentStop", "TeammateIdle":
			say(observed.Ended{Reason: agent.Finished})
		}
		return out
	}
	switch in.Event {
	case "SessionStart":
		say(observed.Began{})
	case "UserPromptSubmit":
		say(observed.PromptTaken{})
		sayPrompt(say, in.Prompt)
	case "Stop":
		if running, known := in.runningSubagents(); known {
			say(observed.ChildrenLeft{Running: running})
		}
		say(observed.TurnEnded{How: agent.Completed, Said: in.LastMessage, Waits: in.leftRunning()})
	case "StopFailure":
		kind, resets := in.failure(time.Now())
		say(observed.TurnEnded{How: agent.Failed, Why: cmp.Or(in.LastMessage, in.Error), Kind: kind, Resets: resets})
	case "Interrupt":
		say(observed.TurnEnded{How: agent.Interrupted})
	case "SessionEnd":
		turn = "" // it has an ID that no turn had
		if in.Reason == "clear" || in.Reason == "resume" {
			// Another conversation takes over in the same process.
			say(observed.TurnEnded{How: agent.Interrupted})
		} else {
			say(observed.Ended{Reason: agent.Finished})
		}
	}
	return out
}

func (in ClaudeInput) who() observed.Origin {
	return observed.Origin{Harness: harness.Claude, Conversation: in.SessionID, Child: in.AgentID}
}

// claudeAsks is the tool that asks the user a question.
const claudeAsks = "AskUserQuestion"

// claudeForm names what an MCP server asks the user to fill in or open. Claude
// Code shows one at a time, and gives only some of them an ID.
const claudeForm = "elicitation"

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
	if res.AgentID == "" && !strings.Contains(res.TeammateAgentID, "@") {
		res.AgentID = res.TeammateAgentID
	}
	return res, res.AgentID != ""
}

func (in ClaudeInput) childDetails(res claudeAgentResult) observed.Details {
	t := in.toolInput()
	return observed.Details{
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
// when an older Claude Code does not say, and while a teammate of an agent team
// runs: that is listed by the ID of its task, which is not known to be the one
// its hooks carry, so the list cannot be trusted to tell that it is gone.
func (in ClaudeInput) runningSubagents() (ids []string, known bool) {
	var tasks []claudeBackgroundTask
	if in.BackgroundTasks == nil || json.Unmarshal(in.BackgroundTasks, &tasks) != nil {
		return nil, false
	}
	for _, t := range tasks {
		if t.Status != "running" {
			continue
		}
		switch t.Type {
		case "teammate":
			return nil, false
		case "subagent":
			if t.ID != "" {
				ids = append(ids, t.ID)
			}
		}
	}
	return ids, true
}

// leftRunning reports whether something that is no subagent runs in the
// background, such as a command or a monitor. Claude Code starts a turn by
// itself when one ends.
func (in ClaudeInput) leftRunning() bool {
	var tasks []claudeBackgroundTask
	_ = json.Unmarshal(in.BackgroundTasks, &tasks)
	return slices.ContainsFunc(tasks, func(t claudeBackgroundTask) bool {
		return t.Type != "subagent" && t.Status == "running"
	})
}

func (in ClaudeInput) toolInput() claudeTool {
	var t claudeTool
	_ = json.Unmarshal(in.ToolInput, &t)
	return t
}

var (
	claudeLimit  = regexp.MustCompile(`^You've hit your (?:.+ )?limit · resets (.+)$`)
	claudeResets = regexp.MustCompile(`^(?:([A-Z][a-z]{2} \d{1,2})(?:, (\d{4}))?, )?(\d{1,2})(:\d\d)?([ap]m) \((.+)\)$`)
)

// failure goes by the code, but a "rate_limit" is any refusal with status 429: a
// plan that is used up, a spending limit or too many requests at once.
func (in ClaudeInput) failure(now time.Time) (agent.FailureKind, time.Time) {
	switch in.Error {
	case "server_error":
		return agent.Passing, time.Time{}
	case "authentication_failed", "oauth_org_not_allowed", "account_on_hold", "billing_error", "cloud_credential_error":
		return agent.NeedsPerson, time.Time{}
	case "rate_limit":
		if strings.HasPrefix(in.LastMessage, "API Error: Server is temporarily limiting requests (not your usage limit)") {
			return agent.Passing, time.Time{}
		}
		if m := claudeLimit.FindStringSubmatch(in.LastMessage); m != nil {
			return agent.Limited, claudeResetsAt(m[1], now)
		}
	}
	return agent.FailureUnknown, time.Time{}
}

// claudeResetsAt reads "12:40am (Asia/Dubai)", which is the next such time, and
// "Jan 3, 9am (Asia/Dubai)", with ", 2027" after the day if that is not this year.
// It returns zero for anything else.
func claudeResetsAt(text string, now time.Time) time.Time {
	m := claudeResets.FindStringSubmatch(text)
	if m == nil {
		return time.Time{}
	}
	zone, err := time.LoadLocation(m[6])
	if err != nil {
		return time.Time{}
	}
	clock, err := time.Parse("3:04pm", m[3]+cmp.Or(m[4], ":00")+m[5])
	if err != nil {
		return time.Time{}
	}
	now = now.In(zone)
	on := func(year int, month time.Month, day int) time.Time {
		return time.Date(year, month, day, clock.Hour(), clock.Minute(), 0, 0, zone)
	}
	if m[1] == "" {
		at := on(now.Date())
		// The seconds are cut off, so it can seem to have just been.
		if now.Sub(at) > 5*time.Minute {
			at = on(now.Year(), now.Month(), now.Day()+1)
		}
		return at
	}
	day, err := time.Parse("Jan 2 2006", m[1]+" "+cmp.Or(m[2], strconv.Itoa(now.Year())))
	if err != nil {
		return time.Time{}
	}
	return on(day.Date())
}
