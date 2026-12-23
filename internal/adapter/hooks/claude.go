// Package hooks installs hooks into a coding agent's settings that run
// "floe agent report", and works out the agent's state from what they send.
package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/atomicfile"
	"github.com/thomassbooth/floe/internal/domain"
)

// ClaudeCommand is what floe's Claude Code hooks run. FLOE_BIN keeps it on
// a server of its own build, floe maps the event so upgrades need no
// reinstall, and it always exits 0 so it never gets in the agent's way.
const ClaudeCommand = `[ -z "$FLOE_PANE" ] || "${FLOE_BIN:-floe}" agent report --hook --kind claude 2>/dev/null || true`

// claudeTimeout is in seconds and only bounds a stuck server.
const claudeTimeout = 5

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
	// Error and LastMessage say why a turn failed.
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

// ClaudeState maps a hook event to the agent's state, or false if it has none.
func ClaudeState(in ClaudeInput) (domain.AgentState, bool) {
	switch in.Event {
	case "SessionStart":
		return domain.AgentIdle, true
	case "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure":
		return domain.AgentWorking, true
	case "Stop", "StopFailure":
		return domain.AgentIdle, true
	case "SessionEnd":
		// /clear and /resume start another conversation in the same process.
		if in.Reason == "clear" || in.Reason == "resume" {
			return domain.AgentNone, false
		}
		return domain.AgentNone, true
	case "Notification":
		switch in.NotificationType {
		case "permission_prompt", "elicitation_dialog":
			return domain.AgentBlocked, true
		case "idle_prompt":
			return domain.AgentIdle, true
		case "":
			// Versions before notification_type only had the message.
			switch {
			case strings.Contains(in.Message, "permission"):
				return domain.AgentBlocked, true
			case strings.Contains(in.Message, "waiting for your input"):
				return domain.AgentIdle, true
			}
		}
	}
	return domain.AgentNone, false
}

// ClaudeSettingsPath is Claude Code's user settings file.
func ClaudeSettingsPath(getenv func(string) string) (string, error) {
	if dir := getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find Claude Code's settings: %w", err)
	}
	return filepath.Join(home, ".claude", "settings.json"), nil
}

// Status is how far floe's hooks are installed in a settings file, for one
// version of Claude Code.
type Status struct {
	Installed, Missing []string
	// Unsupported are installed, but the version does not know them.
	Unsupported []string
	// LeftOut are not installed, as the version does not know them or could
	// not be told.
	LeftOut []string
	// Stale counts floe hooks that run an older command.
	Stale int
}

// Current reports whether every hook the version knows, and no other, is
// installed and up to date.
func (s Status) Current() bool {
	return len(s.Missing) == 0 && len(s.Unsupported) == 0 && s.Stale == 0
}

// None reports whether no hook of floe's is installed at all.
func (s Status) None() bool {
	return len(s.Installed) == 0 && len(s.Unsupported) == 0 && s.Stale == 0
}

// AddClaude adds floe's hooks for the events that version v knows to Claude
// Code settings, replacing older ones and keeping everything else. Settings
// already current come back as is.
func AddClaude(data []byte, v Version) ([]byte, error) {
	st, err := ClaudeStatus(data, v)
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
	removeOurs(hooks)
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
		groups.items = append(groups.items, claudeGroup())
	}
	return root.encode(), nil
}

// RemoveClaude takes floe's hooks out of Claude Code settings and counts them.
func RemoveClaude(data []byte) ([]byte, int, error) {
	root, hooks, err := parseSettings(data)
	if err != nil || hooks == nil {
		return data, 0, err
	}
	removed := removeOurs(hooks)
	if removed == 0 {
		return data, 0, nil
	}
	if len(hooks.members) == 0 {
		root.remove("hooks")
	}
	return root.encode(), removed, nil
}

// ClaudeStatus says how far floe's hooks are installed in Claude Code settings,
// for version v. If that is unknown, newer events may be there or not.
func ClaudeStatus(data []byte, v Version) (Status, error) {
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
			current = current || command == ClaudeCommand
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
			if command != ClaudeCommand {
				st.Stale++
			}
		})
	}
	return st, nil
}

// claudeGroup has no matcher, so it runs for every tool and notification.
func claudeGroup() *node {
	handler := object()
	handler.set("type", &node{scalar: "command"})
	handler.set("command", &node{scalar: ClaudeCommand})
	handler.set("timeout", &node{scalar: json.Number(fmt.Sprint(claudeTimeout))})
	group := object()
	group.set("hooks", &node{kind: arrayNode, items: []*node{handler}})
	return group
}

