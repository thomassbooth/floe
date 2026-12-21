// Package hooks connects coding agents to floe. It installs hooks into an
// agent's settings that run "floe agent report", and works out what an
// agent is doing from what it tells those hooks.
package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/thomassbooth/floe/internal/atomicfile"
	"github.com/thomassbooth/floe/internal/domain"
)

// ClaudeCommand is the command floe's Claude Code hooks run, for every
// event. Outside floe FLOE_PANE is unset and it does nothing. It runs the
// floe that started the server, from FLOE_BIN, so the hook always speaks
// to a server of its own build, or else the floe on the PATH. It works
// out the state from the event itself, so a newer floe can map events
// better without the hooks being installed again, and it always exits 0,
// so it can never get in the agent's way.
const ClaudeCommand = `[ -z "$FLOE_PANE" ] || "${FLOE_BIN:-floe}" agent report --hook --kind claude 2>/dev/null || true`

// claudeTimeout is how many seconds Claude Code gives a hook before giving
// up on it. A report takes milliseconds; this only bounds a stuck server.
const claudeTimeout = 5

// ClaudeEvents are the Claude Code hook events floe listens to. They are
// those whose meaning for the state is clear and that every recent Claude
// Code knows: an event name a version does not know could make it reject
// the whole settings file. SubagentStop is old enough to be one of them,
// and the only word that a subagent finished.
var ClaudeEvents = []string{
	"SessionStart",
	"UserPromptSubmit",
	"PreToolUse",
	"PostToolUse",
	"PostToolUseFailure",
	"Notification",
	"Stop",
	"StopFailure",
	"SubagentStop",
	"SessionEnd",
}

