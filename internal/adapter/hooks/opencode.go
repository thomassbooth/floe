package hooks

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"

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

// opencodePlugins are for OpenCode 2, which loads the directory in its windows,
// and for OpenCode 1, which loads only files beside that.
var opencodePlugins = ownFiles{
	{"floe/agent.js", opencodeFile("agent.js")},
	{"floe/tui.js", opencodeFile("tui.js")},
	{"floe/asks.js", opencodeFile("asks.js")},
	{"floe/package.json", opencodeFile("package.json")},
	{"floe/server.js", opencodeFile("server.js")},
	{"floe.js", opencodeFile("v1.js")},
}

var opencodeHarness = Harness{
	What:         "plugin",
	Name:         harness.OpenCode,
	SettingsPath: opencodePluginsPath("OPENCODE_CONFIG_DIR", "opencode"),
	Install:      opencodePlugins.install,
	Uninstall:    opencodePlugins.uninstall,
	Status:       opencodePlugins.status,
	Answers:      true,
	Installed: `OpenCode in a floe window now tells floe what it does and which session the
window shows; outside floe the plugin does nothing. OpenCode 2 loads it at once,
also where it already runs. Restart OpenCode 1.
`,
}

// Kilo Code is a fork of OpenCode 1.
var kiloPlugins = ownFiles{
	{"floe/agent.js", opencodeFile("agent.js")},
	{"floe/asks.js", opencodeFile("asks.js")},
	{"floe/kilo-asks.js", opencodeFile("kilo-asks.js")},
	{"floe/server.js", opencodeFile("server.js")},
	{"floe.js", opencodeFile("kilo.js")},
}

var kiloHarness = Harness{
	What:         "plugin",
	Name:         harness.Kilo,
	SettingsPath: opencodePluginsPath("KILO_CONFIG_DIR", "kilo"),
	Install:      kiloPlugins.install,
	Uninstall:    kiloPlugins.uninstall,
	Status:       kiloPlugins.status,
	Answers:      true,
	Installed: `Kilo Code in a floe window now tells floe what it does, from its next start on;
outside floe the plugin does nothing.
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
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find the plugins of %s: %w", harness.Product(app), err)
		}
		return filepath.Join(home, ".config", app, "plugins"), nil
	}
}
