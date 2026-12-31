package worktree

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// treeStep is one thing that someone does in a checkout. At and To pick paths.
type treeStep struct {
	Kind   string
	At, To int
}

var (
	treeKinds = []string{"write", "write", "delete", "mode", "link", "back", "stage", "unstage", "commit", "rename"}
	// Some of them stand in each other's way, as a file and a folder do.
	treePaths = []string{"a", "a/b", "d/a", "d/a/c", "d/e e", "d/é", "x.log", "build/o", "d/build/o", "d/keep.log", "d/build"}
)

// playTree does the steps as a user would, each as far as it is possible.
func playTree(t *testing.T, dir, base string, steps []treeStep) {
	t.Helper()
	try := func(args ...string) {
		_, _ = git(dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
	}
	for _, s := range steps {
		p := treePaths[s.At%len(treePaths)]
		file := filepath.Join(dir, filepath.FromSlash(p))
		switch s.Kind {
		case "write":
			_ = os.MkdirAll(filepath.Dir(file), 0o755)
			_ = os.WriteFile(file, []byte(strings.Repeat("x", s.To%3)), 0o644)
		case "delete":
			_ = os.RemoveAll(file)
		case "mode":
			if info, err := os.Lstat(file); err == nil && info.Mode().IsRegular() {
				_ = os.Chmod(file, info.Mode().Perm()^0o111)
			}
		case "link":
			if os.MkdirAll(filepath.Dir(file), 0o755) == nil && os.RemoveAll(file) == nil {
				_ = os.Symlink([]string{"a", "d", "nowhere"}[s.To%3], file)
			}
		case "back":
			try("checkout", "-q", base, "--", p)
		case "stage":
			try("add", "-A", "--", p)
		case "unstage":
			try("rm", "-q", "-r", "--cached", "--ignore-unmatch", "--", p)
		case "commit":
			try("commit", "-q", "-m", "more")
		case "rename":
			to := filepath.Join(dir, filepath.FromSlash(treePaths[s.To%len(treePaths)]))
			_ = os.MkdirAll(filepath.Dir(to), 0o755)
			_ = os.Rename(file, to)
		}
	}
}

// gitCounts is what git itself says is not as in base, in what is committed, staged and
// on disk, with the new files that no rule ignores.
func gitCounts(t *testing.T, dir, base string) []string {
	t.Helper()
	paths := gitTells(t, dir)
	for _, args := range [][]string{{base, "HEAD"}, {"--cached", base}, {base}} {
		out, err := git(dir, append([]string{"-c", "core.quotePath=false", "diff", "--name-only", "--no-renames", "-z"}, args...)...)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, strings.Split(out, "\x00")...)
	}
	slices.Sort(paths)
	return slices.DeleteFunc(slices.Compact(paths), func(p string) bool { return p == "" })
}

func treeProject(t *testing.T) (dir, base string) {
	t.Helper()
	dir = repo(t)
	for _, set := range []string{"core.ignorecase", "core.precomposeUnicode"} {
		run(t, dir, "config", set, "false")
	}
	write(t, dir, ".gitignore", "build/\n*.log\n")
	write(t, dir, "d/.gitignore", "!keep.log\n")
	write(t, dir, "a", "x")
	write(t, dir, "d/a", "")
	write(t, dir, "d/e e", "x")
	write(t, dir, "x.log", "x")
	run(t, dir, "add", "-f", "x.log")
	return dir, commit(t, dir, "files")
}

func treeBroken(t *testing.T, dir, base string, steps []treeStep) string {
	t.Helper()
	run(t, dir, "reset", "-q", "--hard", base)
	run(t, dir, "clean", "-q", "-ffdx")
	playTree(t, dir, base, steps)
	if got, want := changes(t, dir, base), gitCounts(t, dir, base); !slices.Equal(got, want) {
		return fmt.Sprintf("floe says %q, and git %q", got, want)
	}
	return ""
}

func shrinkTree(t *testing.T, dir, base string, steps []treeStep) []treeStep {
	for i := 0; i < len(steps); {
		if less := slices.Delete(slices.Clone(steps), i, i+1); treeBroken(t, dir, base, less) != "" {
			steps, i = less, 0
		} else {
			i++
		}
	}
	return steps
}

// What List says has changed is what git says itself of a checkout in which nobody hides
// anything.
func TestWhatChangedIsWhatGitSaysItself(t *testing.T) {
	t.Parallel()
	dir, base := treeProject(t)
	// What only the index has, what only a commit has, and a folder where a file was.
	for _, steps := range [][]treeStep{
		{{"write", 0, 2}, {"stage", 0, 0}, {"write", 0, 1}},
		{{"write", 0, 2}, {"stage", 0, 0}, {"commit", 0, 0}, {"write", 0, 1}, {"stage", 0, 0}},
		{{"delete", 0, 0}, {"write", 1, 1}},
	} {
		if why := treeBroken(t, dir, base, steps); why != "" {
			t.Errorf("%+v: %s", steps, why)
		}
	}
	n := uint64(3)
	if os.Getenv("FLOE_PROPERTY_LONG") != "" {
		n = 300
	}
	for seed := range n {
		r := rand.New(rand.NewPCG(seed, 1))
		steps := make([]treeStep, 4+r.IntN(14))
		for i := range steps {
			steps[i] = treeStep{treeKinds[r.IntN(len(treeKinds))], r.IntN(100), r.IntN(100)}
		}
		if treeBroken(t, dir, base, steps) != "" {
			steps = shrinkTree(t, dir, base, steps)
			t.Fatalf("seed %d: %+v: %s", seed, steps, treeBroken(t, dir, base, steps))
		}
	}
}
