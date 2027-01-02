// Package hooks installs hooks into a coding agent's settings that run
// "floe agent report", and works out the agent's state from what they send.
package hooks

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// ClaudeCommand is what floe's Claude Code hooks run. FLOE_BIN keeps it on
// a server of its own build, floe maps the event so upgrades need no
// reinstall, and it always exits 0 so it never gets in the agent's way.
const ClaudeCommand = `[ -z "$FLOE_PANE" ] || "${FLOE_BIN:-floe}" agent report --hook --kind claude 2>/dev/null || true`

type claudeEvent struct {
	name string
	// since is the first version that knows the event, if floe checks. An
	// older one warns about it at each start, or rejects the whole file.
	since Version
}

// claudeEvents are the hook events floe listens to. Give a new one the version
// that Claude Code's changelog says added it.
var claudeEvents = []claudeEvent{
	{name: "SessionStart"},
	{name: "UserPromptSubmit"},
	{name: "PreToolUse"},
	{name: "PermissionRequest", since: release(2, 0, 45)},
	{name: "PostToolUse"},
	{name: "PostToolUseFailure"},
	{name: "Notification"},
	{name: "Stop"},
	{name: "StopFailure"},
	{name: "Interrupt", since: release(2, 1, 335)},
	{name: "SubagentStart", since: release(2, 0, 43)},
	{name: "SubagentStop"},
	{name: "TeammateIdle", since: release(2, 1, 33)},
	{name: "Elicitation", since: release(2, 1, 76)},
	{name: "ElicitationResult", since: release(2, 1, 76)},
	{name: "SessionEnd"},
}

// ClaudeInput is the part of a hook's stdin that floe reads.
type ClaudeInput struct {
	Event            string `json:"hook_event_name"`
	NotificationType string `json:"notification_type"`
	Message          string `json:"message"`
	Reason           string `json:"reason"`
	Source           string `json:"source"`
	SessionID        string `json:"session_id"`
	// PromptID is one per turn. A subagent's hooks have its parent's.
	PromptID string `json:"prompt_id"`
	// Prompt is what the user typed, for UserPromptSubmit.
	Prompt string `json:"prompt"`
	// Error says why a turn failed. LastMessage does too, and is otherwise the last
	// thing said in it.
	Error       string `json:"error"`
	LastMessage string `json:"last_assistant_message"`
	// Dir follows the agent as it changes directory, which its process does
	// not.
	Dir string `json:"cwd"`
	// AgentID and AgentType are empty for the main agent.
	AgentID   string `json:"agent_id"`
	AgentType string `json:"agent_type"`
	// Raw, so a tool's payload that does not fit never spoils the rest.
	ToolName     string          `json:"tool_name"`
	ToolUseID    string          `json:"tool_use_id"`
	ToolInput    json.RawMessage `json:"tool_input"`
	ToolResponse json.RawMessage `json:"tool_response"`
	// BackgroundTasks is sent on stop; older versions leave it out.
	BackgroundTasks json.RawMessage `json:"background_tasks"`
}

// ParseClaudeInput reads a hook's input.
func ParseClaudeInput(data []byte) (ClaudeInput, error) {
	var in ClaudeInput
	if err := json.Unmarshal(data, &in); err != nil {
		return ClaudeInput{}, fmt.Errorf("read the hook's input: %w", err)
	}
	return in, nil
}

func readClaude(data []byte) (Report, error) {
	in, err := ParseClaudeInput(data)
	if err != nil {
		return Report{}, err
	}
	r := Report{Who: in.who(), Observations: ClaudeObservations(in), Message: in.Message, Call: ClaudeCall(in)}
	// A subagent may work in a worktree of its own.
	if in.AgentID == "" {
		r.Dir = in.Dir
	}
	if in.Event == "SessionStart" && in.AgentID == "" {
		r.Context = claudeNote()
	}
	return r, nil
}

