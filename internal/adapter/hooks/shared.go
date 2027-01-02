package hooks

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/observed"
)

// What the agents whose hooks run a command have in common.

// quietHook is the command of a hook for an agent of a kind. It is
// ClaudeCommand, but prints nothing at all, for agents that go by the output.
func quietHook(kind string) string {
	return `[ -z "$FLOE_PANE" ] || "${FLOE_BIN:-floe}" agent report --hook --kind ` + kind + ` >/dev/null 2>&1 || true`
}

// heardHook is a command of quietHook's that may print, for the event at which an
// agent is given startNote.
func heardHook(quiet string) string {
	return strings.Replace(quiet, ">/dev/null 2>&1", "2>/dev/null", 1)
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
	return homePath(getenv, getenv(variable), home, path...)
}

// hookFile is a JSON file of the user's in which an agent looks for its hooks,
// an object "hooks" that lists what to run for each event. It may have comments.
type hookFile struct {
	events  []string
	command string
	// start is the event whose hook gives the agent startNote.
	start string
	// flat has the commands of an event in one list, not in groups of them.
	flat bool
	// looping are events whose hooks Cursor skips once a hook of the user's has had
	// it go on a few times, unless told not to.
	looping []string
	// timeout is for an agent that does not count it in seconds.
	timeout int
	// name is for an agent that shows the hooks it runs, by their command if they
	// have none.
	name string
	// version is what the agent wants under "version", if anything.
	version string
}

func (f hookFile) install(home Home, path string) (Change, error) {
	f = f.in(home)
	return edit(home, path, func(data []byte) ([]byte, int, error) {
		out, err := f.add(data, beforeFloe(home, path))
		return out, 0, err
	})
}

func (f hookFile) uninstall(home Home, path string) (Change, error) {
	return takeOutOf(home, path, f.in(home).restore)
}

func (f hookFile) in(home Home) hookFile {
	f.command = home.naming(f.command)
	return f
}

// restore takes floe's hooks out. A file that has not changed since they were put
// in is as before again, down to the last space.
func (f hookFile) restore(data, before []byte) ([]byte, int, error) {
	out, n, err := f.takeOut(data, before)
	if err != nil || n == 0 || len(before) == 0 {
		return out, n, err
	}
	if installed, err := f.add(before, nil); err == nil && bytes.Equal(installed, data) {
		return before, n, nil
	}
	return out, n, nil
}

func (f hookFile) status(home Home, path string) (Status, error) {
	return readStatus(home, path, f.in(home).statusOf)
}

