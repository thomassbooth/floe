package hooks

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/thomassbooth/floe/internal/harness"
)

// opencodeFiles are the plugins of floe's that run in OpenCode and its forks.
//
//go:embed opencode
var opencodeFiles embed.FS

func opencodeFile(name string) []byte {
	data, err := opencodeFiles.ReadFile("opencode/" + name)
	if err != nil {
		panic(err) // it is built in
	}
	return data
}

var opencodeServer = slices.Concat(opencodeFile("server.js"), jsNote())

// opencodePlugins are for OpenCode 2, which loads the directory in its windows,
// and for OpenCode 1, which loads only files beside that in its server, and in
// its interface the directory that tui.json names.
var opencodePlugins = windowPlugins{
	files: ownFiles{
		{"floe/agent.js", opencodeFile("agent.js")},
		{"floe/shown.js", opencodeFile("shown.js")},
		{"floe/tui.js", opencodeFile("tui.js")},
		{"floe/asks.js", opencodeFile("asks.js")},
		{"floe/v1-asks.js", opencodeFile("v1-asks.js")},
		{"floe/package.json", opencodeFile("package.json")},
		{"floe/server.js", opencodeServer},
		{"floe.js", opencodeFile("v1.js")},
	},
	shown: "./plugins/floe",
}

var opencodeHarness = Harness{
	What:         "plugin",
	Name:         harness.OpenCode,
	SettingsPath: opencodePluginsPath("OPENCODE_CONFIG_DIR", "opencode"),
	install:      opencodePlugins.install,
	uninstall:    opencodePlugins.uninstall,
	status:       opencodePlugins.status,
	Answers:      true,
	Inside:       opencodeInside,
	Installed: `OpenCode in a floe window now tells floe what it does and which session the
window shows; outside floe the plugin does nothing. OpenCode 2 loads it at once,
also where it already runs. Restart OpenCode 1, whose tui.json now names the
plugin for its interface.
`,
}

// opencodeInside has OpenCode 2 run a server of its own where the port of its background
// server can be taken by the one outside, or in another sandbox. OpenCode 1 has neither.
func opencodeInside(command []string) []string {
	if !sharedPorts || givesOption(command[1:], "--standalone", "--server") {
		return command
	}
	return withOptionIfKnown(command, "--standalone")
}

// Kilo Code is a fork of OpenCode 1.
var kiloPlugins = windowPlugins{
	files: ownFiles{
		{"floe/agent.js", opencodeFile("agent.js")},
		{"floe/shown.js", opencodeFile("shown.js")},
		{"floe/asks.js", opencodeFile("asks.js")},
		{"floe/v1-asks.js", opencodeFile("v1-asks.js")},
		{"floe/kilo-asks.js", opencodeFile("kilo-asks.js")},
		{"floe/server.js", opencodeServer},
		{"floe.js", opencodeFile("kilo.js")},
	},
	shown: "./plugins/floe/shown.js",
}

var kiloHarness = Harness{
	What:         "plugin",
	Name:         harness.Kilo,
	SettingsPath: opencodePluginsPath("KILO_CONFIG_DIR", "kilo"),
	install:      kiloPlugins.install,
	uninstall:    kiloPlugins.uninstall,
	status:       kiloPlugins.status,
	Answers:      true,
	Installed: `Kilo Code in a floe window now tells floe what it does and which session the
window shows, from its next start on; outside floe the plugin does nothing. Its
tui.json now names the plugin for its interface.
`,
}

// opencodePluginsPath is where a fork of OpenCode looks for the user's plugins:
// in the directory that env names, or else in that of app.
func opencodePluginsPath(env, app string) func(func(string) string) (string, error) {
	return func(getenv func(string) string) (string, error) {
		if dir := getenv(env); dir != "" {
			return filepath.Join(dir, "plugins"), nil
		}
		if dir := getenv("XDG_CONFIG_HOME"); dir != "" {
			return filepath.Join(dir, app, "plugins"), nil
		}
		home, err := userHome(getenv)
		if err != nil {
			return "", fmt.Errorf("find the plugins of %s: %w", harness.Product(app), err)
		}
		return filepath.Join(home, ".config", app, "plugins"), nil
	}
}

// windowPlugins are the plugins of floe's for OpenCode 1 or a fork of it. The
// server finds those in its directory by itself. The terminal interface, which
// alone knows the session it shows, loads only what the user's tui.json lists
// under "plugin", so floe's is named there.
type windowPlugins struct {
	files ownFiles
	// shown is the path of the interface's plugin, as seen from tui.json.
	shown string
}