// ClaudeSettingsPath is Claude Code's user settings file.
func ClaudeSettingsPath(getenv func(string) string) (string, error) {
	if dir := getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json"), nil
	}
	home, err := userHome(getenv)
	if err != nil {
		return "", fmt.Errorf("find Claude Code's settings: %w", err)
	}
	return filepath.Join(home, ".claude", "settings.json"), nil
}

// AddClaude adds floe's hooks for the events that version v knows to Claude
// Code settings, replacing older ones and keeping everything else. Settings
// already current come back as is.
func AddClaude(home Home, data []byte, v Version) ([]byte, error) {
	st, err := ClaudeStatus(home, data, v)
	if err != nil {
		return nil, err
	}
	if st.Current() {
		return data, nil
	}
	root, hooks, err := parseSettings(data)
	if err != nil {
		return nil, err
	}
	if hooks == nil {
		hooks = object()
		root.set("hooks", hooks)
	}
	removeOurs(hooks, nil)
	for _, e := range claudeEvents {
		event := e.name
		if !slices.Contains(st.Installed, event) && !slices.Contains(st.Missing, event) {
			continue
		}
		groups, ok := hooks.get(event)
		if !ok {
			groups = &node{kind: arrayNode}
			hooks.set(event, groups)
		}
		if groups.kind != arrayNode {
			return nil, fmt.Errorf("hooks.%s in the settings is not a list", event)
		}
		groups.items = append(groups.items, commandGroup(home.naming(ClaudeCommand)))
	}
	return root.encode(), nil
}

// ClaudeStatus says how far floe's hooks are installed in Claude Code settings,
// for version v. If that is unknown, newer events may be there or not.
func ClaudeStatus(home Home, data []byte, v Version) (Status, error) {
	want := home.naming(ClaudeCommand)
	_, hooks, err := parseSettings(data)
	if err != nil {
		return Status{}, err
	}
	var st Status
	for _, e := range claudeEvents {
		ours, current := false, false
		groups, _ := hooks.get(e.name)
		eachOurs(groups, func(command string) {
			ours = true
			current = current || command == want
		})
		newer := e.since.Known()
		switch {
		case newer && v.Known() && !v.atLeast(e.since):
			if ours {
				st.Unsupported = append(st.Unsupported, e.name)
			} else {
				st.LeftOut = append(st.LeftOut, e.name)
			}
		case newer && !v.Known() && !ours:
			st.LeftOut = append(st.LeftOut, e.name)
		case current:
			st.Installed = append(st.Installed, e.name)
		default:
			st.Missing = append(st.Missing, e.name)
		}
	}
	for _, m := range membersOf(hooks) {
		eachOurs(m.value, func(command string) {
			if command != want {
				st.Stale++
			}
		})
	}
	return st, nil
}

// InstallClaude installs floe's hooks for version v into a Claude Code
// settings file.
func InstallClaude(home Home, path string, v Version) (Change, error) {
	var leftOut []string
	ch, err := edit(home, path, func(data []byte) ([]byte, int, error) {
		out, err := AddClaude(home, data, v)
		if err != nil {
			return nil, 0, err
		}
		st, err := ClaudeStatus(home, out, v)
		leftOut = st.LeftOut
		return out, 0, err
	})
	ch.LeftOut = leftOut
	return ch, err
}

// claudeLeftOut tells the user why an install for version v added no hooks for
// some events, or is "" if there are none.
func claudeLeftOut(events []string, v Version) string {
	what := strings.Join(events, ", ")
	switch {
	case len(events) == 0:
		return ""
	case !v.Known():
		return fmt.Sprintf("Left out newer hooks (%s), as floe could not tell the version of Claude Code: run floe agent install claude again once claude --version works, or after upgrading Claude Code, to add them.\n", what)
	}
	return fmt.Sprintf("Left out newer hooks (%s), which Claude Code %s does not know: run floe agent install claude again after upgrading Claude Code to add them.\n", what, v)
}

// ReadClaudeStatus is ClaudeStatus for the settings file at path.
func ReadClaudeStatus(home Home, path string, v Version) (Status, error) {
	return readStatus(home, path, func(data []byte) (Status, error) { return ClaudeStatus(home, data, v) })
}
