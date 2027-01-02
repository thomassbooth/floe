package hooks

import (
	"bytes"
	_ "embed"
	"fmt"
	"path/filepath"

	"github.com/thomassbooth/floe/internal/harness"
)

//go:embed maki/plugin.toml
var makiManifest []byte

//go:embed maki/floe.lua
var makiSource []byte

// makiPlugin has startNote where the source leaves room for it.
var makiPlugin = bytes.Replace(makiSource, []byte("START_NOTE"), luaNote(), 1)

// makiPackage is one that Maki loads because it is there, with what its manifest
// asks for, so that the user's own init.lua and plugin.toml stay as they are.
var makiPackage = ownFiles{
	{"floe/plugin.toml", makiManifest},
	{"floe/plugin/floe.lua", makiPlugin},
}

var makiHarness = Harness{
	What:         "plugin",
	Name:         harness.Maki,
	SettingsPath: MakiPackagesPath,
	install:      makiPackage.install,
	uninstall:    makiPackage.uninstall,
	status:       makiPackage.status,
	Installed: `Maki in a floe window now tells floe what it does: its turns, tool calls,
subagents, and what it asks you. A Maki that already runs does so after /reload.
It takes Maki 0.8.2 or later, and outside floe the plugin does nothing.
`,
	Read: readMaki,
}

// MakiPackagesPath is where Maki looks for the packages that a user puts in
// place by hand, in a group that is floe's.
func MakiPackagesPath(getenv func(string) string) (string, error) {
	data := getenv("XDG_DATA_HOME")
	if data == "" {
		home, err := userHome(getenv)
		if err != nil {
			return "", fmt.Errorf("find Maki's packages: %w", err)
		}
		data = filepath.Join(home, ".local", "share")
	}
	return filepath.Join(data, "maki", "site", "pack", "floe", "start"), nil
}