// ClaudeInput is the part of what Claude Code gives a hook on stdin that
// floe reads.
type ClaudeInput struct {
	Event            string `json:"hook_event_name"`
	NotificationType string `json:"notification_type"`
	Message          string `json:"message"`
	// Reason says why a session ended, and Source why one started.
	Reason string `json:"reason"`
	Source string `json:"source"`
	// AgentID and AgentType name the subagent an event comes from. Events
	// from the main agent have neither.
	AgentID   string `json:"agent_id"`
	AgentType string `json:"agent_type"`
	// ToolName is the tool a tool event is about, and ToolInput and
	// ToolResponse what it was given and returned. They differ from tool
	// to tool, so they are read only when needed, and input that does
	// not fit never spoils the rest.
	ToolName     string          `json:"tool_name"`
	ToolInput    json.RawMessage `json:"tool_input"`
	ToolResponse json.RawMessage `json:"tool_response"`
	// LastAssistantMessage is what an agent or subagent said last as it
	// stopped.
	LastAssistantMessage string `json:"last_assistant_message"`
	// BackgroundTasks lists what still runs in the background as the
	// agent stops. Older versions leave it out.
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

// ClaudeState says what a hook event means for the agent's state. It
// reports false for events that say nothing about it, such as a
// notification that a login worked.
func ClaudeState(in ClaudeInput) (domain.AgentState, bool) {
	switch in.Event {
	case "SessionStart":
		return domain.AgentIdle, true
	case "UserPromptSubmit", "PreToolUse", "PostToolUse", "PostToolUseFailure":
		return domain.AgentWorking, true
	case "Stop", "StopFailure":
		return domain.AgentIdle, true
	case "SessionEnd":
		// /clear and /resume end one conversation and start another in
		// the same, still running, Claude Code.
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

// ClaudeSettingsPath is Claude Code's user settings file: settings.json in
// CLAUDE_CONFIG_DIR, or else in ~/.claude.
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

// Status is how far floe's hooks are installed in a settings file.
type Status struct {
	// Installed lists the events that run floe's current hook, and
	// Missing those that do not.
	Installed, Missing []string
	// Stale counts hooks of floe's that run an older command.
	Stale int
}

// Current reports whether every hook is installed and up to date.
func (s Status) Current() bool { return len(s.Missing) == 0 && s.Stale == 0 }

// None reports whether no hook of floe's is installed at all.
func (s Status) None() bool { return len(s.Installed) == 0 && s.Stale == 0 }

// AddClaude adds floe's hooks to the contents of a Claude Code settings
// file, replacing any it had before and keeping everything else. Settings
// that have them already come back as they were.
func AddClaude(data []byte) ([]byte, error) {
	if st, err := ClaudeStatus(data); err != nil {
		return nil, err
	} else if st.Current() {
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
	for _, event := range ClaudeEvents {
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

// RemoveClaude takes floe's hooks out of the contents of a Claude Code
// settings file and reports how many there were. Hooks of anyone else's
// stay as they are.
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

// ClaudeStatus says how far floe's hooks are installed in the contents of
// a Claude Code settings file.
func ClaudeStatus(data []byte) (Status, error) {
	_, hooks, err := parseSettings(data)
	if err != nil {
		return Status{}, err
	}
	var st Status
	for _, event := range ClaudeEvents {
		current := false
		groups, _ := hooks.get(event)
		eachOurs(groups, func(command string) {
			current = current || command == ClaudeCommand
		})
		if current {
			st.Installed = append(st.Installed, event)
		} else {
			st.Missing = append(st.Missing, event)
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

// claudeGroup is the matcher group floe adds to each event. It has no
// matcher, so it runs for every tool and every kind of notification.
func claudeGroup() *node {
	handler := object()
	handler.set("type", &node{scalar: "command"})
	handler.set("command", &node{scalar: ClaudeCommand})
	handler.set("timeout", &node{scalar: json.Number(fmt.Sprint(claudeTimeout))})
	group := object()
	group.set("hooks", &node{kind: arrayNode, items: []*node{handler}})
	return group
}

// parseSettings reads a settings file's contents, which may be empty, and
// returns it with its hooks, if it has any.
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

// isOurs reports whether a hook handler is one floe installed, of this
// version or an older one.
func isOurs(handler *node) (string, bool) {
	command, _ := mustGet(handler, "command").str()
	return command, strings.Contains(command, "FLOE_PANE") && strings.Contains(command, "agent report --hook")
}

// eachOurs calls fn with the command of each of floe's handlers in an
// event's matcher groups.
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

// removeOurs deletes floe's handlers from every event, then any matcher
// group and event left empty by that, and reports how many it deleted.
// Groups and events that were empty already stay.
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

// membersOf returns a copy of an object's members, safe to range over
// while removing them.
func membersOf(n *node) []member {
	if n == nil {
		return nil
	}
	return append([]member(nil), n.members...)
}

// mustGet returns an object's key, or nil.
func mustGet(n *node, key string) *node {
	v, _ := n.get(key)
	return v
}

// Change is what installing or removing hooks did to a settings file.
type Change struct {
	// Path is the settings file.
	Path string
	// Changed is set when the file was written, and Backup is then where
	// its old contents were kept, if it had any.
	Changed bool
	Backup  string
	// Removed counts the hooks taken out.
	Removed int
}

// InstallClaude installs floe's hooks into the Claude Code settings file
// at path.
func InstallClaude(path string) (Change, error) {
	return edit(path, func(data []byte) ([]byte, int, error) {
		out, err := AddClaude(data)
		return out, 0, err
	})
}

// UninstallClaude removes floe's hooks from the Claude Code settings file
// at path.
func UninstallClaude(path string) (Change, error) {
	return edit(path, RemoveClaude)
}

// ReadClaudeStatus says how far floe's hooks are installed in the Claude
// Code settings file at path.
func ReadClaudeStatus(path string) (Status, error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Status{}, err
	}
	st, err := ClaudeStatus(data)
	if err != nil {
		return Status{}, fmt.Errorf("%s: %w", path, err)
	}
	return st, nil
}

// edit rewrites a settings file with change, unless that leaves it as it
// was. The old contents go to a backup beside it first, and the file is
// replaced in one step, so Claude Code never reads half of one. A settings
// file that is a link, as when kept with dotfiles, stays one: the file it
// points to is written.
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
