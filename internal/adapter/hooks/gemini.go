package hooks

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/observed"
)

var gemini = Harness{
	Name: harness.Gemini,
	SettingsPath: func(getenv func(string) string) (string, error) {
		// It names the directory that has .gemini, not that itself.
		return homePath(getenv, getenv("GEMINI_CLI_HOME"), "", ".gemini", "settings.json")
	},
	install:   geminiHooks.install,
	uninstall: geminiHooks.uninstall,
	status:    geminiHooks.status,
	Installed: `Gemini CLI in a floe window now tells floe what it does, from its next start and
in folders that you trust. Outside floe the hooks do nothing.
`,
	Read: readGemini,
	skillDir: func(_ string, getenv func(string) string) (string, error) {
		return homePath(getenv, getenv("GEMINI_CLI_HOME"), "", ".agents", "skills")
	},
}

var geminiHooks = hookFile{
	events: []string{
		"SessionStart",
		"BeforeAgent",
		"BeforeTool",
		"AfterTool",
		"Notification",
		"AfterAgent",
		"SessionEnd",
	},
	command: quietHook(harness.Gemini),
	start:   "SessionStart",
	timeout: hookTimeout * 1000,
	name:    "floe",
}

// geminiDialogs names whatever Gemini CLI waits for, as nothing tells which call
// it is about.
const geminiDialogs = "dialog"

type geminiInput struct {
	Event        string          `json:"hook_event_name"`
	Response     string          `json:"prompt_response"`
	SessionID    string          `json:"session_id"`
	Dir          string          `json:"cwd"`
	Prompt       string          `json:"prompt"`
	ToolName     string          `json:"tool_name"`
	ToolInput    json.RawMessage `json:"tool_input"`
	Notification string          `json:"notification_type"`
	Details      struct {
		Type string `json:"type"`
	} `json:"details"`
}

func readGemini(data []byte) (Report, error) {
	in, err := readInput[geminiInput](data)
	if err != nil {
		return Report{}, err
	}
	who := observed.Origin{Harness: harness.Gemini, Conversation: in.SessionID}
	r := Report{Who: who, Dir: in.Dir, Call: geminiCall(in)}
	say := func(what observed.Claim) {
		r.Observations = append(r.Observations, observed.Observation{Who: who, What: what})
	}
	switch in.Event {
	case "SessionStart":
		say(observed.Began{})
		// It takes the note out of a session that it resumes, so that needs another.
		r.Context = claudeNote()
	case "BeforeAgent":
		// Nothing tells that a turn was interrupted, or a call refused. It takes no
		// prompt before the last turn is over.
		say(observed.TurnEnded{How: agent.EndUnknown})
		say(observed.PromptTaken{EndUnsaid: true})
		sayPrompt(say, in.Prompt)
	case "BeforeTool":
		say(observed.Settled{Request: geminiDialogs})
		say(observed.ToolBegan{Call: in.call(), Tool: in.ToolName})
		if child, details, ok := in.delegates(); ok {
			say(observed.ChildAnnounced{Details: details})
			r.Observations = append(r.Observations, observed.Observation{Who: child, What: observed.Began{Kind: details.Kind, Call: details.Call}})
		}
	case "AfterTool":
		// No call runs while another of its step still waits.
		say(observed.Settled{Request: geminiDialogs})
		if child, _, ok := in.delegates(); ok {
			r.Observations = append(r.Observations, observed.Observation{Who: child, What: observed.Ended{Reason: agent.Finished}})
		}
		say(observed.ToolEnded{Call: in.call()})
	case "Notification":
		if in.Notification != "ToolPermission" {
			break
		}
		if in.Details.Type == "ask_user" {
			say(observed.Asked{Request: geminiDialogs, Kind: agent.Input})
		} else {
			say(observed.Asked{Request: geminiDialogs, Kind: agent.Permission, Text: "Gemini CLI needs your permission"})
		}
	case "AfterAgent":
		say(observed.TurnEnded{How: agent.Completed, Said: in.Response})
	case "SessionEnd":
		// It goes on after /clear, and otherwise its process tells.
		say(observed.TurnEnded{How: agent.Interrupted})
	}
	return r, nil
}

// geminiAgentTool is the tool that starts a subagent and waits for it. No hook
// names the subagent, so the call stands for it from its start to its end, and
// what it does in between is told as its parent's.
const geminiAgentTool = "invoke_agent"

// delegates returns the subagent that a call is for, and what the call says of
// it, if it is for one.
func (in geminiInput) delegates() (observed.Origin, observed.Details, bool) {
	if in.ToolName != geminiAgentTool {
		return observed.Origin{}, observed.Details{}, false
	}
	var t struct {
		Kind   string `json:"agent_name"`
		Prompt string `json:"prompt"`
	}
	_ = json.Unmarshal(in.ToolInput, &t)
	call := in.call()
	child := observed.Origin{Harness: harness.Gemini, Conversation: in.SessionID, Child: string(call)}
	return child, observed.Details{Call: call, Kind: t.Kind, About: firstLine(t.Prompt)}, true
}

// call makes up the ID that Gemini CLI does not tell. Two calls that share one
// are the same to the last letter.
func (in geminiInput) call() agent.ToolCallID { return callID("", in.ToolName, in.ToolInput) }

// geminiCall is ClaudeCall for Gemini CLI. Its dialog for a command shows only
// that, so whatever else there is to a call goes into the note.
func geminiCall(in geminiInput) *domain.ToolCall {
	if in.Event != "BeforeTool" || in.Dir == "" {
		return nil
	}
	c := &domain.ToolCall{ID: string(in.call()), Dir: in.Dir}
	var t struct {
		Command string `json:"command"`
		Dir     string `json:"dir_path"`
		Path    string `json:"file_path"`
		Content string `json:"content"`
		Old     string `json:"old_string"`
		New     string `json:"new_string"`

		All json.RawMessage `json:"allow_multiple"`
	}
	if json.Unmarshal(in.ToolInput, &t) != nil {
		return nil
	}
	switch in.ToolName {
	case "run_shell_command":
		c.Action, c.New = domain.CallRun, t.Command
		if t.Dir != "" {
			c.Dir = t.Dir
			if !filepath.IsAbs(t.Dir) {
				c.Dir = filepath.Join(in.Dir, t.Dir)
			}
		}
		c.Note = geminiNote(in.ToolInput)
	case "write_file":
		c.Action, c.Path, c.New = domain.CallCreate, t.Path, t.Content
	case "replace":
		c.Action, c.Path, c.Old, c.New = domain.CallEdit, t.Path, t.Old, t.New
		c.Note = noteOf("allow_multiple", t.All)
		if t.Old == "" {
			c.Action = domain.CallCreate
		}
	default:
		return nil
	}
	// The rest is kept however long it is: a dialog may show too little of it to
	// tell it from another call, and floe has to know of both.
	if c.Action != domain.CallEdit && len(c.New) > maxCallText {
		return nil
	}
	return c
}

// geminiNote lists the parameters of a command that floe does not show anyway and
// that can change what it does, or that floe does not know.
func geminiNote(input json.RawMessage) string {
	var all map[string]json.RawMessage
	_ = json.Unmarshal(input, &all)
	var notes []string
	for name, value := range all {
		if name == "command" || name == "dir_path" || name == "description" {
			continue
		}
		if note := noteOf(name, value); note != "" {
			notes = append(notes, note)
		}
	}
	slices.Sort(notes)
	return strings.Join(notes, ", ")
}
