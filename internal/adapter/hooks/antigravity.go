package hooks

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/thomassbooth/floe/internal/harness"
)

// antigravityHook is the name that floe's hooks go by in Antigravity's file,
// which maps names to hooks for any of the events.
const antigravityHook = "floe"

// antigravityEvents are the events floe listens to, with what its hook has to
// print. Antigravity takes no output for a mistake, and before 1.5.25 refused
// the tool call for it.
var antigravityEvents = []struct{ name, answer string }{
	{antigravityStart, `{}`},
	{"PreToolUse", `{}`},
	{"PostToolUse", `{}`},
	{"PreInvocation", `{}`},
	{"Stop", `{"decision":"allow"}`},
}

// antigravityStart is the event whose hook gives the agent startNote.
const antigravityStart = "SessionStart"

func antigravityCommand(event, answer string) string {
	if event == antigravityStart {
		// The answer has to be one JSON document, so it is floe's or this one.
		return `note=$(` + reportCommand(harness.Antigravity) + `); [ -n "$note" ] || note='` + answer + `'; printf '%s\n' "$note"`
	}
	return reportCommand(harness.Antigravity) + `; echo '` + answer + `'`
}

const antigravityInstalled = `Antigravity CLI 1.5.22 or later in a floe window now tells floe what it does,
from the next time you start it. It has no hook for a permission prompt, so that
floe sees on its screen. Outside floe the hooks do nothing.
`

var antigravityHarness = Harness{
	Name:         harness.Antigravity,
	SettingsPath: AntigravityHooksPath,
	install: func(home Home, path string) (Change, error) {
		return edit(home, path, func(data []byte) ([]byte, int, error) {
			out, err := addAntigravity(home, data)
			return out, 0, err
		})
	},
	uninstall: func(home Home, path string) (Change, error) { return takeOutOf(home, path, removeAntigravity) },
	status: func(home Home, path string) (Status, error) {
		return readStatus(home, path, func(data []byte) (Status, error) { return antigravityStatus(home, data) })
	},
	Installed: antigravityInstalled,
	Read:      readAntigravity,
	Shared:    antigravityShared,
}

// AntigravityHooksPath is the user's hooks file. Antigravity's app and its IDE
// read it too, and no variable moves it.
func AntigravityHooksPath(getenv func(string) string) (string, error) {
	path, err := homePath(getenv, "", ".gemini", "config", "hooks.json")
	if err != nil {
		return "", fmt.Errorf("find Antigravity's hooks: %w", err)
	}
	return path, nil
}

// antigravityShared is for the server that windows can share since 1.6.0, and
// the daemon for remote control. They have the environment of whichever window
// started them.
func antigravityShared(args []string) bool {
	return len(args) > 1 && (args[1] == "server" || args[1] == "remote-control")
}

func parseAntigravity(data []byte) (root, ours *node, err error) {
	root, _, err = parseSettings(data)
	if err != nil {
		return nil, nil, err
	}
	ours, ok := root.get(antigravityHook)
	if !ok {
		return root, nil, nil
	}
	foreign := ours.kind != objectNode
	for _, h := range antigravityHandlers(ours) {
		_, is := isOurs(h.handler)
		foreign = foreign || !is
	}
	if foreign {
		return nil, nil, errors.New(`the hook named "floe" is not floe's`)
	}
	return root, ours, nil
}

type antigravityHandler struct {
	event   string
	handler *node
}

// antigravityHandlers returns the handlers of a named hook. Those for tools are
// in groups that have a matcher.
func antigravityHandlers(hook *node) []antigravityHandler {
	var out []antigravityHandler
	for _, event := range membersOf(hook) {
		if event.value.kind != arrayNode {
			continue
		}
		for _, item := range event.value.items {
			if group := mustGet(item, "hooks"); group != nil && group.kind == arrayNode {
				for _, h := range group.items {
					out = append(out, antigravityHandler{event.key, h})
				}
			} else {
				out = append(out, antigravityHandler{event.key, item})
			}
		}
	}
	return out
}

func antigravityStatus(home Home, data []byte) (Status, error) {
	_, ours, err := parseAntigravity(data)
	if err != nil {
		return Status{}, err
	}
	var st Status
	current := map[string]bool{}
	for _, h := range antigravityHandlers(ours) {
		command, _ := isOurs(h.handler)
		i := slices.IndexFunc(antigravityEvents, func(e struct{ name, answer string }) bool { return e.name == h.event })
		if i >= 0 && command == home.naming(antigravityCommand(h.event, antigravityEvents[i].answer)) {
			current[h.event] = true
		} else {
			st.Stale++
		}
	}
	for _, e := range antigravityEvents {
		if current[e.name] {
			st.Installed = append(st.Installed, e.name)
		} else {
			st.Missing = append(st.Missing, e.name)
		}
	}
	return st, nil
}

// addAntigravity leaves the hook disabled if the user did that, as /hooks lets
// them.
func addAntigravity(home Home, data []byte) ([]byte, error) {
	st, err := antigravityStatus(home, data)
	if err != nil || st.Current() {
		return data, err
	}
	root, old, err := parseAntigravity(data)
	if err != nil {
		return nil, err
	}
	ours := object()
	if enabled, ok := old.get("enabled"); ok {
		ours.set("enabled", enabled)
	}
	for _, e := range antigravityEvents {
		item := commandGroup(home.naming(antigravityCommand(e.name, e.answer)))
		if e.name != "PreToolUse" && e.name != "PostToolUse" {
			item = mustGet(item, "hooks").items[0]
		}
		ours.set(e.name, &node{kind: arrayNode, items: []*node{item}})
	}
	root.set(antigravityHook, ours)
	return root.encode(), nil
}

func removeAntigravity(data, before []byte) ([]byte, int, error) {
	root, ours, err := parseAntigravity(data)
	if err != nil || ours == nil {
		return data, 0, err
	}
	old, _, _ := parseSettings(before)
	if empty, stood := old.get(antigravityHook); stood {
		root.set(antigravityHook, empty)
	} else {
		root.remove(antigravityHook)
	}
	return asItWas(root, before), len(antigravityHandlers(ours)), nil
}

// AntigravityInput is the part of a hook's stdin that floe reads.
type AntigravityInput struct {
	Event        string `json:"hookEventName"`
	Conversation string `json:"conversationId"`
	// Root is the conversation in the window, which differs for a subagent. It
	// is empty before 1.5.22.
	Root       string `json:"rootConversationId"`
	Dir        string `json:"cwd"`
	Transcript string `json:"transcriptPath"`
	LastInput  string `json:"lastUserInput"`
	Call       struct {
		ID   string          `json:"id"`
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"toolCall"`
	Reason string `json:"terminationReason"`
	Error  string `json:"error"`
}
