package hooks

import (
	"cmp"
	"encoding/json"
	"path/filepath"
	"regexp"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/observed"
)

// copilotEvents are the events that copilotObservations takes in. Copilot
// passes over ones it does not know. The names in PascalCase have it send
// snake_case fields and the event's name; subagentStart has no such form.
var copilotEvents = []string{
	"SessionStart",
	"UserPromptSubmit",
	"PreToolUse",
	"PostToolUse",
	"PostToolUseFailure",
	"Notification",
	"ErrorOccurred",
	"subagentStart",
	"SubagentStop",
	"Stop",
	"SessionEnd",
}

var copilot = Harness{
	Name: harness.Copilot,
	SettingsPath: func(getenv func(string) string) (string, error) {
		return below(getenv, "COPILOT_HOME", ".copilot", "hooks")
	},
	install:   copilotFiles.install,
	uninstall: copilotFiles.uninstall,
	status:    copilotFiles.status,
	Installed: `Copilot CLI in a floe window now tells floe what it does, from its next start.
Outside floe the hooks do nothing.
`,
	Read: readCopilot,
	// Copilot reads the shared skills only from its usual home.
	skillDir: func(settings string, getenv func(string) string) (string, error) {
		if home := getenv("COPILOT_HOME"); home != "" {
			return filepath.Join(home, "skills"), nil
		}
		return sharedSkills(settings, getenv)
	},
}

// Copilot reads every file in its directory of hooks, so floe has one of its own.
var copilotFiles = ownFiles{{name: "floe.json", text: copilotHooks()}}

func copilotHooks() []byte {
	hooks := object()
	for _, event := range copilotEvents {
		hook := object()
		hook.set("type", &node{scalar: "command"})
		// A tool is denied if its hook fails, and a file with fields that Copilot
		// does not know may be refused, so the mark is a comment in the command.
		command := quietHook(harness.Copilot)
		if event == "SessionStart" {
			command = heardHook(command)
		}
		hook.set("bash", &node{scalar: command + " # Installed by floe: floe agent uninstall copilot removes it"})
		hook.set("timeoutSec", &node{scalar: json.Number("5")})
		hooks.set(event, &node{kind: arrayNode, items: []*node{hook}})
	}
	root := object()
	root.set("version", &node{scalar: json.Number("1")})
	root.set("hooks", hooks)
	return root.encode()
}

// copilotInput is the part of a hook's stdin that floe reads. subagentStart
// and, by the docs, notifications have fields in camelCase.
type copilotInput struct {
	Event           string          `json:"hook_event_name"`
	SessionID       string          `json:"session_id"`
	SessionCamel    string          `json:"sessionId"`
	Dir             string          `json:"cwd"`
	Source          string          `json:"source"`
	Prompt          string          `json:"prompt"`
	Transcript      string          `json:"transcript_path"`
	TranscriptCamel string          `json:"transcriptPath"`
	Reason          string          `json:"reason"`
	Message         string          `json:"message"`
	Notification    string          `json:"notification_type"`
	AgentID         string          `json:"agent_id"`
	AgentIDCamel    string          `json:"agentId"`
	Parent          string          `json:"parent_agent_id"`
	ParentCamel     string          `json:"parentAgentId"`
	AgentName       string          `json:"agent_name"`
	AgentCamel      string          `json:"agentName"`
	AgentType       string          `json:"agent_type"`
	AgentTypeCamel  string          `json:"agentType"`
	ToolName        string          `json:"tool_name"`
	ToolUseID       string          `json:"tool_use_id"`
	Recoverable     bool            `json:"recoverable"`
	ErrorContext    string          `json:"error_context"`
	ToolInput       json.RawMessage `json:"tool_input"`
	Error           json.RawMessage `json:"error"`
}

type copilotToolInput struct {
	// AgentType, Description and Mode are of a call that starts a subagent.
	AgentType   string `json:"agent_type"`
	Description string `json:"description"`
	Mode        string `json:"mode"`
	Question    string `json:"question"`
}

func readCopilot(data []byte) (Report, error) {
	in, err := readInput[copilotInput](data)
	if err != nil {
		return Report{}, err
	}
	in.SessionID = cmp.Or(in.SessionID, in.SessionCamel)
	in.AgentID = cmp.Or(in.AgentID, in.AgentIDCamel)
	in.Parent = cmp.Or(in.Parent, in.ParentCamel)
	in.AgentName = cmp.Or(in.AgentName, in.AgentCamel)
	in.AgentType = cmp.Or(in.AgentType, in.AgentTypeCamel)
	if in.Event == "" && in.AgentName != "" {
		in.Event = "subagentStart"
	}
	r := Report{Who: observed.Origin{Harness: harness.Copilot, Conversation: in.SessionID}, Observations: in.observations()}
	if in.AgentID == "" {
		r.Dir = in.Dir
		if in.Event == "SessionStart" && startsWithoutNote(in.Source) {
			r.Context = fieldNote("additionalContext")
		}
	}
	return r, nil
}

