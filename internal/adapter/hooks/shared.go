package hooks

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/thomassbooth/floe/internal/agent"
)

// What the agents whose hooks run a command have in common.

// quietHook is the command of a hook for an agent of a kind. It is
// ClaudeCommand, but prints nothing at all, for agents that go by the output.
func quietHook(kind string) string {
	return `[ -z "$FLOE_PANE" ] || "${FLOE_BIN:-floe}" agent report --hook --kind ` + kind + ` >/dev/null 2>&1 || true`
}

// readInput reads a hook's stdin.
func readInput[T any](data []byte) (T, error) {
	var in T
	if err := json.Unmarshal(data, &in); err != nil {
		return in, fmt.Errorf("read the hook's input: %w", err)
	}
	return in, nil
}

// callMark is the same for all that hooks say of one tool call. It is a hash, as
// a call can hold a whole file.
func callMark(tool string, input []byte) string {
	sum := sha256.Sum256(append([]byte(tool+" "), input...))
	return hex.EncodeToString(sum[:8])
}

// callID makes up an ID for a call that has none.
func callID(id, tool string, input []byte) agent.ToolCallID {
	if id == "" {
		id = tool + " " + callMark(tool, input)
	}
	return agent.ToolCallID(id)
}

// below returns a path in the directory that an environment variable names, or
// else in one of the user's home. Neither variable nor home need exist.
func below(getenv func(string) string, variable, home string, path ...string) (string, error) {
	dir := ""
	if variable != "" {
		dir = getenv(variable)
	}
	if dir == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find the hooks: %w", err)
		}
		dir = filepath.Join(user, home)
	}
	return filepath.Join(append([]string{dir}, path...)...), nil
}

// hookFile is a JSON file of the user's in which an agent looks for its hooks,
// an object "hooks" that lists what to run for each event.
type hookFile struct {
	events  []string
	command string
	// flat has the commands of an event in one list, not in groups of them.
	flat bool
	// looping are events whose hooks Cursor skips once a hook of the user's has had
	// it go on a few times, unless told not to.
	looping []string
	// version is what the agent wants under "version", if anything.
	version string
}

func (f hookFile) install(path string) (Change, error) {
	return edit(path, func(data []byte) ([]byte, int, error) {
		out, err := f.add(data)
		return out, 0, err
	})
}

func (f hookFile) uninstall(path string) (Change, error) { return edit(path, f.remove) }

func (f hookFile) status(path string) (Status, error) { return readStatus(path, f.statusOf) }

// add puts floe's hooks last, in place of any older ones.
func (f hookFile) add(data []byte) ([]byte, error) {
	st, err := f.statusOf(data)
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
	if _, ok := root.get("version"); !ok && f.version != "" {
		root.set("version", &node{scalar: json.Number(f.version)})
	}
	if hooks == nil {
		hooks = object()
		root.set("hooks", hooks)
	}
	f.takeOut(hooks)
	for _, event := range f.events {
		list, ok := hooks.get(event)
		if !ok {
			list = &node{kind: arrayNode}
			hooks.set(event, list)
		}
		if list.kind != arrayNode {
			return nil, fmt.Errorf("hooks.%s in the settings is not a list", event)
		}
		list.items = append(list.items, f.entry(event))
	}
	return root.encode(), nil
}

func (f hookFile) entry(event string) *node {
	group := commandGroup(f.command)
	if !f.flat {
		return group
	}
	entry := mustGet(group, "hooks").items[0]
	entry.remove("type")
	if slices.Contains(f.looping, event) {
		entry.set("loop_limit", &node{})
	}
	return entry
}

// remove leaves a version where it is, as it is not known who put it there.
func (f hookFile) remove(data []byte) ([]byte, int, error) {
	if !f.flat {
		return removeHooks(data)
	}
	root, hooks, err := parseSettings(data)
	if err != nil {
		return data, 0, err
	}
	removed := f.takeOut(hooks)
	if removed == 0 {
		return data, 0, nil
	}
	return root.encode(), removed, nil
}

func (f hookFile) takeOut(hooks *node) int {
	if !f.flat {
		return removeOurs(hooks)
	}
	removed := 0
	for _, event := range membersOf(hooks) {
		if event.value.kind != arrayNode {
			continue
		}
		var kept []*node
		for _, entry := range event.value.items {
			if _, ok := isOurs(entry); !ok {
				kept = append(kept, entry)
			}
		}
		n := len(event.value.items) - len(kept)
		event.value.items = kept
		if n > 0 && len(kept) == 0 {
			hooks.remove(event.key)
		}
		removed += n
	}
	return removed
}

func (f hookFile) statusOf(data []byte) (Status, error) {
	_, hooks, err := parseSettings(data)
	if err != nil {
		return Status{}, err
	}
	var st Status
	for _, event := range f.events {
		list, _ := hooks.get(event)
		if slices.Contains(f.ours(list), f.command) {
			st.Installed = append(st.Installed, event)
		} else {
			st.Missing = append(st.Missing, event)
		}
	}
	for _, m := range membersOf(hooks) {
		for i, command := range f.ours(m.value) {
			if i > 0 || command != f.command || !slices.Contains(f.events, m.key) {
				st.Stale++
			}
		}
	}
	return st, nil
}

// ours are the commands of floe's hooks for one event.
func (f hookFile) ours(list *node) []string {
	var out []string
	switch {
	case !f.flat:
		eachOurs(list, func(command string) { out = append(out, command) })
	case list != nil && list.kind == arrayNode:
		for _, entry := range list.items {
			if command, ok := isOurs(entry); ok {
				out = append(out, command)
			}
		}
	}
	return out
}
