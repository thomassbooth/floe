package worktree

import (
	"os"
	"slices"
	"strconv"
	"strings"
)

// setting is one of git's, as floe sets it for a command whatever the folder's own config says.
type setting struct{ key, value string }

// guard is set for every git that floe runs in a folder that an agent can write. Such a
// folder can hold repositories of the agent's own, staged with git add or not, and git
// obeys the config of one that it goes into: a plain git status there runs the program
// that its core.fsmonitor names. So git watches no files through a program, and treats a
// repository inside as a folder that it does not look into.
var guard = []setting{
	{"core.fsmonitor", "false"},
	{"diff.ignoreSubmodules", "all"},
	{"submodule.recurse", "false"},
}

// unhooked has git run no hook, whatever folder of hooks the config names.
var unhooked = setting{"core.hooksPath", os.DevNull}

// flags are settings as arguments, which go before the name of git's command.
func flags(settings ...setting) []string {
	var out []string
	for _, s := range settings {
		out = append(out, "-c", s.key+"="+s.value)
	}
	return out
}

// counted are settings as variables of the environment, for a git that is not to show
// them among its arguments.
func counted(settings ...setting) []string {
	out := []string{"GIT_CONFIG_COUNT=" + strconv.Itoa(len(settings))}
	for i, s := range settings {
		n := strconv.Itoa(i)
		out = append(out, "GIT_CONFIG_KEY_"+n+"="+s.key, "GIT_CONFIG_VALUE_"+n+"="+s.value)
	}
	return out
}

// withoutGit is the server's environment without what it has of git's own.
func withoutGit() []string {
	return slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })
}