func (in copilotInput) observations() []observed.Observation {
	// A subagent's hooks have a session of their own, which older versions do not
	// even say, so what can be a subagent's goes by the process alone.
	who := observed.Origin{Harness: harness.Copilot}
	var out []observed.Observation
	say := func(what observed.Claim) {
		out = append(out, observed.Observation{Who: who, What: what})
	}
	call := callID(in.ToolUseID, in.ToolName, in.ToolInput)

	switch in.Event {
	case "subagentStart", "SubagentStop":
		if in.AgentID == "" {
			return nil // before 1.0.114
		}
		who.Child, who.Parent = in.AgentID, in.Parent
		if in.Event == "SubagentStop" {
			say(observed.Ended{Reason: agent.Finished})
		} else {
			say(observed.Began{Kind: in.AgentName})
		}
		return out
	}
	if in.AgentID != "" {
		// The general-purpose subagent has no hooks but these, so its first call
		// is the first that is heard of it.
		who.Child, who.Parent = in.AgentID, in.Parent
		switch in.Event {
		case "PreToolUse":
			say(observed.Began{Kind: in.AgentType})
			say(observed.ToolBegan{Call: call, Tool: in.ToolName})
			in.announce(say, call)
		case "PostToolUse", "PostToolUseFailure":
			say(observed.ToolEnded{Call: call})
		}
		return out
	}

	switch in.Event {
	case "SessionStart":
		who.Conversation = in.SessionID
		say(observed.Began{})
	case "UserPromptSubmit":
		who.Conversation = in.SessionID
		// Nothing tells of a turn that is interrupted.
		say(observed.PromptTaken{EndUnsaid: true})
		sayPrompt(say, in.Prompt)
	case "PreToolUse":
		var t copilotToolInput
		_ = json.Unmarshal(in.ToolInput, &t)
		// No hook tells that permission was given or refused, nor does the one that
		// asks for it say for which call. That another call begins shows it.
		say(observed.Settled{Call: call})
		say(observed.ToolBegan{Call: call, Tool: in.ToolName})
		switch in.ToolName {
		case "AskUserQuestion", "ask_user":
			say(observed.Asked{Kind: agent.Input, Text: t.Question, Call: call})
		}
		in.announce(say, call)
	case "PostToolUse", "PostToolUseFailure":
		say(observed.Settled{Call: call})
		say(observed.ToolEnded{Call: call})
	case "Notification":
		// PermissionRequest runs for each call, also if no one is asked.
		switch in.Notification {
		case "permission_prompt":
			say(observed.StillWaits{Kind: agent.Permission, Text: in.Message})
		case "elicitation_dialog":
			say(observed.StillWaits{Kind: agent.Input, Text: in.Message})
		case "agent_completed", "agent_idle":
			// The hook does not name the agent, but what it is told does, as that
			// is what the lead is to read its answer by. One that is idle can be
			// written to, and its next call brings it back.
			if m := copilotAgentID.FindStringSubmatch(in.Message); m != nil {
				who.Child = m[1]
				say(observed.Ended{Reason: agent.Finished})
			}
		}
	case "ErrorOccurred":
		if !in.Recoverable && in.ErrorContext != "tool_execution" {
			say(observed.TurnEnded{How: agent.Failed, Why: in.why()})
		}
	case "Stop":
		who.Conversation = in.SessionID
		say(observed.TurnEnded{How: agent.Completed, Said: lastSaid(cmp.Or(in.Transcript, in.TranscriptCamel), copilotEntry)})
	case "SessionEnd":
		// Copilot goes on after /clear, so its end is for its process to tell.
		if in.Reason == "error" {
			say(observed.TurnEnded{How: agent.Failed})
		} else {
			say(observed.TurnEnded{How: agent.Interrupted})
		}
	}
	return out
}

// announce says that a call is about to start a subagent, if it is.
func (in copilotInput) announce(say func(observed.Claim), call agent.ToolCallID) {
	switch in.ToolName {
	case "Agent", "Task", "task":
	default:
		return
	}
	var t copilotToolInput
	_ = json.Unmarshal(in.ToolInput, &t)
	d := observed.Details{Call: call, Kind: t.AgentType, About: t.Description}
	if t.Mode == "background" {
		// The call is over at once, perhaps before the subagent is heard of.
		d.Call, d.Background = "", true
	}
	say(observed.ChildAnnounced{Details: d})
}

// copilotAgentID finds the agent in the message of a notification, such as
// `Agent "survey" (explore) has completed successfully. Use read_agent with
// agent_id "k1" to read the results.`
var copilotAgentID = regexp.MustCompile(`agent_id "([^"]+)"`)

// why reads an error, which GitHub's docs have as an object and its SDK as a
// string.
func (in copilotInput) why() string {
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(in.Error, &e) == nil {
		return e.Message
	}
	var text string
	_ = json.Unmarshal(in.Error, &text)
	return text
}
