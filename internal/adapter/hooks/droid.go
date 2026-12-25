package hooks

import (
	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

var droid = Harness{
	Name: harness.Droid,
	// An event in hooks.json, where Droid itself saves hooks, puts those for the
	// same event in settings.json out of use, and that the file is there at all
	// does so to an older hooks/hooks.json. Those in here only add to the others.
	SettingsPath: func(func(string) string) (string, error) {
		return homePath("", ".factory", "settings.local.json")
	},
	Install:   droidHooks.install,
	Uninstall: droidHooks.uninstall,
	Status:    droidHooks.status,
	Installed: `Droid in a floe window now tells floe when a turn starts or is over, and when
it needs your permission, from its next start. Outside floe the hooks do nothing.
`,
	Read: readDroid,
}

// The hooks for tools are only there to tell that what was asked is settled:
// nothing says whether a call is a subagent's, and one that fails or is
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
	Caller string `json:"calling_session_id"`
}

func readDroid(data []byte) (Report, error) {
	in, err := readInput[droidInput](data)
	if err != nil {
		return Report{}, err
	}
	r := Report{Who: lifecycle.Origin{Harness: harness.Droid, Conversation: in.SessionID}}
	who, dir := r.Who, in.Dir
	var what lifecycle.Claim
	switch in.Event {
	case "SessionStart":
		what = lifecycle.Began{}
		if in.Caller != "" {
			// A subagent's session can also be opened again, as the window's own.
			if in.Source != "startup" {
				return r, nil
			}
			who, dir = lifecycle.Origin{Harness: harness.Droid, Child: in.SessionID}, ""
			// All that is known of it, which is more to see in a list than nothing.
			what = lifecycle.Began{Kind: "subagent"}
		}
	case "SubagentStop":
		if in.Caller == "" {
			return r, nil // before 1.29, which did not say whose end it was
		}
		who, dir = lifecycle.Origin{Harness: harness.Droid, Child: in.SessionID}, ""
		what = lifecycle.Ended{Reason: agent.Finished}
	case "UserPromptSubmit":
		// Nothing tells of a turn that is interrupted.
		what = lifecycle.PromptTaken{EndUnsaid: true}
	case "Notification":
		// It may be of a subagent, whose session is not the window's.
		who, dir = lifecycle.Origin{Harness: harness.Droid}, ""
		switch in.Notification {
		case "permission_prompt":
			what = lifecycle.StillWaits{Kind: agent.Permission, Text: in.Message}
		case "elicitation_dialog":
			what = lifecycle.StillWaits{Kind: agent.Input, Text: in.Message}
		case "idle_prompt":
			// It has been at rest for a minute, also after an interrupt.
			what = lifecycle.TurnEnded{How: agent.EndUnknown}
		default:
			return r, nil
		}
	case "PreToolUse", "PostToolUse":
		// Nothing else tells that permission was given or refused.
		who, dir = lifecycle.Origin{Harness: harness.Droid}, ""
		what = lifecycle.Settled{}
	case "Stop":
		what = lifecycle.TurnEnded{How: agent.Completed, Said: lastSaid(in.Transcript, roleEntry)}
	case "SessionEnd":
		// After any other reason than /clear or /new its process ends, or it is a
		// subagent's session.
		if in.Reason != "clear" {
			return r, nil
		}
		what = lifecycle.TurnEnded{How: agent.Interrupted}
	default:
		return r, nil
	}
	r.Dir = dir
	say := func(what lifecycle.Claim) {
		r.Observations = append(r.Observations, lifecycle.Observation{Who: who, What: what})
	}
	say(what)
	if in.Event == "UserPromptSubmit" {
		sayPrompt(say, in.Prompt)
	}
	return r, nil
}
