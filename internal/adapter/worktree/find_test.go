package worktree

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindTellsCheckoutsOfOneRepositoryApart(t *testing.T) {
	main := repo(t)
	sub := filepath.Join(main, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	inside := filepath.Join(main, ".claude", "worktrees", "x")
	run(t, main, "worktree", "add", "-q", "-b", "x", inside)

	want := Checkout{Root: main, Repo: filepath.Join(main, ".git")}
	for _, dir := range []string{main, sub} {
		if got, ok := Find(dir); !ok || got != want {
			t.Errorf("Find(%s) = %+v, %v; want %+v", dir, got, ok, want)
		}
	}
	want.Root = inside
	if got, ok := Find(inside); !ok || got != want {
		t.Errorf("in a worktree: %+v, %v; want %+v", got, ok, want)
	}

	outside, _ := Find(main)
	linked, _ := Find(inside)
	if !linked.SameRepo(outside) || linked.SameRoot(outside) || !linked.SameRoot(linked) {
		t.Errorf("%+v and %+v share a repository, not a checkout", linked, outside)
	}
	// Only where the disk ignores case, as macOS's does.
	upper := filepath.Join(filepath.Dir(main), "APP")
	if _, err := os.Stat(upper); err == nil {
		if got, ok := Find(upper); !ok || !got.SameRepo(outside) || !got.SameRoot(outside) {
			t.Errorf("in another case: %+v, %v", got, ok)
		}
	}

	link := filepath.Join(filepath.Dir(main), "link")
	if err := os.Symlink(main, link); err != nil {
		t.Fatal(err)
	}
	if got, ok := Find(link); !ok || got.Root != main {
		t.Errorf("through a symlink: %+v, %v", got, ok)
	}

	if other, ok := Find(repo(t)); !ok || other.Repo == want.Repo {
		t.Errorf("another repository: %+v, %v", other, ok)
	}
	for _, dir := range []string{"", "a", t.TempDir(), filepath.Join(main, "gone")} {
		if got, ok := Find(dir); ok {
			t.Errorf("Find(%q) = %+v", dir, got)
		}
	}
}
