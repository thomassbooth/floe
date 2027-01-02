package hooks

import (
	"cmp"
	"encoding/json"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/observed"
)

var qoder = Harness{
	Name: harness.Qoder,
	SettingsPath: func(getenv func(string) string) (string, error) {
		return below(getenv, "QODER_CONFIG_DIR", ".qoder", "settings.json")
	},
	install:   qoderHooks.install,
	uninstall: qoderHooks.uninstall,
	status:    qoderHooks.status,
	Installed: `Qoder CLI in a floe window now tells floe what it does, from its next start.
Outside floe the hooks do nothing.
`,
	Read: readQoder,
}

var qoderHooks = hookFile{
	events: []string{
		"SessionStart",
		"UserPromptSubmit",
		"PreToolUse",
		"PostToolUse",
		"PostToolUseFailure",
		"Notification",
		"SubagentStart",
		"SubagentStop",
		"Stop",
		"StopFailure",
		"QueryEnd",
		"SessionEnd",
	},
	command: quietHook(harness.Qoder),
	start:   "SessionStart",
}

type qoderInput struct {
	ClaudeInput
	ErrorDetails string `json:"error_details"`
	// Prompt is what a notification says of the dialog on the screen.
	Prompt struct {
		Tool  string `json:"toolName"`
		Call  string `json:"toolUseId"`
		Input struct {
			Questions []struct{ Question string } `json:"questions"`
		} `json:"input"`
	} `json:"details"`
}

func readQoder(data []byte) (Report, error) {
	in, err := readInput[qoderInput](data)
	if err != nil {
		return Report{}, err
	}
	who := observed.Origin{Harness: harness.Qoder, Conversation: in.SessionID}
	r := Report{Who: who}
	say := func(what observed.Claim) {
		r.Observations = append(r.Observations, observed.Observation{Who: who, What: what})
	}
	if in.AgentID != "" {
		// Its end goes unsaid if it is stopped, so it is not taken to be in the
		// background, and its tool calls do not count: they would bring it back
		// after its parent's turn, for good.
		who.Child = in.AgentID
		switch in.Event {
		case "SubagentStart":
			say(observed.Began{Kind: in.AgentType})
		case "SubagentStop":
			say(observed.Ended{Reason: agent.Finished})
		case "StopFailure":
			say(observed.Ended{Reason: agent.Crashed})
		case "Notification", "PostToolUse", "PostToolUseFailure":
			// The main agent has its dialogs instead, until the call is over.
			who.Child = ""
			if in.Event != "Notification" {
				say(observed.ToolEnded{Call: agent.ToolCallID(in.ToolUseID)})
			} else if what := in.dialog(); what != nil {
				say(what)
			}
		}
		return r, nil
	}

	r.Dir = in.Dir
	call := agent.ToolCallID(in.ToolUseID)
	switch in.Event {
	case "SessionStart":
		say(observed.Began{})
		if startsWithoutNote(in.Source) {
			r.Context = claudeNote()
		}
	case "UserPromptSubmit":
		// It is not known since when QueryEnd tells of an interrupt, and nothing
		// says that permission was given.
		say(observed.PromptTaken{EndUnsaid: true})
		sayPrompt(say, in.ClaudeInput.Prompt)
	case "PreToolUse":
		say(observed.ToolBegan{Call: call, Tool: in.ToolName})
		if in.ToolName == "Agent" {
			var t struct {
				Kind  string `json:"subagent_type"`
				About string `json:"description"`
			}
			_ = json.Unmarshal(in.ToolInput, &t)
			say(observed.ChildAnnounced{Details: observed.Details{Call: call, Kind: t.Kind, About: t.About}})
		}
	case "PostToolUse", "PostToolUseFailure":
		say(observed.ToolEnded{Call: call})
	case "Notification":
		if what := in.dialog(); what != nil {
			say(what)
		} else if in.NotificationType == "idle_prompt" {
			say(observed.TurnEnded{How: agent.EndUnknown})
		}
	case "Stop":
		say(observed.TurnEnded{How: agent.Completed, Said: in.LastMessage})
	case "StopFailure":
		say(observed.TurnEnded{How: agent.Failed, Why: cmp.Or(in.ErrorDetails, in.Error), Kind: in.failure()})
	case "QueryEnd":
		// It comes after the two above, and alone when a turn is interrupted.
		how := agent.EndUnknown
		switch in.Reason {
		case "end_turn", "max_turns":
			how = agent.Completed
		case "abort", "repeated_tool_call_denied":
			// The other is of a call that the user refused and it made again, which
			// Qoder CLI counts as their stopping it.
			how = agent.Interrupted
		case "error":
			how = agent.Failed
		}
		say(observed.TurnEnded{How: how})
	case "SessionEnd":
		// It goes on after /clear and /resume, and otherwise its process tells.
		say(observed.TurnEnded{How: agent.Interrupted})
	}
	return r, nil
}

// qoderForm names what an MCP server asks the user to fill in.
const qoderForm = "elicitation"

// dialog is what a notification says of a dialog on the screen, or nil.
func (in qoderInput) dialog() observed.Claim {
	call := agent.ToolCallID(in.Prompt.Call)
	switch {
	case in.NotificationType == "elicitation_dialog":
		return observed.Asked{Request: qoderForm, Kind: agent.Input, Text: in.Message}
	case in.NotificationType == "elicitation_response", in.NotificationType == "elicitation_complete":
		// The server tells of one that was filled in elsewhere, as in a browser.
		return observed.Settled{Request: qoderForm}
	case in.NotificationType != "permission_prompt":
		return nil
	case in.Prompt.Tool != "AskUserQuestion":
		return observed.Asked{Kind: agent.Permission, Text: in.Message, Call: call}
	}
	ask := observed.Asked{Kind: agent.Input, Call: call}
	if q := in.Prompt.Input.Questions; len(q) > 0 {
		ask.Text = q[0].Question
	}
	return ask
}

// failure goes by the code. A "rate_limit" can be a plan that is used up, and so
// can a refusal with status 403, which has the code of one who is not signed in.
func (in qoderInput) failure() agent.FailureKind {
	switch in.Error {
	case "overloaded", "server_error":
		return agent.Passing
	case "oauth_org_not_allowed", "billing_error":
		return agent.NeedsPerson
	case "authentication_failed":
		if !strings.Contains(in.ErrorDetails, "HTTP 403") {
			return agent.NeedsPerson
		}
	}
	return agent.FailureUnknown
}
