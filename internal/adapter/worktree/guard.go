package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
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

// fit says why the git that is installed cannot be run on a folder that a sandbox can write,
// if so: an older one takes the settings that keep it from running what such a folder names
// and does not go by them. It is tried once, in folders of floe's own, as the releases
// that know them are many.
var fit = sync.OnceValue(func() error { return tryGit(strict(), noFetch) })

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

type inSandboxKey struct{}

// forSandbox returns a context for git on folders that a sandbox can write: it takes no
// folder for a repository by what it holds, and makes no files of objects, merges and
// compares nothing there, which it does in a repository of floe's own. See own.
func forSandbox(ctx context.Context) context.Context {
	return context.WithValue(ctx, inSandboxKey{}, true)
}

func sandboxed(ctx context.Context) bool { return ctx.Value(inSandboxKey{}) != nil }

// own is a repository of floe's, empty but for the objects of another that it reads. A git
// that writes files out, merges or compares them runs the programs that its config names
// for a file, under any name and from any file that the config takes in, also only in one
// worktree or on one branch. So for a sandbox floe runs such a git here, where the only
// config is the one that floe made and neither the user's nor the system's counts:
// whatever the attributes of a file name, nothing is there to be run. In the repository
// itself floe runs only what never reads a file's contents for git.
type own struct{ dir string }

// newOwn makes one that reads objects of a format from a store, if that is given.
func newOwn(ctx context.Context, format, objects string) (own, error) {
	if err := fit(); err != nil {
		return own{}, err
	}
	if strings.ContainsAny(objects, "\n\"") {
		return own{}, fmt.Errorf("git cannot share the objects in %q with another repository", objects)
	}
	dir, err := os.MkdirTemp("", "floe-own-")
	if err != nil {
		return own{}, err
	}
	o := own{dir: dir}
	if _, err = o.git(ctx, nil, "init", "--quiet", "--template=", "--object-format="+format); err == nil && objects != "" {
		err = os.MkdirAll(filepath.Join(dir, ".git", "objects", "info"), 0o700)
		if err == nil {
			err = os.WriteFile(filepath.Join(dir, ".git", "objects", "info", "alternates"), []byte(objects+"\n"), 0o600)
		}
	}
	if err != nil {
		o.close()
		return own{}, err
	}
	return o, nil
}

func (o own) close() { _ = os.RemoveAll(o.dir) }

// git runs git in the repository, with more variables, and ends with ctx whatever it started.
func (o own) git(ctx context.Context, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = o.dir
	cmd.Env = append(withoutGit(), "GIT_DIR="+filepath.Join(o.dir, ".git"), "GIT_WORK_TREE="+o.dir,
		"GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1", "GIT_ATTR_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", noFetch)
	cmd.Env = append(cmd.Env, counted(strict()...)...)
	cmd.Env = append(cmd.Env, env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = killGrace
	return output(cmd, args[0])
}

// readsNoFile refuses a command of git that floe has not seen to be one that never writes a
// file out, merges or compares: those are for own, and a new one has to go there or here.
func readsNoFile(args []string) error {
	ok := false
	switch args[0] {
	case "rev-parse", "show-ref", "check-ref-format", "merge-base", "commit-tree", "branch":
		ok = true
	case "cat-file":
		ok = !slices.Contains(args, "--filters") && !slices.Contains(args, "--textconv")
	case "ls-files":
		ok = !slices.ContainsFunc(args, func(a string) bool { return a == "-m" || a == "--modified" || a == "-d" || a == "--deleted" })
	case "read-tree":
		ok = !slices.ContainsFunc(args, func(a string) bool { return a == "-u" || a == "-m" || a == "--reset" })
	case "worktree":
		ok = len(args) > 1 && (args[1] == "list" || args[1] == "prune" || args[1] == "add" && slices.Contains(args, "--no-checkout"))
	}
	if !ok {
		return fmt.Errorf("floe does not run git %s in a repository that a sandbox can write", args[0])
	}
	return nil
}

// fill writes the files of a worktree that was made without them, as they are in the commit
// that it is at, and gives it an index. The files are written from a repository of floe's
// own, and the worktree's own git only notes what is in the commit.
func fill(ctx context.Context, tree string) error {
	real := trees{guarded: true}
	var told [3]string
	for i, args := range [][]string{
		{"rev-parse", "--verify", "HEAD^{commit}"},
		{"rev-parse", "--show-object-format"},
		{"rev-parse", "--path-format=absolute", "--git-path", "objects"},
	} {
		out, err := real.git(tree, args...)
		if err != nil {
			return err
		}
		told[i] = strings.TrimSuffix(out, "\n")
	}
	commit, format, objects := told[0], told[1], told[2]
	if !commitID.MatchString(commit) {
		return fmt.Errorf("%q is not the full name of a commit", commit)
	}
	o, err := newOwn(ctx, format, objects)
	if err != nil {
		return err
	}
	defer o.close()
	if _, err := o.git(ctx, []string{"GIT_WORK_TREE=" + tree}, "read-tree", "--reset", "-u", commit); err != nil {
		return err
	}
	_, err = real.git(tree, "read-tree", commit)
	return err
}
