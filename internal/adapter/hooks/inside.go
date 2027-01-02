package hooks

import (
	"runtime"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/harness"
)

const (
	// noNesting is set where no sandbox can be in another, so that an agent with one of its
	// own cannot run anything in a sandbox of floe's.
	noNesting = runtime.GOOS == "darwin"
	// sharedPorts is set where a sandbox has the same localhost as the user and as all
	// other sandboxes, so that a server which an agent starts there finds its port taken.
	sharedPorts = runtime.GOOS == "darwin"
)

// InsideSandbox changes the command of an agent to what it needs in a sandbox of floe's, if
// it is one that needs anything. What the command says itself stays.
func InsideSandbox(command []string) []string {
	if len(command) == 0 {
		return command
	}
	kind, _ := harness.OfProgram(command[0], command[1:]...)
	if h, known := HarnessNamed(kind.Name); known && h.Inside != nil {
		return h.Inside(command)
	}
	return command
}

// withOptions puts options first among the arguments of a command.
func withOptions(command []string, options ...string) []string {
	return slices.Insert(slices.Clone(command), 1, options...)
}

// withOptionIfKnown puts an option first among the arguments of a command, unless the
// program's help does not have it, as then it would not start. The program is asked as the
// command starts, and so in the sandbox: outside of it nothing may run that someone in there
// can have named.
func withOptionIfKnown(command []string, option string) []string {
	const ask = `o=$1; shift; case $("$1" --help 2>&1 </dev/null) in *"$o"*) p=$1; shift; exec "$p" "$o" "$@";; esac; exec "$@"`
	return append([]string{"/bin/sh", "-c", ask, "sh", option}, command...)
}

// givesOption reports whether arguments have one of some options, as in "-s x", "--sandbox x"
// or "--sandbox=x". What follows "--" is none.
func givesOption(args []string, options ...string) bool {
	if end := slices.Index(args, "--"); end >= 0 {
		args = args[:end]
	}
	return slices.ContainsFunc(args, func(arg string) bool {
		name, _, _ := strings.Cut(arg, "=")
		return slices.Contains(options, name)
	})
}

// RunsAgent reports whether a process with these arguments is an agent that floe knows, be
// it a script of one.
func RunsAgent(args []string) bool {
	if len(args) == 0 {
		return false
	}
	run := args[:1]
	if runsScripts(args[0]) {
		run = programs(args)
	}
	return slices.ContainsFunc(run, func(prog string) bool {
		_, known := harness.OfProgram(prog)
		return known
	})
}
