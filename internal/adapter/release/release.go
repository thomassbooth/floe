// Package release has floe's own releases: which of two is later, and the
// binary of one for a platform, downloaded and checked.
package release

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const project = "https://github.com/thomassbooth/floe"

// InstallScript is the one-line installer of the README.
const InstallScript = "https://raw.githubusercontent.com/thomassbooth/floe/main/install.sh"

// Page is where a release can be looked at and its packages downloaded.
func Page(version string) string { return project + "/releases/tag/" + version }

var form = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// Released reports whether version is that of a release, rather than of a build
// that someone made.
func Released(version string) bool { return form.MatchString(version) }

// Newer reports whether both are releases, and a is the later one. Any other
// build says nothing of which is newer.
func Newer(a, b string) bool {
	x, y := numbers(a), numbers(b)
	return len(x) == 3 && len(y) == 3 && slices.Compare(x, y) > 0
}

func numbers(version string) []int {
	var out []int
	for _, part := range form.FindStringSubmatch(version) {
		if n, err := strconv.Atoi(part); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// Platform is an operating system and a processor, by the names Go has for them.
type Platform struct{ OS, Arch string }

func (p Platform) String() string {
	if p.OS == "darwin" {
		return "macOS " + p.Arch
	}
	return "Linux " + p.Arch
}

// PlatformOf takes what uname -s and uname -m print. An error says that floe
// does not run there.
func PlatformOf(system, processor string) (Platform, error) {
	var p Platform
	switch system {
	case "Linux":
		p.OS = "linux"
	case "Darwin":
		p.OS = "darwin"
	}
	switch processor {
	case "x86_64", "amd64":
		p.Arch = "amd64"
	case "aarch64", "arm64":
		p.Arch = "arm64"
	}
	if p.OS == "" || p.Arch == "" {
		return Platform{}, fmt.Errorf("floe does not run on %s: it takes Linux or macOS, and an amd64 or arm64 processor", strings.TrimSpace(system+" "+processor))
	}
	return p, nil
}

// Package is the file of a Linux package. kind is deb, rpm or apk.
func Package(version, arch, kind string) string {
	return fmt.Sprintf("floe_%s_%s.%s", strings.TrimPrefix(version, "v"), arch, kind)
}

func archive(version string, p Platform) string {
	return fmt.Sprintf("floe_%s_%s_%s.tar.gz", strings.TrimPrefix(version, "v"), p.OS, p.Arch)
}
