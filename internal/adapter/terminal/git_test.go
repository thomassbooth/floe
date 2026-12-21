package terminal

import (
	"os"
	"path/filepath"
	"testing"
)

// write makes a file at path with content, and the directories it is in.
func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTheBranchADirectoryIsOn(t *testing.T) {
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	write(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/feature/login\n")
	if err := os.MkdirAll(filepath.Join(repo, "internal", "auth"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A worktree of the repository, beside it, as floe agent start
	// --worktree makes them.
	tree := filepath.Join(root, "repo-worktrees", "fix")
	write(t, filepath.Join(repo, ".git", "worktrees", "fix", "HEAD"), "ref: refs/heads/fix\n")
	write(t, filepath.Join(tree, ".git"), "gitdir: "+filepath.Join(repo, ".git", "worktrees", "fix")+"\n")
	// One whose .git points to its git directory by a relative path.
	rel := filepath.Join(root, "rel")
	write(t, filepath.Join(root, "store", "HEAD"), "ref: refs/heads/main\n")
	write(t, filepath.Join(rel, ".git"), "gitdir: ../store\n")
	// A checkout of a commit rather than a branch.
	detached := filepath.Join(root, "detached")
	write(t, filepath.Join(detached, ".git", "HEAD"), "3f9c2a1b7e4d5c6b8a9f0e1d2c3b4a5968778695\n")
	// HEAD files that say no branch floe can show.
	odd := filepath.Join(root, "odd")
	write(t, filepath.Join(odd, ".git", "HEAD"), "ref: refs/remotes/origin/main\n")
	garbled := filepath.Join(root, "garbled")
	write(t, filepath.Join(garbled, ".git", "HEAD"), "not a head\n")

	for _, c := range []struct {
		name, dir, want string
		ok              bool
	}{
		{"at the top", repo, "feature/login", true},
		{"deep inside", filepath.Join(repo, "internal", "auth"), "feature/login", true},
		{"in a worktree", tree, "fix", true},
		{"with a relative gitdir", rel, "main", true},
		{"detached", detached, "3f9c2a1", true},
		{"on another kind of ref", odd, "", false},
		{"with a garbled head", garbled, "", false},
		{"outside any repository", root, "", false},
		{"with no directory", "", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, ok := "", false
			if head, found := headFile(c.dir); found {
				got, ok = branchIn(head)
			}
			if got != c.want || ok != c.ok {
				t.Errorf("branch = %q, %v; want %q, %v", got, ok, c.want, c.ok)
			}
		})
	}
}
