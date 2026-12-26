package hooks

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/harness"
)

// Pi and OMP load the extensions in a directory of theirs by themselves. Theirs
// from floe have a part in common, which each has a copy of: a file beside them
// would be loaded as an extension too.
//
//go:embed extension_link.js
var extensionLink []byte

//go:embed pi_extension.js
var piExtension []byte

var piHarness = extensionHarness(harness.Pi, "floe-pi.js", slices.Concat(jsNote(), piExtension), PiExtensionsPath, `Pi in a floe window now tells floe what it does: its turns, its tool calls and
what its extensions ask you. A Pi that already runs does so after /reload.
It takes Pi 0.80.5 or later, and outside floe the extension does nothing.
`)

// extensionHarness is one whose name is not that of any other file of floe's, as
// two agents can be told to use the same directory.
func extensionHarness(name, file string, text []byte, dir func(func(string) string) (string, error), installed string) Harness {
	mark := fmt.Appendf(nil, "// %s \"floe agent install %s\" writes this file again, and \"floe agent\n// uninstall %[2]s\" takes it out.\n\n", fileMark, name)
	files := ownFiles{{name: file, text: slices.Concat(mark, extensionLink, text)}}
	return Harness{
		Name: name, SettingsPath: dir, Installed: installed, What: "extension",
		Install: files.install, Uninstall: files.uninstall, Status: files.status,
	}
}

// PiExtensionsPath is where Pi looks for the user's extensions.
func PiExtensionsPath(getenv func(string) string) (string, error) {
	home, err := os.UserHomeDir()
	dir := getenv("PI_CODING_AGENT_DIR")
	switch below, inHome := strings.CutPrefix(dir, "~"); {
	case inHome && (below == "" || below[0] == '/'), dir == "":
		if err != nil {
			return "", fmt.Errorf("find Pi's extensions: %w", err)
		}
		if dir == "" {
			below = filepath.Join(".pi", "agent")
		}
		dir = filepath.Join(home, below)
	}
	return filepath.Join(dir, "extensions"), nil
}
