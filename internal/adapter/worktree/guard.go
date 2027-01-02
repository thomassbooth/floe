package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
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

// sealed has git not take a folder for a repository that holds what a .git would, as
// anyone who can write in a folder can lay that out, with a config of their own.
var sealed = setting{"safe.bareRepository", "explicit"}

// strict is guard for a folder that a sandbox can write.
func strict() []setting { return append(slices.Clone(guard), unhooked, sealed) }

// noFetch has git not fetch an object that it misses, which it does with a program that
// the repository's config names.
const noFetch = "GIT_NO_LAZY_FETCH=1"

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

// named are the settings by which git's config has it run a program for a file: filters,
// merge drivers and the programs that make a file readable for a diff. Which files go
// through them is for .gitattributes to say, and so for whoever can write in the checkout.
var named = regexp.MustCompile(`^(filter\..+\.(clean|smudge|process)|merge\..+\.driver|diff\..+\.(textconv|command))$`)

// silenced returns settings with which git in dir runs none of the programs that its
// config names for files: each is set to nothing, which git takes for no filter, and for a
// merge driver that cannot run, so that it leaves the file as one that it could not merge.
// The programs may be the user's own, but what they run in turn is the sandbox's to change.
func silenced(dir string) ([]setting, error) {
	cmd := exec.Command("git", slices.Concat([]string{"-C", dir}, flags(strict()...), []string{"config", "-z", "--name-only", "--list"})...)
	cmd.Env = append(withoutGit(), "GIT_TERMINAL_PROMPT=0", noFetch, "GIT_CEILING_DIRECTORIES="+filepath.Dir(filepath.Clean(dir)))
	out, err := output(cmd, "config")
	if err != nil {
		return nil, err
	}
	var quiet []setting
	seen := make(map[string]bool)
	for _, name := range strings.Split(out, "\x00") {
		if !named.MatchString(name) || seen[name] {
			continue
		}
		seen[name] = true
		quiet = append(quiet, setting{name, ""})
		if strings.HasPrefix(name, "filter.") {
			// Or git refuses to check a file out that its filter did not run for.
			if required := name[:strings.LastIndex(name, ".")] + ".required"; !seen[required] {
				seen[required] = true
				quiet = append(quiet, setting{required, "false"})
			}
		}
	}
	return quiet, nil
}

var (
	fitOnce sync.Once
	errFit  error
)

// fit says why the git that is installed cannot be run on a folder that a sandbox can write,
// if so: an older one takes the settings that keep it from running what such a folder names
// and does not go by them. It is tried once, in folders of floe's own, as the releases
// that know them are many.
func fit() error {
	fitOnce.Do(func() { errFit = tryGit(strict(), noFetch) })
	return errFit
}

// tryGit is fit with the settings and the variable that are to keep git from it.
func tryGit(settings []setting, variable string) error {
	tooOld := func(what string) error {
		return fmt.Errorf("the git that is installed is too old for floe to run it on a folder that a sandbox can write: it %s. Install git 2.45 or later", what)
	}
	dir, err := os.MkdirTemp("", "floe-git-")
	if err != nil {
		return fmt.Errorf("floe could not try whether git is safe to run on a folder that a sandbox can write: %w", err)
	}
	defer os.RemoveAll(dir)
	env := append(withoutGit(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", variable, "GIT_CEILING_DIRECTORIES="+dir)
	git := func(in string, args ...string) error {
		cmd := exec.Command("git", slices.Concat([]string{"-C", in}, flags(settings...), args)...)
		cmd.Env = env
		_, err := output(cmd, args[0])
		return err
	}
	bare, fetching, ran := filepath.Join(dir, "bare"), filepath.Join(dir, "fetching"), filepath.Join(dir, "ran")
	if err := errors.Join(git(dir, "init", "--quiet", "--bare", bare), git(dir, "init", "--quiet", fetching)); err != nil {
		return fmt.Errorf("floe could not try whether git is safe to run on a folder that a sandbox can write: %w", err)
	}
	if git(bare, "rev-parse", "--git-dir") == nil {
		return tooOld("takes a folder for a repository that holds what a .git would (safe.bareRepository)")
	}
	// A repository that is to fetch what it misses, with a program that leaves a file.
	for _, kv := range [][2]string{
		{"core.repositoryformatversion", "1"}, {"extensions.partialClone", "origin"}, {"remote.origin.url", fetching},
		{"remote.origin.promisor", "true"}, {"remote.origin.uploadpack", "touch '" + strings.ReplaceAll(ran, "'", `'\''`) + "'; false"},
	} {
		if err := git(fetching, "config", kv[0], kv[1]); err != nil {
			return fmt.Errorf("floe could not try whether git is safe to run on a folder that a sandbox can write: %w", err)
		}
	}
	_ = git(fetching, "cat-file", "-e", strings.Repeat("12", 20))
	if _, err := os.Stat(ran); err == nil {
		return tooOld("fetches what a repository misses with the program that its config names (GIT_NO_LAZY_FETCH)")
	}
	return nil
}

// inSandbox marks a context for git in checkouts that a sandbox can write, and keeps what
// silences the config of each for as long as the request lasts.
type inSandbox struct {
	mu    sync.Mutex
	quiet map[string][]setting
}

type inSandboxKey struct{}

// forSandbox returns a context in which the git of a checkout runs nothing that the
// checkout's config names for files, and takes no folder for a repository by what it holds.
func forSandbox(ctx context.Context) context.Context {
	return context.WithValue(ctx, inSandboxKey{}, &inSandbox{quiet: make(map[string][]setting)})
}

// more returns the settings to add for git in root, or none outside such a context.
func more(ctx context.Context, root string) ([]setting, error) {
	in, ok := ctx.Value(inSandboxKey{}).(*inSandbox)
	if !ok {
		return nil, nil
	}
	if err := fit(); err != nil {
		return nil, err
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	quiet, known := in.quiet[root]
	if !known {
		found, err := silenced(root)
		if err != nil {
			return nil, err
		}
		quiet = append([]setting{sealed}, found...)
		in.quiet[root] = quiet
	}
	return quiet, nil
}
