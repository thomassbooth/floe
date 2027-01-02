package hooks

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// CodexCommand is ClaudeCommand for Codex. It asks for no window, as Codex's
// background server may have been started outside floe. Codex asks the user to
// trust a hook again whenever its command or timeout changes, so neither should.
const CodexCommand = `"${FLOE_BIN:-floe}" agent report --hook --kind codex 2>/dev/null || true`

// codexEvents are the events that CodexObservations takes in. Codex passes over
// ones it does not know, so they need no version.
var codexEvents = []string{
	"SessionStart",
	"UserPromptSubmit",
	"PreToolUse",
	"PermissionRequest",
	"PostToolUse",
	"SubagentStart",
	"SubagentStop",
	"Stop",
	"Interrupt",
	"SessionEnd",
	"PostModelRequest",
}

// CodexHooksPath is Codex's user hooks file.
func CodexHooksPath(getenv func(string) string) (string, error) {
	if dir := getenv("CODEX_HOME"); dir != "" {
		return filepath.Join(dir, "hooks.json"), nil
	}
	home, err := userHome(getenv)
	if err != nil {
		return "", fmt.Errorf("find Codex's hooks: %w", err)
	}
	return filepath.Join(home, ".codex", "hooks.json"), nil
}

// AddCodex adds floe's hooks to Codex's hooks file, keeping everything else.
// Codex remembers which hooks it trusts by their place in the file, so an older
// hook of floe's is updated where it is and new ones go last: otherwise the
// user would have to trust their own hooks again.
func AddCodex(home Home, data []byte) ([]byte, error) {
	command := home.naming(CodexCommand)
	st, err := CodexStatus(home, data)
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
	has := map[string]bool{}
	filterOurs(hooks, nil, func(event string, handler *node) bool {
		if has[event] || !slices.Contains(codexEvents, event) {
			return false
		}
		has[event] = true
		handler.set("command", &node{scalar: command})
		return true
	})
	for _, event := range codexEvents {
		if has[event] {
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
		groups.items = append(groups.items, commandGroup(command))
	}
	return root.encode(), nil
}

// CodexStatus says how far floe's hooks are installed in Codex's hooks file.
func CodexStatus(home Home, data []byte) (Status, error) {
	want := home.naming(CodexCommand)
	_, hooks, err := parseSettings(data)
	if err != nil {
		return Status{}, err
	}
	var st Status
	for _, event := range codexEvents {
		groups, _ := hooks.get(event)
		current := false
		eachOurs(groups, func(command string) { current = current || command == want })
		if current {
			st.Installed = append(st.Installed, event)
		} else {
			st.Missing = append(st.Missing, event)
		}
	}
	for _, m := range membersOf(hooks) {
		known := slices.Contains(codexEvents, m.key)
		eachOurs(m.value, func(command string) {
			if command != want || !known {
				st.Stale++
			}
		})
	}
	return st, nil
}

// InstallCodex installs floe's hooks into a Codex hooks file.
func InstallCodex(home Home, path string) (Change, error) {
	return edit(home, path, func(data []byte) ([]byte, int, error) {
		out, err := AddCodex(home, data)
		return out, 0, err
	})
}

// ReadCodexStatus is CodexStatus for the hooks file at path.
func ReadCodexStatus(home Home, path string) (Status, error) {
	return readStatus(home, path, func(data []byte) (Status, error) { return CodexStatus(home, data) })
}

// CodexShared reports whether a hook run by a process with these arguments comes
// from Codex's background server. That runs the hooks of every window's Codex,
// all with the environment of the one that happened to start it, so only their
// conversation tells whose they are.
func CodexShared(args []string) bool { return slices.Contains(args, "app-server") }

const codexNoDaemon = "--no-daemon"

// codexAlone leaves a Codex alone that does not know the option, as it would not
// start with it.
func codexAlone(command []string) []string {
	for _, arg := range command[1:] {
		if name, _, _ := strings.Cut(arg, "="); name == codexNoDaemon || name == "--remote" {
			return command
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), codexHelpTimeout)
	defer cancel()
	help, err := exec.CommandContext(ctx, command[0], "--help").Output()
	if err != nil || !bytes.Contains(help, []byte(codexNoDaemon)) {
		return command
	}
	return slices.Insert(slices.Clone(command), 1, codexNoDaemon)
}

// codexHelpTimeout allows for macOS scanning a program that is new to it.
const codexHelpTimeout = 10 * time.Second

// codexInside has Codex go without a sandbox of its own where that cannot work, as every
// command that it runs would fail. It still asks as it does outside. It also goes without the
// background server, which all windows of a sandbox would share, so that nothing told floe
// which of them a hook is from.
func codexInside(command []string) []string {
	args := command[1:]
	if noNesting && !givesOption(args, "--sandbox", "-s", "--dangerously-bypass-approvals-and-sandbox", "--yolo", "--approve-for-me") {
		command = withOptions(command, "--sandbox", "danger-full-access")
	}
	if !givesOption(args, codexNoDaemon, "--remote") {
		command = withOptionIfKnown(command, codexNoDaemon)
	}
	return command
}