func parseSettings(data []byte) (root, hooks *node, err error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return object(), nil, nil
	}
	root, err = parseJSON(data)
	if err != nil {
		return nil, nil, fmt.Errorf("the settings are not valid JSON: %w", err)
	}
	if root.kind != objectNode {
		return nil, nil, errors.New("the settings are not a JSON object")
	}
	hooks, ok := root.get("hooks")
	if !ok {
		return root, nil, nil
	}
	if hooks.kind != objectNode {
		return nil, nil, errors.New(`"hooks" in the settings is not an object`)
	}
	return root, hooks, nil
}

// isOurs also matches handlers from older floe versions.
func isOurs(handler *node) (string, bool) {
	command, _ := mustGet(handler, "command").str()
	return command, strings.Contains(command, "FLOE_PANE") && strings.Contains(command, "agent report --hook")
}

func eachOurs(groups *node, fn func(command string)) {
	if groups == nil || groups.kind != arrayNode {
		return
	}
	for _, group := range groups.items {
		handlers := mustGet(group, "hooks")
		if handlers == nil || handlers.kind != arrayNode {
			continue
		}
		for _, h := range handlers.items {
			if command, ok := isOurs(h); ok {
				fn(command)
			}
		}
	}
}

// removeOurs also drops groups and events it left empty, but not ones that were.
func removeOurs(hooks *node) int {
	removed := 0
	for _, event := range membersOf(hooks) {
		groups := event.value
		if groups.kind != arrayNode {
			continue
		}
		before := removed
		keptGroups := groups.items[:0]
		for _, group := range groups.items {
			handlers := mustGet(group, "hooks")
			if handlers == nil || handlers.kind != arrayNode || len(handlers.items) == 0 {
				keptGroups = append(keptGroups, group)
				continue
			}
			kept := handlers.items[:0]
			for _, h := range handlers.items {
				if _, ok := isOurs(h); ok {
					removed++
				} else {
					kept = append(kept, h)
				}
			}
			handlers.items = kept
			if len(kept) > 0 {
				keptGroups = append(keptGroups, group)
			}
		}
		groups.items = keptGroups
		if removed > before && len(keptGroups) == 0 {
			hooks.remove(event.key)
		}
	}
	return removed
}

// membersOf returns a copy, safe to range over while removing members.
func membersOf(n *node) []member {
	if n == nil {
		return nil
	}
	return append([]member(nil), n.members...)
}

func mustGet(n *node, key string) *node {
	v, _ := n.get(key)
	return v
}

// Change is what installing or removing hooks did to a settings file.
type Change struct {
	Path string
	// Backup is set when Changed and the file had old contents.
	Changed bool
	Backup  string
	Removed int
	// LeftOut are the events an install did not add, for want of a version of
	// Claude Code that is known to have them.
	LeftOut []string
}

// InstallClaude installs floe's hooks for version v into a Claude Code
// settings file.
func InstallClaude(path string, v Version) (Change, error) {
	var leftOut []string
	ch, err := edit(path, func(data []byte) ([]byte, int, error) {
		out, err := AddClaude(data, v)
		if err != nil {
			return nil, 0, err
		}
		st, err := ClaudeStatus(out, v)
		leftOut = st.LeftOut
		return out, 0, err
	})
	ch.LeftOut = leftOut
	return ch, err
}

// UninstallClaude removes floe's hooks from a Claude Code settings file.
func UninstallClaude(path string) (Change, error) {
	return edit(path, RemoveClaude)
}

// ReadClaudeStatus is ClaudeStatus for the settings file at path.
func ReadClaudeStatus(path string, v Version) (Status, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Status{}, err
	}
	st, err := ClaudeStatus(data, v)
	if err != nil {
		return Status{}, fmt.Errorf("%s: %w", path, err)
	}
	return st, nil
}

// edit backs up and replaces the file atomically, so Claude Code never reads
// half of one. A symlinked settings file (dotfiles) stays a link.
func edit(path string, change func([]byte) ([]byte, int, error)) (Change, error) {
	res := Change{Path: path}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	perm := os.FileMode(0o644)
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return res, err
	default:
		if info, err := os.Stat(path); err == nil {
			perm = info.Mode().Perm()
		}
	}
	out, removed, err := change(data)
	if err != nil {
		return res, fmt.Errorf("%s: %w", path, err)
	}
	res.Removed = removed
	if bytes.Equal(out, data) {
		return res, nil
	}
	if len(data) > 0 {
		res.Backup = path + ".floe-backup"
		if err := atomicfile.Write(res.Backup, data, perm); err != nil {
			return res, err
		}
	}
	if err := atomicfile.Write(path, out, perm); err != nil {
		return res, err
	}
	res.Changed = true
	return res, nil
}
