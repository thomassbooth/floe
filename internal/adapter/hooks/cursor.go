package hooks

import (
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/observed"
)

var cursor = Harness{
	Name: harness.Cursor,
	// CURSOR_CONFIG_DIR moves other files of the CLI's, but not this one.
	SettingsPath: func(getenv func(string) string) (string, error) { return homePath(getenv, "", ".cursor", "hooks.json") },
	install:      cursorHooks.install,
	uninstall:    cursorHooks.uninstall,
	status:       cursorHooks.status,
	Installed: `Cursor CLI in a floe window now tells floe when a turn starts, ends or fails,
from its next start. Outside floe the hooks do nothing, and in Cursor's editor,
which reads the same file, they say nothing.
`,
	Read:   readCursor,
	Inside: cursorInside,
}

// cursorInside has Cursor go without a sandbox of its own where that cannot work.
func cursorInside(command []string) []string {
	if !noNesting || givesOption(command[1:], "--sandbox") {
		return command
	}
	return withOptions(command, "--sandbox", "disabled")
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
	start:   "sessionStart",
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
	Parent       string   `json:"parent_conversation_id"`
	Task         string   `json:"task"`
}

func readCursor(data []byte) (Report, error) {
	in, err := readInput[cursorInput](data)
	if err != nil {
		return Report{}, err
	}
	r := Report{Who: observed.Origin{Harness: harness.Cursor, Conversation: in.Conversation}}
	// The CLI's version is a date, and that of the editor, which may have been
	// started in the window too, is a number such as 3.2.
	if !strings.HasPrefix(in.Version, "20") {
		return r, nil
	}
	if len(in.Roots) > 0 {
		r.Dir = in.Roots[0]
	}
	who := r.Who
	say := func(what observed.Claim) {
		r.Observations = append(r.Observations, observed.Observation{Who: who, What: what})
	}
	switch in.Event {
	case "sessionStart":
		// It does not run for a chat that is resumed.
		say(observed.Began{})
		r.Context = fieldNote("additional_context")
	case "beforeSubmitPrompt":
		say(observed.PromptTaken{EndUnsaid: true})
		sayPrompt(say, in.Prompt)
	case "subagentStart", "subagentStop":
		if in.SubagentID == "" {
			return r, nil
		}
		// Under a subagent it is that one's conversation, which is not the window's.
		who.Conversation, who.Child = "", in.SubagentID
		if in.Event == "subagentStop" {
			why := agent.Finished
			switch in.Status {
			case "aborted":
				why = agent.Stopped
			case "error":
				why = agent.Crashed
			}
			say(observed.Ended{Reason: why})
			return r, nil
		}
		// One in the background never says when it stops, so none is taken for
		// that, and each ends with the turn at the latest.
		say(observed.Began{Kind: in.SubagentType})
		who.Child = ""
		say(observed.ChildDescribed{Child: in.SubagentID, Details: observed.Details{Kind: in.SubagentType, About: in.Task}})
		// A subagent's conversation is named as it is, so the parent of one that
		// another started is known. It comes last, as what the window's agent
		// says of a child makes it its own.
		who.Child, who.Parent = in.SubagentID, in.Parent
		say(observed.Began{Kind: in.SubagentType})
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
		end := observed.TurnEnded{How: how}
		if how == agent.Completed {
			end.Said = lastSaid(in.Transcript, roleEntry)
		}
		say(end)
	case "sessionEnd":
		say(observed.Ended{Reason: agent.Finished})
	}
	return r, nil
}
