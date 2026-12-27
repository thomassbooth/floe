package hooks

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/observed"
)

// KimiInput is the part of a Kimi Code hook's stdin that floe reads.
type KimiInput struct {
	Event     string `json:"hook_event_name"`
	Response  string `json:"response_text"`
	SessionID string `json:"session_id"`
	Dir       string `json:"cwd"`
	// Source is why a session starts: "startup" or "resume".
	Source string `json:"source"`
	Client string `json:"client_type"`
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
	// ErrorType is the name of the error that ended a turn.
	ErrorType string `json:"error_type"`
	// TaskID is that of a task that started, of TaskKind "question", "agent" or
	// "process", and Description what it is. All that goes on in the background
	// is one, and so is each subagent of a swarm, which is not Detached.
	TaskID      string `json:"task_id"`
	TaskKind    string `json:"kind"`
	Description string `json:"description"`
	Detached    bool   `json:"detached"`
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
	if in.Event == "SessionStart" && startsWithoutNote(in.Source) {
		r.Context = claudeNote()
	}
	return r, nil
}

// KimiObservations is ClaudeObservations for Kimi Code.
func KimiObservations(in KimiInput) []observed.Observation {
	who, turn := in.who(), ""
	switch in.Event {
	case "TurnStarted", "Stop", "Interrupt":
		// The rest of a turn does not all have it, and has to fit together.
		if in.TurnID != nil && in.AgentID == kimiMain {
			turn = fmt.Sprint(*in.TurnID)
		}
	}
	var out []observed.Observation
	say := func(what observed.Claim) {
		out = append(out, observed.Observation{Who: who, Turn: turn, What: what})
	}
	if in.AgentID == "" {
		// Older versions leave it out everywhere, and then there is no telling a
		// subagent's end from that of the turn.
		switch in.Event {
		case "SessionStart":
			say(observed.Began{})
		case "SessionEnd":
			// Another session can follow in the same process.
			say(observed.TurnEnded{How: agent.Interrupted})
		}
		return out
	}
	// A subagent is over once its turn is. It can be given more to do, which
	// brings it back.
	ended := func(as observed.TurnEnded, child agent.ExitReason) {
		if who.Child != "" {
			say(observed.Ended{Reason: child})
		} else {
			say(as)
		}
	}
	call := agent.ToolCallID(in.ToolCallID)

	switch in.Event {
	case "TurnStarted":
		if who.Child != "" {
			say(observed.Began{})
		} else {
			say(observed.PromptTaken{})
			if in.PromptFrom == "user" {
				sayPrompt(say, in.Prompt)
			}
		}
	case "PreToolUse":
		say(observed.ToolBegan{Call: call, Tool: in.ToolName})
		t := in.toolInput()
		switch {
		case in.ToolName == kimiAsks && !t.Background && len(t.Questions) > 0:
			say(observed.Asked{Kind: agent.Input, Text: t.Questions[0].Question, Call: call})
		case in.ToolName == kimiTask && t.Resume != "":
			say(observed.ChildDescribed{Child: strings.TrimSpace(t.Resume), Details: in.childDetails()})
		case in.ToolName == kimiTask:
			say(observed.ChildAnnounced{Details: in.childDetails()})
		}
	case "TaskStarted":
		switch {
		case in.TaskKind == "question":
			// Nothing tells of the answer. The screen does, once the dialog is gone.
			say(observed.Asked{Request: agent.RequestID(in.TaskID), Kind: agent.Input, Text: in.Description, AnswerUnsaid: true})
		case in.TaskKind == "agent" && !in.Detached:
			// Only the task of a swarm's subagent has the ID of the subagent.
			say(observed.ChildDescribed{Child: in.TaskID, Details: swarmDetails(in.Description)})
		}
	case "PermissionRequest":
		say(observed.Asked{Kind: agent.Permission, Text: "Kimi needs your permission to use " + in.ToolName, Call: call})
	case "PermissionResult":
		say(observed.Settled{Call: call})
	case "PostToolUse", "PostToolUseFailure":
		if id, background := in.spawned(); id != "" {
			d := in.childDetails()
			d.Background = background
			say(observed.ChildDescribed{Child: id, Details: d})
		}
		say(observed.ToolEnded{Call: call})
	case "Stop":
		ended(observed.TurnEnded{How: agent.Completed, Said: in.Response}, agent.Finished)
	case "StopFailure":
		ended(observed.TurnEnded{How: agent.Failed, Why: in.ErrorMessage, Kind: in.failure()}, agent.Crashed)
	case "Interrupt":
		ended(observed.TurnEnded{How: agent.Interrupted}, agent.Stopped)
	}
	return out
}

func (in KimiInput) who() observed.Origin {
	who := observed.Origin{Harness: harness.Kimi, Conversation: in.SessionID}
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

func (in KimiInput) childDetails() observed.Details {
	t := in.toolInput()
	return observed.Details{
		Call: agent.ToolCallID(in.ToolCallID), Kind: t.SubagentType, About: t.Description, Background: t.InBackground,
	}
}

// swarmMember is what a swarm calls its subagents: "Review the packages #2
// (explore)", or with "resume" for one that it gives more to do.
var swarmMember = regexp.MustCompile(`^(.* #\d+) \(([^()]+)\)$`)

func swarmDetails(description string) observed.Details {
	m := swarmMember.FindStringSubmatch(description)
	switch {
	case m == nil:
		return observed.Details{About: description}
	case m[2] == "resume":
		return observed.Details{About: m[1]}
	}
	return observed.Details{Kind: m[2], About: m[1]}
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

var (
	kimiLimit = regexp.MustCompile(`You've reached your (?:5-hour|weekly \(7-day\)|monthly) usage limit`)
	// An answer without a text of its own has this for one.
	kimiServerError = regexp.MustCompile(`^HTTP 50[0234] `)
)

// failure goes by the name of the error. Those of a status can be a plan or a
// balance that is used up as well as too many requests at once, which only the
// sentences tell apart that Kimi Code's list of errors has.
func (in KimiInput) failure() agent.FailureKind {
	says := func(text string) bool { return strings.Contains(in.ErrorMessage, text) }
	switch in.ErrorType {
	case "APIProviderOverloadedError", "APITimeoutError", "APIConnectionError":
		return agent.Passing
	case "APIProviderRateLimitError", "APIProviderQuotaExhaustedError", "APIStatusError":
		switch {
		case kimiLimit.MatchString(in.ErrorMessage):
			return agent.Limited
		case says("Your credit balance is insufficient."), says("The API Key appears to be invalid or may have expired."), says("Invalid Authentication"):
			return agent.NeedsPerson
		case says("We're receiving too many requests at the moment."), kimiServerError.MatchString(in.ErrorMessage):
			return agent.Passing
		}
	case "Error2":
		if says("requires login before it can be used.") {
			return agent.NeedsPerson
		}
	}
	return agent.FailureUnknown
}
