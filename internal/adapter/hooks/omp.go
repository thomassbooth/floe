package hooks

import (
	"cmp"
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/harness"
)

//go:embed omp_asks.js
var ompAsks []byte

//go:embed omp_extension.js
var ompExtension []byte

var ompHarness = func() Harness {
	h := extensionHarness(harness.OMP, "floe-omp.js", slices.Concat(ompAsks, ompExtension), OMPExtensionsPath, `OMP in a floe window now tells floe what it does: its turns, tool calls,
subagents, and what it asks you. An OMP that already runs does so once you
start it again. Outside floe the extension does nothing.
`)
	h.Answers = true
	return h
}()

// ompProfile is what OMP takes for the name of a profile.
var ompProfile = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// OMPExtensionsPath is where OMP looks for the user's extensions. A profile has
// its own, whatever PI_CODING_AGENT_DIR says.
func OMPExtensionsPath(getenv func(string) string) (string, error) {
	profile := strings.TrimSpace(cmp.Or(getenv("OMP_PROFILE"), getenv("PI_PROFILE")))
	if profile == "default" {
		profile = ""
	}
	if profile != "" && !ompProfile.MatchString(profile) {
		return "", fmt.Errorf("find OMP's extensions: %q is no name for a profile of OMP's", profile)
	}
	if dir := getenv("PI_CODING_AGENT_DIR"); dir != "" && profile == "" {
		return filepath.Join(dir, "extensions"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find OMP's extensions: %w", err)
	}
	root := filepath.Join(home, cmp.Or(getenv("PI_CONFIG_DIR"), ".omp"))
	if profile != "" {
		root = filepath.Join(root, "profiles", profile)
	}
	return filepath.Join(root, "agent", "extensions"), nil
}
