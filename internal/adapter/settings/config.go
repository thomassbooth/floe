package settings

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Config is floe.conf. Unset fields are nil so the client picks the default.
type Config struct {
	Animations   *bool
	DimUnfocused *bool
	FPS          *int
	// Checks is how many checks of tasks and jobs run at once.
	Checks *int
	// Notify sends a desktop notification when a coding agent needs someone.
	Notify  *bool
	Sidebar *bool
	// Agents are the names of programs to take for coding agents, besides those
	// floe knows.
	Agents []string
	// NotAgents are the names of programs never to take for one, though floe
	// would.
	NotAgents []string
	// Sandbox says which new windows start in a sandbox: SandboxOff, SandboxAgents or
	// SandboxAll, or "" if the file does not say.
	Sandbox string
	// SandboxGate offers each window's gate to a sandbox that is started in it by hand.
	SandboxGate *bool
	// SandboxClipboard lets programs in a sandbox set the clipboard.
	SandboxClipboard *bool
	// SandboxProgram is the path of the program that makes sandboxes, or "" for the fsb
	// on PATH.
	SandboxProgram string
}

// What the setting sandbox can be.
const (
	SandboxOff    = "off"
	SandboxAgents = "agents"
	SandboxAll    = "all"
)

// MaxFPS is the highest fps floe.conf allows.
const MaxFPS = 120

// ConfigPath returns the path of floe.conf.
func ConfigPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "floe.conf"), nil
}

// ReadConfig reads the floe.conf at path, ignoring it whole if it has a mistake.
func ReadConfig(path string) (Config, []error) {
	src, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Config{}, nil
	}
	if err != nil {
		return Config{}, []error{fmt.Errorf("read config: %w", err)}
	}
	cfg, errs := ParseConfig(string(src))
	for i, e := range errs {
		errs[i] = fmt.Errorf("%s %w", filepath.Base(path), e)
	}
	if len(errs) > 0 {
		return Config{}, errs
	}
	return cfg, nil
}

// ParseConfig reads floe.conf text: one "name value" per line, # for comments.
func ParseConfig(src string) (Config, []error) {
	var cfg Config
	var errs []error
	for i, line := range strings.Split(src, "\n") {
		fail := func(format string, args ...any) {
			errs = append(errs, fmt.Errorf("line %d: %s", i+1, fmt.Sprintf(format, args...)))
		}
		fields := strings.Fields(line)
		if len(fields) == 0 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		name, args := fields[0], fields[1:]
		switch name {
		case "animations":
			on, ok := onOff(args)
			if !ok {
				fail("animations takes on or off")
				continue
			}
			cfg.Animations = &on
		case "dim-unfocused":
			on, ok := onOff(args)
			if !ok {
				fail("dim-unfocused takes on or off")
				continue
			}
			cfg.DimUnfocused = &on
		case "checks":
			n, err := strconv.Atoi(strings.Join(args, " "))
			if err != nil || n < 1 {
				fail("checks takes a whole number from 1 on")
				continue
			}
			cfg.Checks = &n
		case "fps":
			n, err := strconv.Atoi(strings.Join(args, " "))
			if err != nil || n < 1 || n > MaxFPS {
				fail("fps takes a number from 1 to %d", MaxFPS)
				continue
			}
			cfg.FPS = &n
		case "notify":
			on, ok := onOff(args)
			if !ok {
				fail("notify takes on or off")
				continue
			}
			cfg.Notify = &on
		case "sidebar":
			on, ok := onOff(args)
			if !ok {
				fail("sidebar takes on or off")
				continue
			}
			cfg.Sidebar = &on
		case "agents", "not-agents":
			if len(args) == 0 || slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, "/") }) {
				fail("%s takes the names of programs, without their directory", name)
				continue
			}
			if name == "agents" {
				cfg.Agents = args
			} else {
				cfg.NotAgents = args
			}
		case "sandbox":
			if len(args) != 1 || !slices.Contains([]string{SandboxOff, SandboxAgents, SandboxAll}, args[0]) {
				fail("sandbox takes off, agents or all")
				continue
			}
			cfg.Sandbox = args[0]
		case "sandbox-gate":
			on, ok := onOff(args)
			if !ok {
				fail("sandbox-gate takes on or off")
				continue
			}
			cfg.SandboxGate = &on
		case "sandbox-clipboard":
			on, ok := onOff(args)
			if !ok {
				fail("sandbox-clipboard takes on or off")
				continue
			}
			cfg.SandboxClipboard = &on
		case "sandbox-program":
			// A path can have spaces in it.
			path := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), name))
			if !filepath.IsAbs(path) {
				fail("sandbox-program takes the absolute path of fsb")
				continue
			}
			cfg.SandboxProgram = path
		default:
			fail("unknown setting %q", name)
		}
	}
	return cfg, errs
}

func onOff(args []string) (on, ok bool) {
	if len(args) != 1 {
		return false, false
	}
	switch args[0] {
	case "on":
		return true, true
	case "off":
		return false, true
	}
	return false, false
}
