package hooks

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/observed"
)

var qwen = Harness{
	Name: harness.Qwen,
	SettingsPath: func(getenv func(string) string) (string, error) {
		return below(getenv, "QWEN_HOME", ".qwen", "settings.json")
	},
	install:   qwenHooks.install,
	uninstall: qwenHooks.uninstall,
	status:    qwenHooks.status,
	Installed: `Qwen Code in a floe window now tells floe what it does, from its next start.
Outside floe the hooks do nothing.
`,
	Read:    readQwen,
	Shared:  qwenShared,
	Between: qwenSupervisor,
}

var qwenHooks = hookFile{
	events: []string{
		"SessionStart",
		"UserPromptSubmit",
		"PreToolUse",
		"PostToolUse",
		"PostToolUseFailure",
		"PermissionDenied",
		"Notification",
		"SubagentStart",
		"SubagentStop",
		"Stop",
		"StopFailure",
		"SessionEnd",
	},
	command: quietHook(harness.Qwen),
	start:   "SessionStart",
}

// qwenShared is for a Qwen Code that qwen serve, a channel or an editor runs to
// hold the sessions of their clients, none of which is the window's own.
func qwenShared(args []string) bool {
	return slices.Contains(args, "--acp") || slices.Contains(args, "--experimental-acp")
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
	who := observed.Origin{Harness: harness.Qwen, Conversation: in.SessionID, Child: in.AgentID}
	r := Report{Who: who, Call: qwenCall(in)}
	if in.AgentID == "" {
		r.Dir = in.Dir
	}
	say := func(what observed.Claim) {
		r.Observations = append(r.Observations, observed.Observation{Who: who, What: what})
	}
	call := agent.ToolCallID(cmp.Or(in.CallID, in.ToolUseID))

	switch in.Event {
	case "SubagentStart":
		if in.AgentID != "" {
			started, _ := strings.CutPrefix(in.AgentID, in.AgentType+"-")
			say(observed.Began{Kind: in.AgentType, Call: agent.ToolCallID(started)})
		}
	case "SubagentStop":
		if in.AgentID != "" {
			say(observed.Ended{Reason: agent.Finished})
			in.sayOver(&r)
		}
	case "PreToolUse":
		say(observed.Settled{Request: qwenDialog})
		say(observed.ToolBegan{Call: call, Tool: in.ToolName})
		if in.ToolName == "agent" {
			say(observed.ChildAnnounced{Details: in.childDetails(call)})
		}
	case "PostToolUse", "PostToolUseFailure", "PermissionDenied":
		// The last is of a call that Qwen Code refused by itself, which never runs.
		say(observed.ToolEnded{Call: call})
	case "Notification":
		switch in.NotificationType {
		case "permission_prompt":
			// PermissionRequest also runs where no one is asked, as for a subagent in
			// the background.
			if strings.HasSuffix(in.Message, " ask_user_question") {
				say(observed.Asked{Request: qwenDialog, Kind: agent.Input})
			} else {
				// The tool it names need not be the one on the screen.
				say(observed.Asked{Request: qwenDialog, Kind: agent.Permission, Text: "Qwen Code needs your permission"})
			}
		case "idle_prompt":
			// It comes as soon as Qwen Code is at rest, and is all there is of an
			// interrupt.
			if in.AgentID == "" {
				say(observed.TurnEnded{How: agent.EndUnknown})
			}
		}
	}
	if in.AgentID != "" {
		return r, nil
	}
	switch in.Event {
	case "SessionStart":
		say(observed.Began{})
		// It goes into the system prompt, in place of the last.
		r.Context = claudeNote()
	case "UserPromptSubmit":
		// Only its usual interface tells when it comes to rest.
		say(observed.PromptTaken{EndUnsaid: true})
		sayPrompt(say, in.Prompt)
	case "Stop":
		say(observed.TurnEnded{How: agent.Completed, Said: in.LastMessage})
		if running, ok := in.running(); ok {
			say(observed.ChildrenLeft{Running: running})
		}
	case "StopFailure":
		say(observed.TurnEnded{How: agent.Failed, Why: cmp.Or(in.Details, in.Error), Kind: in.failure()})
	case "SessionEnd":
		// It goes on after /clear, and otherwise its process tells.
		say(observed.TurnEnded{How: agent.Interrupted})
	}
	return r, nil
}

// childDetails says what the call that starts a subagent tells of it. A subagent
// of the main agent's runs in the background unless told not to.
func (in qwenInput) childDetails(call agent.ToolCallID) observed.Details {
	var t struct {
		Kind       string `json:"subagent_type"`
		About      string `json:"description"`
		Background *bool  `json:"run_in_background"`
	}
	_ = json.Unmarshal(in.ToolInput, &t)
	return observed.Details{
		Call: call, Kind: t.Kind, About: t.About,
		Background: in.AgentID == "" && (t.Background == nil || *t.Background),
	}
}

// sayOver ends the subagents that a hook lists as over. One that is stopped runs
// no hook of its own, and while the main agent rests no other tells. Those the
// list leaves out may run on: it is not known always to have had the ones in
// the foreground.
func (in qwenInput) sayOver(r *Report) {
	var tasks []struct{ ID, Status string }
	_ = json.Unmarshal(in.BackgroundTasks, &tasks)
	for _, t := range tasks {
		why, over := map[string]agent.ExitReason{
			"completed": agent.Finished, "failed": agent.Crashed, "cancelled": agent.Stopped,
		}[t.Status]
		if !over || t.ID == "" || t.ID == in.AgentID {
			continue
		}
		who := r.Who
		who.Child = t.ID
		r.Observations = append(r.Observations, observed.Observation{Who: who, What: observed.Ended{Reason: why}})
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

// failure goes by the code, which Qwen Code works out from the status or words of
// an error. Its "rate_limit" can be a quota that is used up for good.
func (in qwenInput) failure() agent.FailureKind {
	switch in.Error {
	case "server_error":
		// A proxy without a login to use says so with status 503.
		if strings.Contains(in.Details, "auth_unavailable") || strings.Contains(strings.ToLower(in.Details), "no auth available") {
			return agent.FailureUnknown
		}
		return agent.Passing
	case "authentication_failed":
		return agent.NeedsPerson
	case "billing_error":
		// Whatever speaks of a quota has this code too.
		switch {
		case strings.HasPrefix(in.Details, "Quota exhausted: "), strings.Contains(in.Details, "Your credits are expected to reset in "):
			return agent.Limited
		case !strings.Contains(strings.ToLower(in.Details), "quota"):
			return agent.NeedsPerson
		}
	}
	return agent.FailureUnknown
}