// add puts floe's hooks last, in place of any older ones. Before is as for
// takeOut.
func (f hookFile) add(data, before []byte) ([]byte, error) {
	st, err := f.statusOf(data)
	if err != nil {
		return nil, err
	}
	if st.Current() {
		return data, nil
	}
	if data, _, err = f.takeOut(data, before); err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(withoutComments(data))) == 0 {
		comments := bytes.Clone(bytes.TrimSpace(data))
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

func (f hookFile) commandFor(event string) string {
	if event == f.start {
		return heardHook(f.command)
	}
	return f.command
}

func (f hookFile) entry(event string) *node {
	group := commandGroup(f.commandFor(event))
	entry := mustGet(group, "hooks").items[0]
	if f.timeout != 0 {
		entry.set("timeout", &node{scalar: json.Number(fmt.Sprint(f.timeout))})
	}
	if f.name != "" {
		entry.set("name", &node{scalar: f.name})
	}
	if !f.flat {
		return group
	}
	entry.remove("type")
	if slices.Contains(f.looping, event) {
		entry.set("loop_limit", &node{})
	}
	return entry
}

// takeOut removes floe's hooks and counts them. Groups, events and hooks that
// this leaves empty go as well, unless the events or hooks are in before, the
// file from before floe's if known. A version stays, as it is not known who put
// it there, and then so do the hooks.
func (f hookFile) takeOut(data, before []byte) ([]byte, int, error) {
	_, stood, _ := parseText(before)
	for n := 0; ; n++ {
		root, hooks, err := parseText(data)
		if err != nil {
			return nil, 0, err
		}
		path := f.find(root)
		if path == nil {
			return data, n, nil
		}
		_, eventStood := stood.get(hooks.members[path[1]].key)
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
			if len(path) == 2 && eventStood || len(path) == 1 && stood != nil {
				break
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
		if slices.Contains(f.ours(list), f.commandFor(event)) {
			st.Installed = append(st.Installed, event)
		} else {
			st.Missing = append(st.Missing, event)
		}
	}
	for _, m := range membersOf(hooks) {
		for i, command := range f.ours(m.value) {
			if i > 0 || command != f.commandFor(m.key) || !slices.Contains(f.events, m.key) {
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
func homePath(getenv func(string) string, base, dir string, below ...string) (string, error) {
	if base == "" {
		home, err := userHome(getenv)
		if err != nil {
			return "", fmt.Errorf("find the hooks: %w", err)
		}
		base = filepath.Join(home, dir)
	}
	return filepath.Join(append([]string{base}, below...)...), nil
}

// told collects what a hook says, all of it in one turn of one agent.
type told struct {
	who  observed.Origin
	turn string
	out  []observed.Observation
}

func (t *told) say(what observed.Claim) {
	t.out = append(t.out, observed.Observation{Who: t.who, Turn: t.turn, What: what})
}

// sayAs is about another agent, whose turn is not known.
func (t *told) sayAs(who observed.Origin, what observed.Claim) {
	t.out = append(t.out, observed.Observation{Who: who, What: what})
}

// childOver ends the agent if it is a subagent, whose work is over.
func (t *told) childOver(why agent.ExitReason) {
	if t.who.Child != "" {
		t.say(observed.Ended{Reason: why})
	}
}

// longestPrompt is far more than shows of one, which can be a whole file.
const longestPrompt = 1000

// machinePrompt is one that a harness gives itself, such as the news of a task in
// the background: they put those in a tag, as in <task-notification>.
var machinePrompt = regexp.MustCompile(`^\s*<[a-z]+[-_][a-z_-]+>`)

// sayPrompt says what a person asked for, if a hook has that.
func sayPrompt(say func(observed.Claim), text string) {
	if text = strings.TrimSpace(text); text == "" || machinePrompt.MatchString(text) {
		return
	}
	if r := []rune(text); len(r) > longestPrompt {
		text = string(r[:longestPrompt])
	}
	say(observed.Prompted{Text: text})
}

func firstLine(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(line)
}

// RunByAnother reports whether the process with these arguments is another
// harness than the one its hook is for. Some run Claude Code's hooks as their
// own, whose input is then not what it seems. Named is what FLOE_AGENT says, which
// only counts if the arguments do not tell: an agent run by another inherits it.
func RunByAnother(name string, args []string, named string) bool {
	for _, prog := range programs(args) {
		if h, ok := harness.OfProgram(prog); ok {
			return h.Name != name
		}
	}
	h, ok := harness.Named(strings.TrimSpace(named))
	return ok && h.Name != name
}

// programs are what the arguments of a process say that it runs: the program and
// the script that it may be given.
func programs(args []string) []string {
	if len(args) < 2 {
		return args
	}
	script := args[1:]
	if runsScripts(args[0]) {
		// What follows one of these is code, not a file.
		isCode := func(arg string) bool { return slices.Contains([]string{"-c", "-e", "--eval", "-p", "--print"}, arg) }
		for len(script) > 0 && strings.HasPrefix(script[0], "-") && !isCode(script[0]) {
			script = script[1:]
		}
	}
	if len(script) == 0 || strings.HasPrefix(script[0], "-") {
		return args[:1]
	}
	return []string{args[0], script[0]}
}

// runsScripts reports whether a program takes flags of its own before a script.
func runsScripts(prog string) bool {
	name := filepath.Base(prog)
	return slices.Contains([]string{"node", "nodejs", "bun", "ruby", "perl"}, name) || strings.HasPrefix(name, "python")
}