// interfaceSettings is the tui.json beside a directory of plugins, or its
// tui.jsonc where the user has only that.
func interfaceSettings(plugins string) string {
	dir := filepath.Dir(plugins)
	path := filepath.Join(dir, "tui.json")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if other := filepath.Join(dir, "tui.jsonc"); isFile(other) {
			return other
		}
	}
	return path
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// named finds the list of plugins in the interface's settings, and floe's in it:
// list and at are -1 for what is not there.
func (p windowPlugins) named(data []byte) (list, at int, err error) {
	if len(bytes.TrimSpace(withoutComments(data))) == 0 {
		return -1, -1, nil
	}
	root, err := parseJSON(lastCommas(data, func(plain []byte, i int) { plain[i] = ' ' }))
	if err != nil {
		return 0, 0, err
	}
	if root.kind != objectNode {
		return 0, 0, errors.New("the settings are not an object")
	}
	plugins, ok := root.get("plugin")
	if !ok {
		return -1, -1, nil
	}
	if plugins.kind != arrayNode {
		return 0, 0, errors.New(`"plugin" in the settings is not a list`)
	}
	at = -1
	for i, item := range plugins.items {
		if spec, _ := item.str(); spec == p.shown {
			at = i
		}
	}
	return root.index("plugin"), at, nil
}

func (p windowPlugins) name(data []byte) ([]byte, int, error) {
	list, at, err := p.named(data)
	switch {
	case err != nil || at >= 0:
		return data, 0, err
	case list >= 0:
		return addItem(withoutLastComma(data, []int{list}), []int{list}, "", &node{scalar: p.shown}), 0, nil
	}
	if len(bytes.TrimSpace(withoutComments(data))) == 0 {
		data = append(bytes.Clone(data), "{}\n"...)
	}
	return addItem(withoutLastComma(data, nil), nil, "plugin", &node{kind: arrayNode, items: []*node{{scalar: p.shown}}}), 0, nil
}

// lastCommas calls blank for each comma after the last item of a list or an
// object, which these settings may have, and returns the text without comments
// that blank was given to change.
func lastCommas(data []byte, blank func(plain []byte, i int)) []byte {
	plain := withoutComments(data)
	for i := 0; i < len(plain); i++ {
		switch plain[i] {
		case '"':
			i = stringEnd(plain, i) - 1
		case ',':
			if next := skipSpace(plain, i+1); next < len(plain) && (plain[next] == '}' || plain[next] == ']') {
				blank(plain, i)
			}
		}
	}
	return plain
}

// withoutLastComma takes the comma after the last item at a path out, so that
// another item can follow.
func withoutLastComma(data []byte, path []int) []byte {
	in := findPlaces(withoutComments(data)).at(path)
	if len(in.items) == 0 {
		return data
	}
	last := -1
	lastCommas(data, func(_ []byte, i int) {
		if i >= in.items[len(in.items)-1].end && i < in.end {
			last = i
		}
	})
	if last < 0 {
		return data
	}
	return slices.Delete(bytes.Clone(data), last, last+1)
}

// unname leaves a list that floe's plugin was alone in out as well.
func (p windowPlugins) unname(data []byte) ([]byte, int, error) {
	list, at, err := p.named(data)
	if err != nil || at < 0 {
		return data, 0, err
	}
	data = cutItem(data, []int{list, at})
	if len(findPlaces(withoutComments(data)).at([]int{list}).items) == 0 {
		data = cutItem(data, []int{list})
	}
	return data, 1, nil
}

func (p windowPlugins) status(home Home, dir string) (Status, error) {
	st, err := p.files.status(home, dir)
	if err != nil {
		return st, err
	}
	path := interfaceSettings(dir)
	data, err := home.read(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return Status{}, err
	}
	switch _, at, err := p.named(data); {
	case err != nil:
		return Status{}, fmt.Errorf("%s: %w", path, err)
	case at < 0:
		st.Missing = append(st.Missing, filepath.Base(path))
	default:
		st.Installed = append(st.Installed, filepath.Base(path))
	}
	return st, nil
}

// install names the plugin only once it is there to load.
func (p windowPlugins) install(home Home, dir string) (Change, error) {
	ch, err := p.files.install(home, dir)
	if err != nil {
		return ch, err
	}
	named, err := edit(home, interfaceSettings(dir), p.name)
	ch.Changed = ch.Changed || named.Changed
	ch.Backup = named.Backup
	return ch, err
}

func (p windowPlugins) uninstall(home Home, dir string) (Change, error) {
	path := interfaceSettings(dir)
	named, err := edit(home, path, p.unname)
	if err != nil {
		return Change{Path: dir}, err
	}
	// Settings that floe made for this alone go with it.
	if data, err := home.read(path); err == nil && named.Changed && string(bytes.TrimSpace(data)) == "{}" {
		for _, made := range []string{path, named.Backup} {
			if err := home.remove(made); err != nil && !errors.Is(err, os.ErrNotExist) {
				return Change{Path: dir}, err
			}
		}
		named.Backup = ""
	}
	ch, err := p.files.uninstall(home, dir)
	ch.Changed = ch.Changed || named.Changed
	ch.Backup = named.Backup
	return ch, err
}
