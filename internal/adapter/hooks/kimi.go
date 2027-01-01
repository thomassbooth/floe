package hooks

import (
	"bytes"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/harness"
)

var kimiHarness = Harness{
	Name:         harness.Kimi,
	SettingsPath: KimiConfigPath,
	install: func(home Home, path string) (Change, error) {
		v := kimiVersion()
		if v.Known() && !v.atLeast(kimiSince) {
			return Change{Path: path}, fmt.Errorf("floe's hooks need Kimi Code %s or later, and this is %s: older ones do not say which agent a hook is about", kimiSince, v)
		}
		ch, err := InstallKimi(home, path)
		if !v.Known() {
			ch.Note = kimiNote
		}
		return ch, err
	},
	uninstall: UninstallKimi,
	status:    ReadKimiStatus,
	Installed: `Kimi Code in a floe window now tells floe what it does, sessions already
running included unless you turned off its file watching: type /reload in
those. Outside floe the hooks do nothing.
`,
	Read: readKimi,
}

// kimiSince is the first version whose hooks say if they are of a subagent. A
// subagent's Stop is the same as its parent's in others.
var kimiSince = Version{numbers: []int{2, 11, 0}, text: "2.11.0"}

var kimiNote = fmt.Sprintf(`
The hooks need Kimi Code %s or later. floe could not tell which one you have.
`, kimiSince)

var kimiVersionLine = regexp.MustCompile(`^((\d+(?:\.\d+)+)(-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?)\s*$`)

func kimiVersion() Version { return programVersion("kimi", kimiVersionLine, versionTimeout) }

// KimiCommand is ClaudeCommand for Kimi Code. What a hook prints can end up in
// the conversation.
var KimiCommand = quietHook(harness.Kimi)

// kimiEvents are the events that KimiObservations takes in. A version that does
// not know one refuses the whole file.
var kimiEvents = []string{
	"SessionStart",
	"TurnStarted",
	"PreToolUse",
	"PermissionRequest",
	"PermissionResult",
	"PostToolUse",
	"PostToolUseFailure",
	"TaskStarted",
	"Stop",
	"StopFailure",
	"Interrupt",
	"SessionEnd",
}

func kimiCommandFor(event string) string {
	if event == "SessionStart" {
		return heardHook(KimiCommand)
	}
	return KimiCommand
}

// KimiConfigPath is Kimi Code's settings file, the only one that it reads the
// user's hooks from. A plugin has to be installed from within Kimi Code.
func KimiConfigPath(getenv func(string) string) (string, error) {
	if dir := getenv("KIMI_CODE_HOME"); dir != "" {
		return filepath.Join(dir, "config.toml"), nil
	}
	home, err := userHome(getenv)
	if err != nil {
		return "", fmt.Errorf("find Kimi Code's settings: %w", err)
	}
	return filepath.Join(home, ".kimi-code", "config.toml"), nil
}

const kimiMark = "# Installed by floe: floe agent uninstall kimi takes these hooks out."

// kimiTables returns the tables of the settings, or an error if hooks cannot be
// added to them.
func kimiTables(data []byte) ([]tomlTable, error) {
	tables, err := readTables(data)
	if err != nil {
		return nil, err
	}
	errOtherForm := errors.New("the hooks in the settings are not written as [[hooks]] tables, which floe needs to add its own: write them so and try again")
	if slices.Contains(tables[0].keys, "hooks") {
		return nil, errOtherForm
	}
	listed := false
	for _, t := range tables {
		if !t.named("hooks") {
			continue
		}
		listed = listed || t.list && len(t.path) == 1
		switch {
		case !listed || !t.list && len(t.path) == 1:
			return nil, errOtherForm
		case !t.list:
			line := 1 + bytes.Count(data[:t.start], []byte("\n"))
			return nil, fmt.Errorf("line %d of the settings has [%s], a table within a hook, and floe only reads hooks that are one [[hooks]] table each: write it in the hook itself, as %s = { ... }, and try again",
				line, strings.Join(t.path, "."), strings.Join(t.path[1:], "."))
		}
	}
	return tables, nil
}

