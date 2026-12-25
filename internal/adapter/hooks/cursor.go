package hooks

import (
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

var cursor = Harness{
	Name: harness.Cursor,
	// CURSOR_CONFIG_DIR moves other files of the CLI's, but not this one.
	SettingsPath: func(func(string) string) (string, error) { return homePath("", ".cursor", "hooks.json") },
	Install:      cursorHooks.install,
	Uninstall:    cursorHooks.uninstall,
	Status:       cursorHooks.status,
	Installed: `Cursor CLI in a floe window now tells floe when a turn starts, ends or fails,
from its next start. Outside floe the hooks do nothing, and in Cursor's editor,
which reads the same file, they say nothing.
`,
	Read: readCursor,
}

// The hooks for tools are left out: a subagent's have a conversation of their
// own, and nothing says whose it is.
var cursorHooks = hookFile{
	events: []string{
		"sessionStart",
		"beforeSubmitPrompt",
		"subagentStart",
		"subagentStop",
		"stop",
		"sessionEnd",
	},
	// In braces, as Cursor can put a here-document after a command, which would
	// else be the input of its last part alone.
	command: "{ " + quietHook(harness.Cursor) + "; }",
	flat:    true,
	looping: []string{"stop", "subagentStop"},
	version: "1",
}

type cursorInput struct {
	Event        string   `json:"hook_event_name"`
	Conversation string   `json:"conversation_id"`
	Version      string   `json:"cursor_version"`
	Roots        []string `json:"workspace_roots"`
	Status       string   `json:"status"`
	Transcript   string   `json:"transcript_path"`
	Prompt       string   `json:"prompt"`
	SubagentID   string   `json:"subagent_id"`
	SubagentType string   `json:"subagent_type"`
	Task         string   `json:"task"`
}

func readCursor(data []byte) (Report, error) {
	in, err := readInput[cursorInput](data)
	if err != nil {
		return Report{}, err
	}
	r := Report{Who: lifecycle.Origin{Harness: harness.Cursor, Conversation: in.Conversation}}
	// The CLI's version is a date, and that of the editor, which may have been
	// started in the window too, is a number such as 3.2.
	if !strings.HasPrefix(in.Version, "20") {
		return r, nil
	}
	if len(in.Roots) > 0 {
		r.Dir = in.Roots[0]
	}
	who := r.Who
	say := func(what lifecycle.Claim) {
		r.Observations = append(r.Observations, lifecycle.Observation{Who: who, What: what})
	}
	switch in.Event {
	case "sessionStart":
		say(lifecycle.Began{})
	case "beforeSubmitPrompt":
		say(lifecycle.PromptTaken{EndUnsaid: true})
		sayPrompt(say, in.Prompt)
	case "subagentStart", "subagentStop":
		if in.SubagentID == "" {
			return r, nil
		}
		// Under a subagent it is that one's conversation, which is not the window's.
		who.Conversation, who.Child = "", in.SubagentID
		if in.Event == "subagentStop" {
			say(lifecycle.Ended{Reason: agent.Finished})
			return r, nil
		}
		// One in the background never says when it stops, so none is taken for
		// that, and each ends with the turn at the latest.
		say(lifecycle.Began{Kind: in.SubagentType})
		who.Child = ""
		say(lifecycle.ChildDescribed{Child: in.SubagentID, Details: lifecycle.Details{Kind: in.SubagentType, About: in.Task}})
	case "stop":
		how := agent.EndUnknown
		switch in.Status {
		case "completed":
			how = agent.Completed
		case "aborted":
			how = agent.Interrupted
		case "error":
			how = agent.Failed
		}
		end := lifecycle.TurnEnded{How: how}
		if how == agent.Completed {
			end.Said = lastSaid(in.Transcript, roleEntry)
		}
		say(end)
	case "sessionEnd":
		say(lifecycle.Ended{Reason: agent.Finished})
	}
	return r, nil
}
