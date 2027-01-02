package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A worktree for a sandbox is made only where fsb says that the folder is the root of a
// project and a repository of its own. All else is refused, in words that say what to do.
func TestOnlyTheRepositoryAtTheRootOfAProjectIsOneForASandbox(t *testing.T) {
	fsb := realFsb(t)
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	git := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "protocol.file.allow=always"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %q: %v\n%s", args, err, out)
		}
	}
	at := func(names ...string) string { return filepath.Join(append([]string{home}, names...)...) }
	for _, dir := range []string{at("repo", "sub"), at("other"), at("plain"), at("repo", "nested"), at("repo", "file"), at("repo", "common", ".git")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, repo := range []string{at("other"), at("repo"), at("repo", "nested")} {
		git(repo, "init", "-q")
		git(repo, "commit", "-q", "--allow-empty", "-m", "x")
	}
	git(at("repo"), "worktree", "add", "-q", at("tree"), "-b", "side")
	git(at("repo"), "submodule", "--quiet", "add", at("other"), "module")
	for file, text := range map[string]string{
		at("repo", "file", ".git"):                "gitdir: " + at("other", ".git") + "\n",
		at("repo", "common", ".git", "HEAD"):      "ref: refs/heads/main\n",
		at("repo", "common", ".git", "commondir"): at("other", ".git") + "\n",
	} {
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(at("repo", "link"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(at("other", ".git"), at("repo", "link", ".git")); err != nil {
		t.Fatal(err)
	}

	// Something has run in a sandbox in the plain folder, and a repository is in it since.
	of, err := projectOf(fsb, at("plain"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{of.home, at("plain", "made")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	git(at("plain", "made"), "init", "-q")

	for dir, want := range map[string]Repository{
		at("repo"): {Root: at("repo"), Common: at("repo", ".git"), GitDir: at("repo", ".git")},
		at("tree"): {Root: at("tree"), Common: at("repo", ".git"), GitDir: at("repo", ".git", "worktrees", "tree")},
	} {
		if got, err := RepositoryOf(fsb, dir); err != nil || got != want {
			t.Errorf("of %s it says %+v, %v, want %+v", dir, got, err, want)
		}
	}
	for dir, why := range map[string]string{
		at("repo", "sub"):    "the root of its project",
		at("plain"):          "a plain folder",
		at("repo", "nested"): "lies in the repository in " + at("repo"),
		at("plain", "made"):  "programs have run in a sandbox",
		at("repo", "module"): "",
		at("repo", "file"):   "a plain folder",
		at("repo", "common"): "",
		at("repo", "link"):   "",
	} {
		got, err := RepositoryOf(fsb, dir)
		if err == nil {
			t.Errorf("%s is taken for the repository %+v", dir, got)
			continue
		}
		if said := err.Error(); !strings.Contains(said, why) || !strings.Contains(said, "Apply the job at the root of its project, or leave out worktree and review") {
			t.Errorf("of %s it says %q, which is to name %q and what to do", dir, said, why)
		}
	}
}
