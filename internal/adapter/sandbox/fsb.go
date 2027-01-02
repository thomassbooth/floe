// Package sandbox starts the programs of windows in fsb, a sandbox that is a program of its
// own: it finds fsb, asks it which project a folder is, keeps count of the runs that floe
// started, and builds fsb's command line. It is the only package that knows fsb's options and
// files. Nothing here runs a program outside of a sandbox in place of one that was to be in it.
package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Name is what the sandbox's program is called.
const Name = "fsb"

// Makes reports whether a command line is that of fsb, by its name or as program, the path
// that floe is set to start it by.
func Makes(args []string, program string) bool {
	if len(args) == 0 || args[0] == "" {
		return false
	}
	return filepath.Base(args[0]) == Name || program != "" && filepath.Base(args[0]) == filepath.Base(program)
}

// OptionsEnv is the variable in which fsb takes options from whoever starts it.
const OptionsEnv = "FSB_OPTIONS"

// minVersion is the first fsb with all that floe needs, and needs are the options that it
// has to know whatever it says its version is: they came without a new number.
var (
	minVersion = [3]int{0, 1, 0}
	needs      = []string{"--own-terminal", "--socket", "--name", "--join"}
)

// askLimit is how long fsb gets to say its version or what a run would be allowed.
const askLimit = 15 * time.Second

// ErrMissing is why nothing starts in a sandbox without fsb.
var ErrMissing = errors.New(`floe starts sandboxes with fsb, which is not installed: install it from https://github.com/thomassbooth/fsb, or name it in floe.conf with "sandbox-program /path/to/fsb"`)

// tooOld says what to install in place of an fsb that lacks something.
func tooOld(path, why string) error {
	return fmt.Errorf("the fsb at %s is too old for floe (%s): install the latest from https://github.com/thomassbooth/fsb", path, why)
}

// found is an fsb that was looked at, and what came of it.
type found struct {
	path string
	size int64
	mod  time.Time
	err  error
}

// locate finds fsb: the one named, else the one on PATH.
func locate(named string) (string, error) {
	if named != "" {
		if !filepath.IsAbs(named) {
			return "", fmt.Errorf("floe.conf names %q as the program for sandboxes, which has to be an absolute path", named)
		}
		if info, err := os.Stat(named); err != nil || info.IsDir() {
			return "", fmt.Errorf("floe.conf names %s as the program for sandboxes, and there is no such program", named)
		}
		return named, nil
	}
	path, err := exec.LookPath(Name)
	if err != nil {
		return "", ErrMissing
	}
	if path, err = filepath.Abs(path); err != nil {
		return "", ErrMissing
	}
	return path, nil
}

// check asks an fsb for its version and its options, and says why it will not do, if so.
func check(path string) error {
	out, err := ask(path, "", nil, "--version")
	if err != nil {
		return tooOld(path, "it does not say its version")
	}
	version, ok := parseVersion(out)
	if !ok {
		return tooOld(path, "it does not say its version")
	}
	if slices.Compare(version[:], minVersion[:]) < 0 {
		return tooOld(path, fmt.Sprintf("it is %d.%d.%d", version[0], version[1], version[2]))
	}
	help, err := ask(path, "", nil, "--help")
	if err != nil {
		return tooOld(path, "it does not list its options")
	}
	for _, option := range needs {
		if !strings.Contains(help, option) {
			return tooOld(path, "it has no "+option)
		}
	}
	return nil
}

// parseVersion reads "fsb 1.2.3", with whatever follows the numbers.
func parseVersion(out string) (v [3]int, ok bool) {
	fields := strings.Fields(out)
	if len(fields) < 2 || fields[0] != Name {
		return v, false
	}
	parts := strings.SplitN(fields[1], ".", 3)
	if len(parts) != 3 {
		return v, false
	}
	for i, part := range parts {
		digits := part
		if cut := strings.IndexFunc(part, func(r rune) bool { return r < '0' || r > '9' }); cut >= 0 {
			digits = part[:cut]
		}
		n, err := strconv.Atoi(digits)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// ask runs fsb with arguments that start nothing, in dir, and returns what it printed. env is
// what it runs with. If it fails, the error is what fsb said.
func ask(path, dir string, env []string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), askLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Env = withoutEnv(env, OptionsEnv)
	if env == nil {
		cmd.Env = withoutEnv(os.Environ(), OptionsEnv)
	}
	var out, said bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &said
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("%s took too long to answer", Name)
		}
		if text := strings.TrimSpace(said.String()); text != "" {
			return "", errors.New(text)
		}
		return "", fmt.Errorf("run %s: %w", Name, err)
	}
	return out.String(), nil
}

// withoutEnv leaves the variables of some names out of an environment.
func withoutEnv(env []string, names ...string) []string {
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(names, name)
	})
}

// project is what fsb says of the folder that a run would start in.
type project struct {
	// home is the home folder of the project: two folders are of one project if it is the
	// same. root is the folder that the run works in.
	home, root string
}

// projectOf asks fsb which project a folder is, without starting anything.
func projectOf(fsb, dir string, env []string) (project, error) {
	out, err := ask(fsb, dir, env, "--dry-run")
	if err != nil {
		return project{}, err
	}
	p := parseDryRun(out)
	if p.home == "" || p.root == "" {
		return project{}, fmt.Errorf("%s did not say which project %s is", Name, dir)
	}
	return p, nil
}

// parseDryRun reads the lines that fsb's README promises of --dry-run: a kind, spaces, and a
// value to the end of the line. Kinds that it does not know are skipped.
func parseDryRun(out string) project {
	var p project
	for line := range strings.SplitSeq(out, "\n") {
		kind, value, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		value = unescape(strings.TrimLeft(value, " "))
		switch kind {
		case "home":
			p.home = value
		case "root":
			p.root = value
		}
	}
	return p
}

// unescape undoes what fsb does to a value that it shows: \\ for a backslash, \n and the like
// for what could end the line, and \u{1b} for other characters.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 == len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch s[i] {
		case 'n':
			b.WriteByte('\n')
		case 'r':
			b.WriteByte('\r')
		case 't':
			b.WriteByte('\t')
		case '0':
			b.WriteByte(0)
		case 'u':
			end := strings.IndexByte(s[i:], '}')
			if end > 2 && s[i+1] == '{' {
				if n, err := strconv.ParseUint(s[i+2:i+end], 16, 32); err == nil {
					b.WriteRune(rune(n))
					i += end
					continue
				}
			}
			b.WriteString(`\u`)
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}
