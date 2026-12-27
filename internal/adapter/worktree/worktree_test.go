package worktree

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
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

// repo nests the repository one level down so the worktrees beside it
// stay inside the test's directory.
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

func TestEnsureBringsBackAWorktreeThatWasDeleted(t *testing.T) {
	app := repo(t)
	path := filepath.Join(filepath.Dir(app), "elsewhere")
	run(t, app, "worktree", "add", "-q", "-b", "x", path)
	tip := run(t, path, "rev-parse", "HEAD")
	for _, leaveEmpty := range []bool{false, true} {
		if err := os.RemoveAll(path); err != nil {
			t.Fatal(err)
		}
		if leaveEmpty {
			if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		res, err := Ensure(app, "x")
		if err != nil || res != (Result{Path: path, Created: true}) {
			t.Fatalf("empty directory %v: got %+v, %v; want it made again at %s", leaveEmpty, res, err, path)
		}
		if b, at := run(t, path, "branch", "--show-current"), run(t, path, "rev-parse", "HEAD"); b != "x" || at != tip {
			t.Fatalf("it is on %q at %s, want x at %s", b, at, tip)
		}
	}

	// A lock may mean a disk that is not plugged in.
	run(t, app, "worktree", "lock", path)
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if res, err := Ensure(app, "x"); err == nil || !strings.Contains(err.Error(), "locked") {
		t.Fatalf("locked: got %+v, %v; want an error", res, err)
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

func TestUndoRemovesOnlyWhatWasMade(t *testing.T) {
	dir := repo(t)
	run(t, dir, "branch", "old")
	there, err := Ensure(dir, "there")
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Ensure(dir, "there"); err != nil || Undo(dir, "there", again) != nil {
		t.Fatalf("one that was there: %+v, %v", again, err)
	}
	if _, err := os.Stat(there.Path); err != nil {
		t.Errorf("one that was there is gone: %v", err)
	}
	for _, branch := range []string{"old", "new"} {
		made, err := Ensure(dir, branch)
		if err != nil {
			t.Fatal(err)
		}
		if err := Undo(dir, branch, made); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(made.Path); !os.IsNotExist(err) {
			t.Errorf("the worktree of %s is still there: %v", branch, err)
		}
	}
	if got := run(t, dir, "branch", "--format=%(refname:short)"); got != "main\nold\nthere" {
		t.Errorf("the branches are %q", got)
	}
	made, err := Ensure(dir, "used")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(made.Path, "notes"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Undo(dir, "used", made); err == nil {
		t.Error("work that is not committed was thrown away")
	}
}

func TestOneThatLosesARaceForABranchDoesNotUndoTheOther(t *testing.T) {
	dir := repo(t)
	results, errs := make([]Result, 2), make([]error, 2)
	var both sync.WaitGroup
	for i := range results {
		both.Go(func() { results[i], errs[i] = Ensure(dir, "same") })
	}
	both.Wait()
	made := 0
	for i, r := range results {
		if r.Created {
			made++
		}
		if errs[i] != nil && r.Created {
			t.Errorf("it failed with %v and yet made %+v", errs[i], r)
		}
	}
	if made != 1 {
		t.Errorf("%d made it: %+v, %v", made, results, errs)
	}
}
