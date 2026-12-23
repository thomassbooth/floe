package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/thomassbooth/floe/internal/harness"
)

var mastraHarness = Harness{
	Name:         harness.MastraCode,
	SettingsPath: MastraHooksPath,
	Install:      InstallMastra,
	Uninstall:    UninstallMastra,
	Status:       ReadMastraStatus,
	Installed: `MastraCode 0.28.0 or later in a floe window now tells floe what it does: type
/hooks reload in one that already runs. Older ones do not say when they start to
work, so floe still goes by their screen. Outside floe the hooks do nothing.
`,
	Read: readMastra,
}

// MastraCommand is ClaudeCommand for MastraCode, which warns about a hook that
// fails.
const MastraCommand = `[ -z "$FLOE_PANE" ] || "${FLOE_BIN:-floe}" agent report --hook --kind mastracode >/dev/null 2>&1 || true`

// mastraEvents are the events that MastraObservations takes in. MastraCode
// passes over ones it does not know, so they need no version.
var mastraEvents = []string{
	"SessionStart",
	"AgentStart",
	"PreToolUse",
	"PostToolUse",
	"PermissionRequest",
	"PermissionResult",
	"SubagentStart",
	"SubagentEnd",
	"Interrupt",
	"AgentEnd",
}

// MastraHooksPath is MastraCode's file for the user's own hooks. Nothing in the
// environment moves it.
func MastraHooksPath(func(string) string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find MastraCode's hooks: %w", err)
	}
	return filepath.Join(home, ".mastracode", "hooks.json"), nil
}

func parseMastra(data []byte) (*node, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return object(), nil
	}
	root, err := parseJSON(data)
	if err != nil {
		return nil, fmt.Errorf("the settings are not valid JSON: %w", err)
	}
	if root.kind != objectNode {
		return nil, errors.New("the settings are not a JSON object")
	}
	return root, nil
}

// mastraHandler has its timeout in milliseconds.
func mastraHandler() *node {
	h := object()
	h.set("type", &node{scalar: "command"})
	h.set("command", &node{scalar: MastraCommand})
	h.set("timeout", &node{scalar: json.Number(fmt.Sprint(hookTimeout * 1000))})
	return h
}

// isCurrentMastra reports whether a handler of floe's is as it installs them.
func isCurrentMastra(h *node) bool {
	command, _ := mustGet(h, "command").str()
	kind, _ := mustGet(h, "type").str()
	return command == MastraCommand && kind == "command" && mustGet(h, "matcher") == nil
}

// AddMastra adds floe's hooks to MastraCode's hooks file, keeping everything
// else.
func AddMastra(data []byte) ([]byte, error) {
	st, err := MastraStatus(data)
	if err != nil {
		return nil, err
	}
	if st.Current() {
		return data, nil
	}
	root, err := parseMastra(data)
	if err != nil {
		return nil, err
	}
	removeMastra(root)
	for _, event := range mastraEvents {
		handlers, ok := root.get(event)
		if !ok {
			handlers = &node{kind: arrayNode}
			root.set(event, handlers)
		}
		if handlers.kind != arrayNode {
			return nil, fmt.Errorf("%s in the settings is not a list", event)
		}
		handlers.items = append(handlers.items, mastraHandler())
	}
	return root.encode(), nil
}

// removeMastra takes out all of floe's handlers and counts them. It also drops
// events it left empty, but not ones that were.
func removeMastra(root *node) int {
	removed := 0
	for _, event := range membersOf(root) {
		if event.value.kind != arrayNode {
			continue
		}
		before := len(event.value.items)
		event.value.items = slices.DeleteFunc(event.value.items, func(h *node) bool {
			_, ours := isOurs(h)
			return ours
		})
		gone := before - len(event.value.items)
		if removed += gone; gone > 0 && len(event.value.items) == 0 {
			root.remove(event.key)
		}
	}
	return removed
}

// MastraStatus says how far floe's hooks are installed in MastraCode's hooks
// file.
func MastraStatus(data []byte) (Status, error) {
	root, err := parseMastra(data)
	if err != nil {
		return Status{}, err
	}
	var st Status
	for _, m := range membersOf(root) {
		if m.value.kind != arrayNode {
			continue
		}
		has := false
		for _, h := range m.value.items {
			if _, ours := isOurs(h); !ours {
				continue
			}
			if has || !isCurrentMastra(h) || !slices.Contains(mastraEvents, m.key) {
				st.Stale++
			} else {
				has = true
				st.Installed = append(st.Installed, m.key)
			}
		}
	}
	for _, event := range mastraEvents {
		if !slices.Contains(st.Installed, event) {
			st.Missing = append(st.Missing, event)
		}
	}
	return st, nil
}

// InstallMastra installs floe's hooks into a MastraCode hooks file.
func InstallMastra(path string) (Change, error) {
	return edit(path, func(data []byte) ([]byte, int, error) {
		out, err := AddMastra(data)
		return out, 0, err
	})
}

// UninstallMastra takes them out again.
func UninstallMastra(path string) (Change, error) {
	return edit(path, func(data []byte) ([]byte, int, error) {
		root, err := parseMastra(data)
		if err != nil {
			return nil, 0, err
		}
		removed := removeMastra(root)
		if removed == 0 {
			return data, 0, nil
		}
		return root.encode(), removed, nil
	})
}

// ReadMastraStatus is MastraStatus for the hooks file at path.
func ReadMastraStatus(path string) (Status, error) { return readStatus(path, MastraStatus) }
