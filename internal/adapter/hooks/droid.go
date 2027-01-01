package hooks

import (
	"cmp"
	"encoding/json"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/observed"
)

var droid = Harness{
	Name: harness.Droid,
	// An event in hooks.json, where Droid itself saves hooks, puts those for the
	// same event in settings.json out of use, and that the file is there at all
	// does so to an older hooks/hooks.json. Those in here only add to the others.
	SettingsPath: func(getenv func(string) string) (string, error) {
		return homePath(getenv, "", ".factory", "settings.local.json")
	},
	install:   droidHooks.install,
	uninstall: droidHooks.uninstall,
	status:    droidHooks.status,
	Installed: `Droid in a floe window now tells floe when a turn starts or is over, and when
it needs your permission, from its next start. Outside floe the hooks do nothing.
`,
	Read: readDroid,
}

// The hooks for tools only tell that what was asked is settled and which
// subagents are about to start: a call has no ID, and one that fails or is
// cancelled has no end.
var droidHooks = hookFile{
	events: []string{
		"SessionStart",
		"UserPromptSubmit",
		"PreToolUse",
		"PostToolUse",
		"Notification",
		"SubagentStop",
		"Stop",
		"SessionEnd",
	},
	command: quietHook(harness.Droid),
	start:   "SessionStart",
}

type droidInput struct {
	Event        string `json:"hook_event_name"`
	SessionID    string `json:"session_id"`
	Dir          string `json:"cwd"`
	Transcript   string `json:"transcript_path"`
	Prompt       string `json:"prompt"`
	Source       string `json:"source"`
	Reason       string `json:"reason"`
	Message      string `json:"message"`
	Notification string `json:"notification_type"`
	// Caller is the session that a subagent works for.
	Caller    string          `json:"calling_session_id"`
	ToolName  string          `json:"tool_name"`
	ToolInput json.RawMessage `json:"tool_input"`
}

// droidTaskInput is what the tool that starts a subagent is given.
type droidTaskInput struct {
	Type        string `json:"subagent_type"`
	Description string `json:"description"`
	Prompt      string `json:"prompt"`
	// Resume is the session of an earlier subagent to go on with.
	Resume string `json:"resume"`
}

func readDroid(data []byte) (Report, error) {
	in, err := readInput[droidInput](data)
	if err != nil {
		return Report{}, err
	}
	r := Report{Who: observed.Origin{Harness: harness.Droid, Conversation: in.SessionID}}
	who, dir := r.Who, in.Dir
	// A request is named after the session that asks, so that only a tool call of
	// that session settles it: a subagent has a session of its own.
	asks := agent.RequestID(in.SessionID)
	var what, more observed.Claim
	switch in.Event {
	case "SessionStart":
		what = observed.Began{}
		if in.Caller != "" {
			// A subagent's session can also be opened again, as the window's own.
			if in.Source != "startup" {
				return r, nil
			}
			who, dir = observed.Origin{Harness: harness.Droid, Child: in.SessionID}, ""
			// It does not say which kind it is. One that no call announced is at
			// least not without a name.
			what = observed.Began{Kind: droidSubagent}
		} else if startsWithoutNote(in.Source) {
			r.Context = claudeNote()
		}
	case "SubagentStop":
		if in.Caller == "" {
			return r, nil // before 1.29, which did not say whose end it was
		}
		who, dir = observed.Origin{Harness: harness.Droid, Child: in.SessionID}, ""
		what = observed.Ended{Reason: agent.Finished}
	case "UserPromptSubmit":
		// Nothing tells of a turn that is interrupted.
		what = observed.PromptTaken{EndUnsaid: true}
	case "Notification":
		// It may be of a subagent, whose session is not the window's.
		who, dir = observed.Origin{Harness: harness.Droid}, ""
		switch in.Notification {
		case "permission_prompt":
			what = observed.Asked{Request: asks, Kind: agent.Permission, Text: in.Message}
		case "elicitation_dialog":
			what = observed.Asked{Request: asks, Kind: agent.Input, Text: in.Message}
		case "idle_prompt":
			// It has been at rest for a minute, also after an interrupt.
			what = observed.TurnEnded{How: agent.EndUnknown}
		default:
			return r, nil
		}
	case "PreToolUse", "PostToolUse":
		// Nothing else tells that permission was given or refused. The session may
		// be a subagent's, so the call is said for the window.
		who, dir = observed.Origin{Harness: harness.Droid}, ""
		what = observed.Settled{Request: asks}
		if in.Event == "PreToolUse" && in.ToolName == "Task" {
			more = in.announces()
		}
	case "Stop":
		what = observed.TurnEnded{How: agent.Completed, Said: lastSaid(in.Transcript, roleEntry)}
	case "SessionEnd":
		if in.Reason == "clear" {
			what = observed.TurnEnded{How: agent.Interrupted}
			break
		}
		// After any other reason than /clear or /new its process ends, or it is a
		// subagent's session, which does not say so here. One that was stopped has
		// no other end, and the window's own is no subagent that anyone knows.
		who, dir = observed.Origin{Harness: harness.Droid, Child: in.SessionID}, ""
		what = observed.Ended{Reason: agent.Stopped}
	default:
		return r, nil
	}
	r.Dir = dir
	say := func(what observed.Claim) {
		r.Observations = append(r.Observations, observed.Observation{Who: who, What: what})
	}
	say(what)
	if more != nil {
		say(more)
	}
	if in.Event == "UserPromptSubmit" {
		sayPrompt(say, in.Prompt)
	}
	return r, nil
}

// droidSubagent is the kind of every subagent. The call that starts one names a
// type, but the subagent does not, and the two only match by their kind.
const droidSubagent = "subagent"

// announces returns what a call of Task says of the subagent it starts, or nil.
// A direct call does not wait for the subagent, whose report comes by itself,
// in a later turn if need be.
func (in droidInput) announces() observed.Claim {
	var t droidTaskInput
	// One that resumes a session starts no subagent that says so.
	if json.Unmarshal(in.ToolInput, &t) != nil || t.Resume != "" {
		return nil
	}
	return observed.ChildAnnounced{Details: observed.Details{
		Call:       callID("", in.ToolName, in.ToolInput),
		About:      cmp.Or(t.Description, firstLine(t.Prompt), t.Type),
		Background: true,
	}}
}