// kimiOurs returns the command of a table that is a hook of floe's.
func kimiOurs(t tomlTable) (string, bool) {
	command := t.texts["command"]
	return command, t.list && t.named("hooks") && len(t.path) == 1 && isOurCommand(command)
}

// AddKimi adds floe's hooks at the end of Kimi Code's settings, and leaves the
// rest as it is.
func AddKimi(home Home, data []byte) ([]byte, error) {
	st, err := KimiStatus(home, data)
	if err != nil {
		return nil, err
	}
	if st.Current() {
		return data, nil
	}
	if _, err := kimiTables(data); err != nil {
		return nil, err
	}
	out, _, err := RemoveKimi(data)
	if err != nil {
		return nil, err
	}
	var add strings.Builder
	if len(out) > 0 {
		add.WriteString("\n")
	}
	add.WriteString(kimiMark + "\n")
	for i, event := range kimiEvents {
		if i > 0 {
			add.WriteString("\n")
		}
		fmt.Fprintf(&add, "[[hooks]]\nevent = %q\ncommand = '%s'\ntimeout = %d\n", event, home.naming(kimiCommandFor(event)), hookTimeout)
	}
	text := add.String()
	if bytes.Contains(data, []byte("\r\n")) {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	return append(bytes.Clone(out), text...), nil
}

// RemoveKimi takes floe's hooks out of Kimi Code's settings and counts them.
func RemoveKimi(data []byte) ([]byte, int, error) {
	tables, err := readTables(data)
	if err != nil {
		return nil, 0, err
	}
	out, removed := data, 0
	for _, t := range slices.Backward(tables) {
		if _, ours := kimiOurs(t); !ours {
			continue
		}
		before, after := out[:t.start], out[t.end:]
		if line, rest := lastLine(before); strings.TrimSpace(line) == kimiMark {
			before = rest
		}
		if line, rest := lastLine(before); line == "\n" || line == "\r\n" {
			before = rest
		} else if len(after) == 0 {
			// The file did not end in a line break before.
			before = bytes.TrimSuffix(bytes.TrimSuffix(before, []byte("\n")), []byte("\r"))
		}
		out = slices.Concat(before, after)
		removed++
	}
	return out, removed, nil
}

// lastLine splits off the last line, with its end.
func lastLine(data []byte) (line string, rest []byte) {
	i := bytes.LastIndexByte(bytes.TrimSuffix(data, []byte("\n")), '\n') + 1
	return string(data[i:]), data[:i]
}

// KimiStatus says how far floe's hooks are installed in Kimi Code's settings.
func KimiStatus(home Home, data []byte) (Status, error) {
	tables, err := readTables(data)
	if err != nil {
		return Status{}, err
	}
	var st Status
	has := map[string]bool{}
	for _, t := range tables {
		command, ours := kimiOurs(t)
		if !ours {
			continue
		}
		event := t.texts["event"]
		if command != home.naming(kimiCommandFor(event)) || t.texts["matcher"] != "" || has[event] || !slices.Contains(kimiEvents, event) {
			st.Stale++
		} else {
			has[event] = true
		}
	}
	for _, event := range kimiEvents {
		if has[event] {
			st.Installed = append(st.Installed, event)
		} else {
			st.Missing = append(st.Missing, event)
		}
	}
	return st, nil
}

// InstallKimi installs floe's hooks into Kimi Code's settings.
func InstallKimi(home Home, path string) (Change, error) {
	return edit(home, path, func(data []byte) ([]byte, int, error) {
		out, err := AddKimi(home, data)
		return out, 0, err
	})
}

// UninstallKimi takes them out again.
func UninstallKimi(home Home, path string) (Change, error) { return edit(home, path, RemoveKimi) }

// ReadKimiStatus is KimiStatus for the settings file at path.
func ReadKimiStatus(home Home, path string) (Status, error) {
	return readStatus(home, path, func(data []byte) (Status, error) { return KimiStatus(home, data) })
}
