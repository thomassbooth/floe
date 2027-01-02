package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Claude Code and Codex keep their hooks in the same shape: an object "hooks"
// that lists groups of handlers for each event.

// hookTimeout is in seconds and only bounds a stuck server.
const hookTimeout = 5

// Status is how far floe's hooks are installed in a settings file, for one
// version of the agent.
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

// commandGroup has no matcher, so it runs for every tool and notification.
func commandGroup(command string) *node {
	handler := object()
	handler.set("type", &node{scalar: "command"})
	handler.set("command", &node{scalar: command})
	handler.set("timeout", &node{scalar: json.Number(fmt.Sprint(hookTimeout))})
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
	return command, isOurCommand(command)
}

// hookRun is in the command of every hook of floe's, of any version.
const hookRun = "agent report --hook"

func isOurCommand(command string) bool {
	return strings.Contains(command, hookRun) &&
		(strings.Contains(command, "FLOE_PANE") || strings.Contains(command, "FLOE_BIN"))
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

// removeOurs takes out all of floe's handlers and counts them.
func removeOurs(hooks, before *node) int {
	return filterOurs(hooks, before, func(string, *node) bool { return false })
}

// filterOurs takes out those of floe's handlers that keep refuses, and counts
// them. It also drops groups and events it left empty, but not events that are
// in before, the hooks from before floe's if known.
func filterOurs(hooks, before *node, keep func(event string, handler *node) bool) int {
	removed := 0
	for _, event := range membersOf(hooks) {
		groups := event.value
		if groups.kind != arrayNode {
			continue
		}
		had := removed
		keptGroups := groups.items[:0]
		for _, group := range groups.items {
			handlers := mustGet(group, "hooks")
			if handlers == nil || handlers.kind != arrayNode || len(handlers.items) == 0 {
				keptGroups = append(keptGroups, group)
				continue
			}
			kept := handlers.items[:0]
			for _, h := range handlers.items {
				if _, ok := isOurs(h); ok && !keep(event.key, h) {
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
		if _, stood := before.get(event.key); removed > had && len(keptGroups) == 0 && !stood {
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
	// the agent that is known to have them.
	LeftOut []string
	// Note is what to tell the user after every install, if anything.
	Note string
}

// removeHooks takes floe's hooks out of a settings file and counts them. Before
// is the file from before they were put in, if known.
func removeHooks(data, before []byte) ([]byte, int, error) {
	root, hooks, err := parseSettings(data)
	if err != nil || hooks == nil {
		return data, 0, err
	}
	_, stood, _ := parseSettings(before)
	removed := removeOurs(hooks, stood)
	if removed == 0 {
		return data, 0, nil
	}
	if len(hooks.members) == 0 && stood == nil {
		root.remove("hooks")
	}
	return asItWas(root, before), removed, nil
}

// asItWas writes out settings that floe's hooks were taken out of. An install
// lays out the whole file anew, so if it says the same as before then, it gets
// its old layout back.
func asItWas(root *node, before []byte) []byte {
	out := root.encode()
	if old, err := parseJSON(before); err == nil && bytes.Equal(old.encode(), out) {
		return before
	}
	return out
}

// Uninstall removes floe's hooks from an agent's settings file.
func Uninstall(home Home, path string) (Change, error) { return takeOutOf(home, path, removeHooks) }

// takeOutOf edits a file with a function that takes floe's hooks out of it, and
// that is given the file from before they were put in, or nil if not known.
func takeOutOf(home Home, path string, remove func(data, before []byte) ([]byte, int, error)) (Change, error) {
	return edit(home, path, func(data []byte) ([]byte, int, error) { return remove(data, beforeFloe(home, path)) })
}

const (
	// firstBackup has the file as it was when floe last put its hooks in it.
	firstBackup = ".floe-backup"
	// laterBackup has it as it was before a change since.
	laterBackup = ".floe-backup-2"
)

// beforeFloe returns a file as it was before floe's hooks were put in it, or nil
// if there is no such backup.
func beforeFloe(home Home, path string) []byte {
	real, err := home.real(path)
	if err != nil {
		return nil
	}
	data, err := home.read(real + firstBackup)
	if err != nil || hasOurs(data) {
		return nil
	}
	return data
}

func hasOurs(settings []byte) bool { return bytes.Contains(settings, []byte(hookRun)) }

func behindLink(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

func readStatus(home Home, path string, status func([]byte) (Status, error)) (Status, error) {
	data, err := home.read(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Status{}, err
	}
	st, err := status(data)
	if err != nil {
		return Status{}, fmt.Errorf("%s: %w", path, err)
	}
	return st, nil
}

// edit backs up and replaces the file atomically, so the agent never reads
// half of one. A symlinked settings file (dotfiles) stays a link.
func edit(home Home, path string, change func([]byte) ([]byte, int, error)) (Change, error) {
	res := Change{Path: path}
	path, err := home.real(path)
	if err != nil {
		return res, err
	}
	perm := os.FileMode(0o644)
	data, err := home.read(path)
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
		res.Backup = path + firstBackup
		if hasOurs(data) && beforeFloe(home, path) != nil {
			res.Backup = path + laterBackup
		}
		if err := home.write(res.Backup, data, perm); err != nil {
			return res, err
		}
	}
	if err := home.write(path, out, perm); err != nil {
		return res, err
	}
	res.Changed = true
	return res, nil
}
