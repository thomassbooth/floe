package hooks

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/observed"
)

func readGrok(data []byte) (Report, error) {
	var in GrokInput
	if err := json.Unmarshal(data, &in); err != nil {
		return Report{}, fmt.Errorf("read the hook's input: %w", err)
	}
	r := Report{Who: in.who(), Observations: GrokObservations(in), Call: GrokCall(in)}
	if in.Event == "UserPromptSubmit" && in.SubagentType == "" {
		r.Dir = in.Dir
	}
	return r, nil
}

// who leaves the conversation out where it could be a subagent's or its lead's:
// the process, which is the same, tells whose it is then.
func (in GrokInput) who() observed.Origin {
	who := observed.Origin{Harness: harness.Grok, Conversation: in.Session}
	switch {
	case in.Event == "SubagentStart" || in.Event == "SubagentStop":
		who.Conversation, who.Child = "", in.SubagentID
	case in.SubagentType != "":
		who.Conversation, who.Child = "", in.Session
	case in.Event == "PermissionDenied" || in.Event == "Notification" && in.Notification != "idle_prompt":
		who.Conversation = ""
	}
	return who
}

// GrokObservations is ClaudeObservations for Grok CLI.
func GrokObservations(in GrokInput) []observed.Observation {
	t := told{who: in.who(), turn: in.Prompt}
	call := agent.ToolCallID(cmp.Or(in.ToolUseID, in.ToolName))
	switch in.Event {
	case "UserPromptSubmit":
		t.say(observed.PromptTaken{})
		if t.who.Child == "" {
			sayPrompt(t.say, in.PromptText)
		}
	case "PreToolUse":
		// It gets calls ready one by one, each of which may wait for permission. So
		// that for the last one was given, which no hook tells.
		t.say(observed.Settled{Call: call})
		t.say(observed.ToolBegan{Call: call, Tool: in.ToolName})
		switch in.ToolName {
		case "spawn_subagent":
			t.say(observed.ChildAnnounced{Details: in.childDetails(call)})
		case "ask_user_question":
			t.say(observed.Asked{Kind: agent.Input, Text: in.question(), Call: call})
		}
	case "PostToolUse", "PostToolUseFailure":
		if id := in.spawned(); id != "" {
			t.say(observed.ChildDescribed{Child: id, Details: in.childDetails(call)})
		}
		t.say(observed.Settled{Call: call})
		t.say(observed.ToolEnded{Call: call})
	case "PermissionDenied":
		t.say(observed.Settled{Call: call})
		t.say(observed.ToolEnded{Call: call})
	case "Notification":
		in.notified(&t)
	case "Stop":
		in.stopped(&t)
	case "StopFailure":
		t.say(observed.TurnEnded{How: agent.Failed, Why: firstLine(cmp.Or(in.LastMessage, in.Details, in.Error)), Kind: in.failure()})
		t.childOver(agent.Finished)
	case "StopCancelled":
		t.say(observed.TurnEnded{How: agent.Interrupted})
		t.childOver(agent.Stopped)
	case "SubagentStart":
		t.say(observed.Began{Kind: in.SubagentType})
	case "SubagentStop":
		t.childOver(agent.Finished)
	case "SessionEnd":
		// When Grok itself ends is for its process to say.
		t.childOver(agent.Finished)
	}
	return t.out
}

func (in GrokInput) notified(t *told) {
	switch in.Notification {
	case "permission_prompt":
		t.say(observed.StillWaits{Kind: agent.Permission, Text: in.Message})
	case "elicitation_dialog":
		t.say(observed.StillWaits{Kind: agent.Input, Text: in.Message})
	case "idle_prompt":
		// It is at rest, though a turn that was rewound has no end of its own.
		t.say(observed.TurnEnded{How: agent.EndUnknown})
	}
}

func (in GrokInput) stopped(t *told) {
	if in.Prompt == "" {
		return // the session ends, not a turn
	}
	var running []string
	for _, b := range in.Background {
		if b.Type == "subagent" {
			running = append(running, b.ID)
		}
	}
	t.say(observed.ChildrenLeft{Running: running})
	t.say(observed.TurnEnded{How: agent.Completed, Said: in.LastMessage})
}

func (in GrokInput) question() string {
	var args struct {
		Questions []struct {
			Question string `json:"question"`
		} `json:"questions"`
	}
	if json.Unmarshal(in.ToolInput, &args) != nil || len(args.Questions) == 0 {
		return ""
	}
	return args.Questions[0].Question
}

// spawned is the subagent that a call started, if its result says so.
func (in GrokInput) spawned() string {
	var res struct {
		ID string `json:"subagent_id"`
	}
	if in.ToolName != "spawn_subagent" || json.Unmarshal(in.ToolResult, &res) != nil {
		return ""
	}
	return res.ID
}

func (in GrokInput) childDetails(call agent.ToolCallID) observed.Details {
	args := struct {
		Description string `json:"description"`
		Type        string `json:"subagent_type"`
		Background  bool   `json:"run_in_background"`
	}{Type: "general-purpose", Background: true}
	_ = json.Unmarshal(in.ToolInput, &args)
	return observed.Details{Call: call, Kind: args.Type, About: args.Description, Background: args.Background}
}

// failure needs the text, as the code says little: "rate_limit" is a server that is
// too busy as well as a plan or credits that are used up, and "server_error" is
// also for whatever goes wrong in Grok itself.
func (in GrokInput) failure() agent.FailureKind {
	status := ""
	if rest, ok := strings.CutPrefix(in.Details, "API error (status "); ok && len(rest) >= 3 {
		status = rest[:3]
	}
	switch in.Error {
	case "authentication_failed":
		return agent.NeedsPerson
	case "invalid_request":
		if status == "402" {
			return agent.NeedsPerson
		}
	case "rate_limit":
		switch {
		case status == "503", status == "529":
			return agent.Passing
		case strings.Contains(in.Details, "subscription:free-usage-exhausted"):
			return agent.Limited
		case strings.Contains(in.Details, ":spending-limit]"):
			return agent.NeedsPerson
		}
	case "server_error":
		switch {
		case strings.HasPrefix(in.Details, "Unauthorized (401)"):
			return agent.NeedsPerson
		case status == "500", status == "502", status == "504",
			strings.HasPrefix(in.Details, "The model stopped responding after "),
			strings.HasPrefix(in.Details, "stream error (overloaded_error)"):
			return agent.Passing
		}
	}
	return agent.FailureUnknown
}
