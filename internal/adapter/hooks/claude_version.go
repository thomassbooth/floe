package hooks

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Version is a release of a coding agent. The zero Version is one floe could not
// tell.
type Version struct {
	numbers []int
	// prerelease is set for a build from before the release of its numbers.
	prerelease bool
	text       string
}

func release(numbers ...int) Version { return Version{numbers: numbers} }

// Known reports whether floe could tell the version.
func (v Version) Known() bool { return len(v.numbers) > 0 }

func (v Version) String() string { return v.text }

// atLeast reports whether v has all that the release r has. A prerelease of r
// may not.
func (v Version) atLeast(r Version) bool {
	for i := range max(len(v.numbers), len(r.numbers)) {
		if a, b := numberAt(v.numbers, i), numberAt(r.numbers, i); a != b {
			return a > b
		}
	}
	return !v.prerelease
}

func numberAt(numbers []int, i int) int {
	if i < len(numbers) {
		return numbers[i]
	}
	return 0
}

// The name keeps another program called claude from passing for Claude Code,
// and a wrapper's own output from passing for its version.
var claudeVersionLine = regexp.MustCompile(`(?m)^((\d+(?:\.\d+)*)(-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?) \(Claude Code\)[ \t\r]*$`)

// ParseClaudeVersion reads what "claude --version" prints, such as
// "2.1.355 (Claude Code)". Anything else gives the zero Version.
func ParseClaudeVersion(out string) Version { return parseVersion(out, claudeVersionLine) }

// parseVersion reads a version by the groups that line has: all of it, its
// numbers, and what marks a prerelease.
func parseVersion(out string, line *regexp.Regexp) Version {
	m := line.FindStringSubmatch(out)
	if m == nil {
		return Version{}
	}
	v := Version{text: m[1], prerelease: m[3] != ""}
	for part := range strings.SplitSeq(m[2], ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return Version{}
		}
		v.numbers = append(v.numbers, n)
	}
	return v
}

const (
	versionTimeout = 5 * time.Second
	maxVersion     = 4 << 10
)

// InstalledClaudeVersion asks the claude on PATH for its version.
func InstalledClaudeVersion() Version { return claudeVersion(versionTimeout) }

func claudeVersion(timeout time.Duration) Version {
	return programVersion("claude", claudeVersionLine, timeout)
}

// programVersion asks a program on PATH for its version.
func programVersion(name string, line *regexp.Regexp, timeout time.Duration) Version {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, "--version")
	// What a killed wrapper leaves running may still hold the output open.
	cmd.WaitDelay = timeout / 10
	var out cappedBuffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return Version{}
	}
	return parseVersion(out.String(), line)
}

// cappedBuffer refuses more than maxVersion bytes. The buffer is a field,
// not embedded, as its ReadFrom would get around the cap.
type cappedBuffer struct{ buf bytes.Buffer }

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > maxVersion {
		return 0, errors.New("too much output")
	}
	return b.buf.Write(p)
}

func (b *cappedBuffer) String() string { return b.buf.String() }
