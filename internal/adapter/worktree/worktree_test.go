package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseList(t *testing.T) {
	out := `worktree /src/app
HEAD 1111
branch refs/heads/main

worktree /src/app-worktrees/feature-x
HEAD 2222
branch refs/heads/feature/x

worktree /tmp/detached
HEAD 3333
detached

`
	want := []Entry{
		{Path: "/src/app", Branch: "main"},
		{Path: "/src/app-worktrees/feature-x", Branch: "feature/x"},
		{Path: "/tmp/detached"},
	}
	if got := parseList(out); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestDir(t *testing.T) {
	if got := Dir("/src/app/", "feature/login"); got != "/src/app-worktrees/feature-login" {
		t.Fatalf("got %q", got)
	}
}

// repo makes a git repository with one commit on main, in a directory of
// its own so the worktrees beside it stay inside the test's.
func repo(t *testing.T) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "app")
	run(t, base, "init", "-q", "-b", "main", dir)
	run(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "first")
	return dir
}

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestEnsureMakesAWorktreeBesideTheRepoAndThenReusesIt(t *testing.T) {
	app := repo(t)
	want := filepath.Join(filepath.Dir(app), "app-worktrees", "feature-x")

	res, err := Ensure(app, "feature/x")
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != want || !res.Created || !res.NewBranch {
		t.Fatalf("got %+v; want a new worktree and branch at %s", res, want)
	}
	if b := run(t, want, "branch", "--show-current"); b != "feature/x" {
		t.Fatalf("worktree is on %q", b)
	}

	// Asked again, even from inside that worktree, it is the same one.
	again, err := Ensure(want, "feature/x")
	if err != nil || again != (Result{Path: want}) {
		t.Fatalf("got %+v, %v; want the existing worktree", again, err)
	}

	// The main worktree's own branch is the main worktree.
	if res, err := Ensure(want, "main"); err != nil || res.Path != app || res.Created {
		t.Fatalf("got %+v, %v; want %s", res, err, app)
	}
}

func TestEnsureChecksOutABranchThatExists(t *testing.T) {
	app := repo(t)
	run(t, app, "branch", "old")
	res, err := Ensure(app, "old")
	if err != nil || !res.Created || res.NewBranch {
		t.Fatalf("got %+v, %v; want a worktree of the existing branch", res, err)
	}
}

func TestEnsureRefusesWhatItCannotDo(t *testing.T) {
	app := repo(t)
	if _, err := Ensure(app, "bad..name"); err == nil || !strings.Contains(err.Error(), "not a branch name") {
		t.Errorf("bad name: %v", err)
	}
	taken := Dir(app, "taken")
	if err := os.MkdirAll(taken, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Ensure(app, "taken"); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("taken directory: %v", err)
	}
	if _, err := Ensure(t.TempDir(), "x"); err == nil || !strings.Contains(err.Error(), "git") {
		t.Errorf("outside a repository: %v", err)
	}
}
