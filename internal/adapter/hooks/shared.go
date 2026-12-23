package hooks

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/lifecycle"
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

// below is homePath in the directory that an environment variable names, if any.
func below(getenv func(string) string, variable, home string, path ...string) (string, error) {
	return homePath(getenv(variable), home, path...)
}

// hookFile is a JSON file of the user's in which an agent looks for its hooks,
// an object "hooks" that lists what to run for each event. It may have comments.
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

func (f hookFile) uninstall(path string) (Change, error) { return edit(path, f.takeOut) }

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
	if data, _, err = f.takeOut(data); err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(withoutComments(data))) == 0 {
		comments := bytes.TrimSpace(data)
		if len(comments) > 0 {
			comments = append(comments, '\n')
		}
		data = append(comments, "{}\n"...)
	}
	root, hooks, err := parseText(data)
	if err != nil {
		return nil, err
	}
	if _, ok := root.get("version"); !ok && f.version != "" {
		data = addItem(data, nil, "version", &node{scalar: json.Number(f.version)})
	}
	if hooks == nil {
		data = addItem(data, nil, "hooks", object())
	}
	for _, event := range f.events {
		if root, hooks, err = parseText(data); err != nil {
			return nil, err
		}
		at := []int{root.index("hooks")}
		list, ok := hooks.get(event)
		switch {
		case !ok:
			data = addItem(data, at, event, &node{kind: arrayNode, items: []*node{f.entry(event)}})
		case list.kind != arrayNode:
			return nil, fmt.Errorf("hooks.%s in the settings is not a list", event)
		default:
			data = addItem(data, append(at, hooks.index(event)), "", f.entry(event))
		}
	}
	return data, nil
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

// takeOut removes floe's hooks and counts them. Groups, events and hooks that
// this leaves empty go as well, but a version stays, as it is not known who put
// it there, and then so do the hooks.
func (f hookFile) takeOut(data []byte) ([]byte, int, error) {
	for n := 0; ; n++ {
		root, _, err := parseText(data)
		if err != nil {
			return nil, 0, err
		}
		path := f.find(root)
		if path == nil {
			return data, n, nil
		}
		for keep := 0; len(path) > keep; {
			if f.version != "" {
				keep = 1
			}
			data = cutItem(data, path)
			path = path[:len(path)-1]
			if len(findPlaces(withoutComments(data)).at(path).items) > 0 {
				break
			}
			if len(path) == groupHooks {
				path = path[:groupHooks-1]
			}
		}
	}
}

// groupHooks is how long the path to the hooks of a group is: hooks, event,
// group, hooks. No other path is that long but one to a group's hook.
const groupHooks = 4

// find returns the path to one of floe's hooks, or nil.
func (f hookFile) find(root *node) []int {
	hooks, _ := root.get("hooks")
	for e, event := range membersOf(hooks) {
		if event.value.kind != arrayNode {
			continue
		}
		for i, entry := range event.value.items {
			path := []int{root.index("hooks"), e, i}
			if _, ok := isOurs(entry); ok && f.flat {
				return path
			}
			handlers := mustGet(entry, "hooks")
			if f.flat || handlers == nil || handlers.kind != arrayNode {
				continue
			}
			for h, handler := range handlers.items {
				if _, ok := isOurs(handler); ok {
					return append(path, entry.index("hooks"), h)
				}
			}
		}
	}
	return nil
}

func parseText(data []byte) (root, hooks *node, err error) {
	return parseSettings(withoutComments(data))
}

func (f hookFile) statusOf(data []byte) (Status, error) {
	_, hooks, err := parseText(data)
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

// reportCommand is what the hooks of a harness that runs them in its own
// process run, as ClaudeCommand is.
func reportCommand(kind string) string {
	return strings.Replace(ClaudeCommand, "--kind "+harness.Claude, "--kind "+kind, 1)
}

// homePath is a path below base, or below dir in the user's home if that is "".
func homePath(base, dir string, below ...string) (string, error) {
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find the hooks: %w", err)
		}
		base = filepath.Join(home, dir)
	}
	return filepath.Join(append([]string{base}, below...)...), nil
}

// told collects what a hook says, all of it in one turn of one agent.
type told struct {
	who  lifecycle.Origin
	turn string
	out  []lifecycle.Observation
}

func (t *told) say(what lifecycle.Claim) {
	t.out = append(t.out, lifecycle.Observation{Who: t.who, Turn: t.turn, What: what})
}

// sayAs is about another agent, whose turn is not known.
func (t *told) sayAs(who lifecycle.Origin, what lifecycle.Claim) {
	t.out = append(t.out, lifecycle.Observation{Who: who, What: what})
}

// childOver ends the agent if it is a subagent, whose work is over.
func (t *told) childOver(why agent.ExitReason) {
	if t.who.Child != "" {
		t.say(lifecycle.Ended{Reason: why})
	}
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(line)
}

// RunByAnother reports whether the process with these arguments is another
// harness than the one its hook is for. Some run Claude Code's hooks as their
// own, whose input is then not what it seems.
func RunByAnother(name string, args []string) bool {
	for i, arg := range args {
		if i > 1 || i == 1 && strings.HasPrefix(arg, "-") {
			break
		}
		if h, ok := harness.OfProgram(arg); ok {
			return h.Name != name
		}
	}
	return false
}
