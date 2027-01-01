package hooks

import (
	"cmp"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/thomassbooth/floe/internal/harness"
)

//go:embed letta_mod.mjs
var lettaMod []byte

var lettaFiles = ownFiles{{name: "floe.mjs", text: lettaMod}}

var lettaHarness = Harness{
	What:         "mod",
	Name:         harness.Letta,
	SettingsPath: LettaModsDir,
	install:      lettaFiles.install,
	uninstall:    lettaFiles.uninstall,
	status:       lettaFiles.status,
	Installed: `Letta Code in a floe window now tells floe when it works, uses tools and is
done, and of its subagents, from the next time you start it, or type /reload in
it. It does not tell of approvals, or of turns that you interrupt or that fail:
floe sees those on its screen. Outside floe the mod does nothing.
`,
	// Letta Code reads the shared skills of a project, but not the user's.
	skillDir: func(_ string, getenv func(string) string) (string, error) {
		home := cmp.Or(strings.TrimSpace(getenv("LETTA_CONFIG_DIR")), strings.TrimSpace(getenv("LETTA_HOME")))
		return homePath(getenv, home, ".letta", "skills")
	},
}

// LettaModsDir is where Letta Code looks for the user's mods.
func LettaModsDir(getenv func(string) string) (string, error) {
	for _, name := range []string{"LETTA_MODS_DIR", "LETTA_EXTENSIONS_DIR"} {
		if dir := strings.TrimSpace(getenv(name)); dir != "" {
			return dir, nil
		}
	}
	config := strings.TrimSpace(getenv("LETTA_CONFIG_DIR"))
	dir, err := homePath(getenv, config, ".letta", "mods")
	if err != nil {
		return "", fmt.Errorf("find Letta Code's mods: %w", err)
	}
	// Where only its older directory is there, Letta reads that. Making the newer
	// one would hide what the user has in it.
	if older := filepath.Join(filepath.Dir(dir), "extensions"); !isDir(dir) && isDir(older) {
		return older, nil
	}
	return dir, nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
