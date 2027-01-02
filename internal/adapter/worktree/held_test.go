package worktree

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// plainly stands in for the program that makes sandboxes, for repositories that the tests
// made themselves: the folder with a .git folder, or a worktree whose .git file names a
// folder in another's worktrees. What that program itself says is tested with it.
func plainly(dir string) (Held, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return Held{}, err
	}
	at := filepath.Join(root, ".git")
	info, err := os.Lstat(at)
	switch {
	case err != nil:
		return Held{}, fmt.Errorf("%s is not the root of a git checkout: it holds no .git", dir)
	case info.IsDir():
		return Held{Root: root, Common: at, GitDir: at}, nil
	}
	text, err := os.ReadFile(at)
	gitDir, ok := strings.CutPrefix(strings.TrimSpace(string(text)), "gitdir: ")
	if err != nil || !ok || filepath.Base(filepath.Dir(gitDir)) != "worktrees" {
		return Held{}, fmt.Errorf("%s is no worktree that a test made: %q, %v", dir, text, err)
	}
	return Held{Root: root, Common: filepath.Dir(filepath.Dir(gitDir)), GitDir: gitDir}, nil
}
