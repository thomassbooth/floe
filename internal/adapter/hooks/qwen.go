package hooks

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

var qwen = Harness{
	Name: harness.Qwen,
	SettingsPath: func(getenv func(string) string) (string, error) {
		return below(getenv, "QWEN_HOME", ".qwen", "settings.json")
	},
	Install:   qwenHooks.install,
	Uninstall: qwenHooks.uninstall,
	Status:    qwenHooks.status,
	Installed: `Qwen Code in a floe window now tells floe what it does, from its next start.
Outside floe the hooks do nothing.
`,
	Read:    readQwen,
	Between: qwenSupervisor,
}

var qwenHooks = hookFile{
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
		"SessionEnd",
	},
	command: quietHook(harness.Qwen),
}

// qwenSupervisor reports whether a process only sees to it that a hook is run to
// its end, as Qwen Code has one do for StopFailure, which can outlive it.
func qwenSupervisor(args []string) bool {
	return slices.Contains(args, "--input-type=commonjs") && slices.Contains(args, "--eval")
}

// qwenDialog names whatever Qwen Code has an agent wait for. It says no more of it
// than the tool, and of several at once shows one after the other without a word.
const qwenDialog = "dialog"

type qwenInput struct {
	ClaudeInput
	// CallID is the model's, which the subagent that a call starts is named after.
	CallID  string `json:"tool_call_id"`
	Details string `json:"error_details"`
}

func readQwen(data []byte) (Report, error) {
	in, err := readInput[qwenInput](data)
	if err != nil {
		return Report{}, err
	}
	who := lifecycle.Origin{Harness: harness.Qwen, Conversation: in.SessionID, Child: in.AgentID}
	r := Report{Who: who, Call: qwenCall(in)}
	if in.AgentID == "" {
		r.Dir = in.Dir
	}
	say := func(what lifecycle.Claim) {
		r.Observations = append(r.Observations, lifecycle.Observation{Who: who, What: what})
	}
	call := agent.ToolCallID(cmp.Or(in.CallID, in.ToolUseID))

	switch in.Event {
	case "SubagentStart":
		if in.AgentID != "" {
			started, _ := strings.CutPrefix(in.AgentID, in.AgentType+"-")
			say(lifecycle.Began{Kind: in.AgentType, Call: agent.ToolCallID(started)})
		}
	case "SubagentStop":
		if in.AgentID != "" {
			say(lifecycle.Ended{Reason: agent.Finished})
		}
	case "PreToolUse":
		say(lifecycle.Settled{Request: qwenDialog})
		say(lifecycle.ToolBegan{Call: call, Tool: in.ToolName})
		if in.ToolName == "agent" {
			say(lifecycle.ChildAnnounced{Details: in.childDetails(call)})
		}
	case "PostToolUse", "PostToolUseFailure":
		say(lifecycle.ToolEnded{Call: call})
	case "Notification":
		switch in.NotificationType {
		case "permission_prompt":
			// PermissionRequest also runs where no one is asked, as for a subagent in
			// the background.
			if strings.HasSuffix(in.Message, " ask_user_question") {
				say(lifecycle.Asked{Request: qwenDialog, Kind: agent.Input})
			} else {
				// The tool it names need not be the one on the screen.
				say(lifecycle.Asked{Request: qwenDialog, Kind: agent.Permission, Text: "Qwen Code needs your permission"})
			}
		case "idle_prompt":
			// It comes as soon as Qwen Code is at rest, and is all there is of an
			// interrupt.
			if in.AgentID == "" {
				say(lifecycle.TurnEnded{How: agent.EndUnknown})
			}
		}
	}
	if in.AgentID != "" {
		return r, nil
	}
	switch in.Event {
	case "SessionStart":
		say(lifecycle.Began{})
	case "UserPromptSubmit":
		// Only its usual interface tells when it comes to rest.
		say(lifecycle.PromptTaken{EndUnsaid: true})
		sayPrompt(say, in.Prompt)
	case "Stop":
		say(lifecycle.TurnEnded{How: agent.Completed, Said: in.LastMessage})
		if running, ok := in.running(); ok {
			say(lifecycle.ChildrenLeft{Running: running})
		}
	case "StopFailure":
		say(lifecycle.TurnEnded{How: agent.Failed, Why: cmp.Or(in.Details, in.Error)})
	case "SessionEnd":
		// It goes on after /clear, and otherwise its process tells.
		say(lifecycle.TurnEnded{How: agent.Interrupted})
	}
	return r, nil
}

// childDetails says what the call that starts a subagent tells of it. A subagent
// of the main agent's runs in the background unless told not to.
func (in qwenInput) childDetails(call agent.ToolCallID) lifecycle.Details {
	var t struct {
		Kind       string `json:"subagent_type"`
		About      string `json:"description"`
		Background *bool  `json:"run_in_background"`
	}
	_ = json.Unmarshal(in.ToolInput, &t)
	return lifecycle.Details{
		Call: call, Kind: t.Kind, About: t.About,
		Background: in.AgentID == "" && (t.Background == nil || *t.Background),
	}
}

// running lists the subagents that still run, if the hook says.
func (in qwenInput) running() ([]string, bool) {
	var tasks []struct{ ID, Status string }
	if len(in.BackgroundTasks) == 0 || json.Unmarshal(in.BackgroundTasks, &tasks) != nil {
		return nil, false
	}
	var out []string
	for _, t := range tasks {
		if t.Status == "running" {
			out = append(out, t.ID)
		}
	}
	return out, true
}
