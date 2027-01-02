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

// Held is what the program that makes sandboxes says of a folder as a checkout of a
// repository: that the folder is the root it works at, and which folders of git's belong to
// it. For a sandbox floe runs and writes git by these alone and never looks for a .git
// itself: a .git file, a link or a commondir in a folder can be a sandbox's work, and lead
// to a repository of the user's that the sandbox was never let into.
type Held struct {
	// Root is the folder. Common is the repository's folder of git's, and GitDir that of
	// this checkout, which is another one for a worktree.
	Root, Common, GitDir string
}

// Ask says what holds of a folder, or why floe is to make and ask nothing of git there for
// a sandbox, in words for the user.
type Ask func(dir string) (Held, error)

// asker is Ask for one request, which asks once about each folder.
type asker struct {
	ask   Ask
	mu    sync.Mutex
	known map[string]Held
}

type inSandboxKey struct{}

// forSandbox returns a context for git on folders that a sandbox can write: which
// repository a folder is of is asked, see held, and git makes no files of objects, merges
// and compares nothing there, which it does in a repository of floe's own, see own.
func forSandbox(ctx context.Context, ask Ask) context.Context {
	return context.WithValue(ctx, inSandboxKey{}, &asker{ask: ask, known: make(map[string]Held)})
}

func sandboxed(ctx context.Context) bool { return ctx.Value(inSandboxKey{}) != nil }

// held is the one way to a repository for a sandbox: all that floe runs or writes of git
// there gets the folders from here. heldNow asks again, for what is about to be written.
func held(ctx context.Context, dir string) (Held, error) {
	a, _ := ctx.Value(inSandboxKey{}).(*asker)
	if a == nil || a.ask == nil {
		return Held{}, errors.New("floe has no program for sandboxes to ask which repository " + dir + " is of, so it runs no git there for one")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if h, ok := a.known[dir]; ok {
		return h, nil
	}
	h, err := a.ask(dir)
	if err != nil {
		return Held{}, err
	}
	if h.Root == "" || filepath.Base(h.Common) != ".git" || h.GitDir != h.Common && filepath.Dir(h.GitDir) != filepath.Join(h.Common, "worktrees") {
		return Held{}, fmt.Errorf("floe cannot tell which repository %s is of, so it runs no git there for a sandbox", dir)
	}
	a.known[dir] = h
	return h, nil
}

func heldNow(ctx context.Context, dir string) (Held, error) {
	if a, _ := ctx.Value(inSandboxKey{}).(*asker); a != nil {
		a.mu.Lock()
		delete(a.known, dir)
		a.mu.Unlock()
	}
	return held(ctx, dir)
}

// env has git go by what is held, and by no .git that it would find.
func (h Held) env() []string {
	return []string{"GIT_DIR=" + h.GitDir, "GIT_COMMON_DIR=" + h.Common, "GIT_WORK_TREE=" + h.Root}
}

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

// runsNothing refuses a command of git that floe has not seen to run no program that the
// repository can name: no hook, also of those that the config names, and none for a file, as
// it writes nothing into the repository and never writes a file out, merges or compares.
// Those that do the last are for own, and what would change the repository floe writes
// itself, see plant. A new command has to be tried with hooks of the config before it goes here.
func runsNothing(args []string) error {
	ok := false
	switch args[0] {
	case "rev-parse", "show-ref", "for-each-ref", "check-ref-format", "merge-base", "commit-tree":
		ok = true
	case "cat-file":
		ok = !slices.Contains(args, "--filters") && !slices.Contains(args, "--textconv")
	case "ls-files":
		ok = !slices.ContainsFunc(args, func(a string) bool { return a == "-m" || a == "--modified" || a == "-d" || a == "--deleted" })
	case "worktree":
		ok = len(args) > 1 && (args[1] == "list" || args[1] == "prune")
	}
	if !ok {
		return fmt.Errorf("floe does not run git %s in a repository that a sandbox can write", args[0])
	}
	return nil
}
