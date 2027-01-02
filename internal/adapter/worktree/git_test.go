package worktree

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func write(t *testing.T, dir, name, text string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func commit(t *testing.T, dir, message string) string {
	t.Helper()
	run(t, dir, "add", "-A")
	run(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", message)
	return strings.TrimSpace(run(t, dir, "rev-parse", "HEAD"))
}

// project is a repository with a few files committed, and that commit.
func project(t *testing.T) (dir, base string) {
	t.Helper()
	dir = repo(t)
	write(t, dir, ".gitignore", "build/\n*.log\n")
	write(t, dir, "Makefile", "all:\n")
	write(t, dir, "api/export.go", "package api\n")
	write(t, dir, "e2e/export_test.go", "package e2e\n")
	write(t, dir, "docs/old name.md", "old\n")
	return dir, commit(t, dir, "files")
}

func TestHeadIsTheCommitAndWhatDiffersFromIt(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	got, err := List(context.Background(), dir, "", "")
	if err != nil || got.Head != base || len(got.Paths) != 0 {
		t.Fatalf("clean: %+v %v", got, err)
	}
	write(t, dir, "api/export.go", "package api // more\n")
	write(t, dir, "notes/todo.txt", "untracked\n")
	write(t, dir, "build/out.bin", "ignored\n")
	run(t, dir, "mv", "docs/old name.md", "docs/new.md")
	got, err = List(context.Background(), dir, "", "")
	if want := []string{"api/export.go", "docs/new.md", "docs/old name.md", "notes/todo.txt"}; err != nil || got.Head != base || !slices.Equal(got.Paths, want) {
		t.Fatalf("got %+v %v, want %q", got, err, want)
	}
	// Only the root of a checkout will do, as that is the folder floe knows to be the task's.
	for _, not := range []string{t.TempDir(), filepath.Join(dir, "api"), filepath.Join(dir, "gone")} {
		if _, err := List(context.Background(), not, "", ""); err == nil {
			t.Errorf("%s is taken for a checkout", not)
		}
	}
}

// changes is what differs from a commit in dir.
func changes(t *testing.T, dir, base string) []string {
	t.Helper()
	got, err := List(context.Background(), dir, "", base)
	if err != nil {
		t.Fatal(err)
	}
	return got.Paths
}

func TestChangesAreAllThatDiffersFromACommit(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	if got := changes(t, dir, base); len(got) != 0 {
		t.Fatalf("nothing changed, but: %q", got)
	}
	// Committed, staged, changed, deleted, renamed, untracked and ignored.
	write(t, dir, "api/import.go", "package api\n")
	commit(t, dir, "import")
	write(t, dir, "api/staged.go", "package api\n")
	run(t, dir, "add", "api/staged.go")
	write(t, dir, "Makefile", "all: test\n")
	if err := os.Remove(filepath.Join(dir, "e2e", "export_test.go")); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "mv", "docs/old name.md", "docs/new.md")
	write(t, dir, "notes/deep/todo.txt", "untracked\n")
	write(t, dir, "build/out.bin", "ignored\n")
	write(t, dir, "run.log", "ignored\n")
	want := []string{"Makefile", "api/import.go", "api/staged.go", "docs/new.md", "docs/old name.md", "e2e/export_test.go", "notes/deep/todo.txt"}
	if got := changes(t, dir, base); !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}

	// What is as it was, in what is committed and on disk, has not changed, whatever
	// happened in between.
	commit(t, dir, "all of it")
	write(t, dir, "Makefile", "all:\n")
	write(t, dir, "e2e/export_test.go", "package e2e\n")
	run(t, dir, "mv", "docs/new.md", "docs/old name.md")
	if err := os.RemoveAll(filepath.Join(dir, "notes")); err != nil {
		t.Fatal(err)
	}
	commit(t, dir, "back")
	if got, want := changes(t, dir, base), []string{"api/import.go", "api/staged.go"}; !slices.Equal(got, want) {
		t.Fatalf("once put back: %q, want %q", got, want)
	}

	if _, err := List(context.Background(), dir, "", "0123456789012345678901234567890123456789"); err == nil || !strings.Contains(err.Error(), "git's store does not have 0123") {
		t.Errorf("a commit that is not there: %v", err)
	}
	// Without one it would say what differs from the commit that is checked out.
	g := NewGit("", plainly)
	defer g.Close()
	g.Start(domain.TreeRequest{ID: 1, Kind: domain.TreeChanges, Dir: dir})
	if got := take(t, g); got.Err == "" {
		t.Errorf("no commit is taken for one: %+v", got)
	}
}

func TestWhatIsCommittedCountsEvenIfTheFilesWerePutBack(t *testing.T) {
	t.Parallel()
	const frozen = "e2e/export_test.go"
	for name, hide := range map[string]func(t *testing.T, dir string){
		"a committed change put back on disk": func(t *testing.T, dir string) {
			write(t, dir, frozen, "package e2e // weakened\n")
			commit(t, dir, "weaken")
			write(t, dir, frozen, "package e2e\n")
		},
		"a staged change put back on disk": func(t *testing.T, dir string) {
			write(t, dir, frozen, "package e2e // weakened\n")
			run(t, dir, "add", frozen)
			write(t, dir, frozen, "package e2e\n")
		},
		"a staged change that is marked as not to be looked at": func(t *testing.T, dir string) {
			write(t, dir, frozen, "package e2e // weakened\n")
			run(t, dir, "add", frozen)
			write(t, dir, frozen, "package e2e\n")
			run(t, dir, "update-index", "--skip-worktree", frozen)
		},
		"a committed deletion with a copy left there": func(t *testing.T, dir string) {
			run(t, dir, "rm", "-q", frozen)
			commit(t, dir, "delete")
			write(t, dir, frozen, "package e2e\n")
		},
	} {
		dir, base := project(t)
		hide(t, dir)
		if got := changes(t, dir, base); !slices.Equal(got, []string{frozen}) {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

func TestNoSettingOfTheCheckoutHidesAChange(t *testing.T) {
	t.Parallel()
	const frozen = "e2e/export_test.go"
	for name, tc := range map[string]struct {
		hide func(t *testing.T, dir string)
		want string
	}{
		"skip-worktree": {func(t *testing.T, dir string) {
			run(t, dir, "update-index", "--skip-worktree", frozen)
			write(t, dir, frozen, "package e2e // weakened\n")
		}, frozen},
		"assume-unchanged": {func(t *testing.T, dir string) {
			run(t, dir, "update-index", "--assume-unchanged", frozen)
			write(t, dir, frozen, "package e2e // weakened\n")
		}, frozen},
		"a clean filter": {func(t *testing.T, dir string) {
			run(t, dir, "config", "filter.same.clean", "echo package e2e")
			write(t, dir, ".git/info/attributes", "e2e/* filter=same\n")
			write(t, dir, frozen, "package e2e // weakened\n")
		}, frozen},
		"core.fileMode": {func(t *testing.T, dir string) {
			run(t, dir, "config", "core.fileMode", "false")
			if err := os.Chmod(filepath.Join(dir, frozen), 0o755); err != nil {
				t.Fatal(err)
			}
		}, frozen},
		"a staged change that an index would take for the file": {func(t *testing.T, dir string) {
			write(t, dir, frozen, "package e2e // weakened\n")
			run(t, dir, "add", frozen)
		}, frozen},
		"git's own list of what to ignore": {func(t *testing.T, dir string) {
			write(t, dir, ".git/info/exclude", "e2e/new_test.go\n")
			write(t, dir, "e2e/new_test.go", "package e2e\n")
		}, "e2e/new_test.go"},
		"the user's list of what to ignore": {func(t *testing.T, dir string) {
			run(t, dir, "config", "core.excludesFile", filepath.Join(dir, ".git", "mine"))
			write(t, dir, ".git/mine", "e2e/new_test.go\n")
			write(t, dir, "e2e/new_test.go", "package e2e\n")
		}, "e2e/new_test.go"},
		"an object that stands in for the commit's": {func(t *testing.T, dir string) {
			write(t, dir, frozen, "package e2e // weakened\n")
			weak := commit(t, dir, "weaken")
			run(t, dir, "replace", strings.TrimSpace(run(t, dir, "rev-parse", "HEAD~1")), weak)
		}, frozen},
	} {
		dir, base := project(t)
		tc.hide(t, dir)
		if got := changes(t, dir, base); !slices.Equal(got, []string{tc.want}) {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

func TestOnlyWhatTheCommitIgnoresIsIgnored(t *testing.T) {
	t.Parallel()
	dir := repo(t)
	write(t, dir, ".gitignore", "build/\n*.log\n!keep.log\n")
	write(t, dir, "web/.gitignore", "/dist\nnode_modules/\ntmp/*.txt\n# a comment\n\n")
	write(t, dir, "web/app.js", "app\n")
	write(t, dir, "web/vendored.log", "tracked though ignored\n")
	run(t, dir, "add", "-f", "web/vendored.log")
	base := commit(t, dir, "files")
	for _, ignored := range []string{"build/a", "web/build/a", "a.log", "web/dist/a.js", "web/node_modules/x/index.js", "web/lib/node_modules/y.js", "web/tmp/a.txt"} {
		write(t, dir, ignored, "left by a build\n")
	}
	if got := changes(t, dir, base); len(got) != 0 {
		t.Fatalf("what the commit ignores counts: %q", got)
	}
	// What is tracked counts though it is ignored, and so does what a rule excepts or
	// does not reach.
	write(t, dir, "web/vendored.log", "changed\n")
	for _, seen := range []string{"keep.log", "dist/a.js", "web/src/dist/a.js", "web/tmp/deep/a.txt", "tmp/a.txt"} {
		write(t, dir, seen, "new\n")
	}
	want := []string{"dist/a.js", "keep.log", "tmp/a.txt", "web/src/dist/a.js", "web/tmp/deep/a.txt", "web/vendored.log"}
	if got := changes(t, dir, base); !slices.Equal(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}

	// A rule that was added since hides nothing, not even itself.
	dir, base = project(t)
	write(t, dir, "e2e/.gitignore", ".gitignore\nnew_test.go\n")
	write(t, dir, "e2e/new_test.go", "package e2e\n")
	write(t, dir, ".gitignore", "build/\n*.log\ne2e/other_test.go\n")
	write(t, dir, "e2e/other_test.go", "package e2e\n")
	want = []string{".gitignore", "e2e/.gitignore", "e2e/new_test.go", "e2e/other_test.go"}
	if got := changes(t, dir, base); !slices.Equal(got, want) {
		t.Fatalf("with new rules: %q, want %q", got, want)
	}
}

func TestARepositoryInsideTheCheckoutHidesNoFiles(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	run(t, dir, "init", "-q", "api/sub")
	write(t, dir, "api/sub/b_test.go", "package sub\n")
	write(t, dir, "api/sub/deep/c.go", "package deep\n")
	// Nor does a folder that is only named as git's own is.
	write(t, dir, "docs/.git/evil_test.go", "package evil\n")
	got := changes(t, dir, base)
	for _, want := range []string{"api/sub/b_test.go", "api/sub/deep/c.go", "api/sub/.git/HEAD", "docs/.git/evil_test.go"} {
		if !slices.Contains(got, want) {
			t.Errorf("no %s in %q", want, got)
		}
	}
	if slices.ContainsFunc(got, func(p string) bool { return strings.HasPrefix(p, ".git") }) {
		t.Errorf("git's own folder counts: %q", got)
	}
}

// listing is all that List says of dir since a commit.
func listing(t *testing.T, dir, base string) Listing {
	t.Helper()
	l, err := List(context.Background(), dir, "", base)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestOtherKindsOfFilesCountAsChanges(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	if err := os.Remove(filepath.Join(dir, "Makefile")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("api/export.go", filepath.Join(dir, "Makefile")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("nowhere", filepath.Join(dir, "dangling")); err != nil {
		t.Fatal(err)
	}
	l := listing(t, dir, base)
	if want := []string{"Makefile", "dangling"}; !slices.Equal(l.Paths, want) || len(l.Links) != 0 {
		t.Fatalf("got %+v, want %q", l, want)
	}
	// A link that is committed is the same as long as it points to the same.
	base = commit(t, dir, "links")
	if l := listing(t, dir, base); len(l.Paths) != 0 {
		t.Fatalf("nothing changed, but: %+v", l)
	}
	if err := os.Remove(filepath.Join(dir, "Makefile")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("docs", filepath.Join(dir, "Makefile")); err != nil {
		t.Fatal(err)
	}
	if l := listing(t, dir, base); !slices.Equal(l.Paths, []string{"Makefile"}) || !slices.Equal(l.Links, []string{"Makefile"}) {
		t.Fatalf("a link that now points to a folder: %+v", l)
	}
}

func TestNothingBehindALinkGoesUnjudged(t *testing.T) {
	t.Parallel()
	for name, to := range map[string]func(dir string) string{
		"outside the checkout":           func(string) string { return filepath.Join(t.TempDir(), "out") },
		"in a folder the commit ignores": func(dir string) string { return filepath.Join(dir, "build", "e2e") },
		"elsewhere in the checkout":      func(dir string) string { return filepath.Join(dir, "moved") },
	} {
		dir, base := project(t)
		target := to(dir)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		// The files of the commit are still there to read through the link, and as they were.
		if err := os.Rename(filepath.Join(dir, "e2e"), target); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, "e2e")); err != nil {
			t.Fatal(err)
		}
		write(t, dir, "e2e/zz_test.go", "package e2e\n")
		l := listing(t, dir, base)
		if !slices.Contains(l.Paths, "e2e/export_test.go") || !slices.Equal(l.Links, []string{"e2e"}) || !slices.Contains(l.Paths, "e2e") {
			t.Errorf("%s: got %+v", name, l)
		}
	}

	// A new link to a folder is said to be one, wherever it is and whatever it is to.
	dir, base := project(t)
	outside := t.TempDir()
	for link, target := range map[string]string{"api/out": outside, "api/tests": "../e2e", "api/file": "../Makefile"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Fatal(err)
		}
	}
	write(t, dir, "api/out/zz_test.go", "package out\n")
	l := listing(t, dir, base)
	if want := []string{"api/file", "api/out", "api/tests"}; !slices.Equal(l.Paths, want) || !slices.Equal(l.Links, []string{"api/out", "api/tests"}) {
		t.Fatalf("got %+v", l)
	}
	// Committed too, as it is new since the commit.
	commit(t, dir, "links")
	if l := listing(t, dir, base); !slices.Equal(l.Links, []string{"api/out", "api/tests"}) {
		t.Fatalf("once committed: %+v", l)
	}
}

// copyOf makes a copy of the files of dir, without git's own, and returns its folder.
func copyOf(t *testing.T, dir string) string {
	t.Helper()
	to := filepath.Join(t.TempDir(), "copy")
	if err := os.CopyFS(to, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(to, ".git")); err != nil {
		t.Fatal(err)
	}
	// There a folder is ignored, of which git names only the folder.
	run(t, dir, "init", "-q", filepath.Join(to, "build"))
	return to
}

func TestNoSettingMovesWhereFloeLooks(t *testing.T) {
	t.Parallel()
	const frozen = "e2e/export_test.go"
	for name, move := range map[string]func(t *testing.T, repo, dir string){
		"core.worktree": func(t *testing.T, _, dir string) {
			to := copyOf(t, dir)
			run(t, dir, "config", "core.worktree", to)
		},
		"core.worktree of this worktree alone": func(t *testing.T, _, dir string) {
			to := copyOf(t, dir)
			run(t, dir, "config", "extensions.worktreeConfig", "true")
			run(t, dir, "config", "--worktree", "core.worktree", to)
		},
		"core.bare": func(t *testing.T, _, dir string) {
			run(t, dir, "config", "core.bare", "true")
		},
	} {
		for _, linked := range []bool{false, true} {
			repo, base := project(t)
			dir := repo
			if linked {
				tree, err := Ensure(repo, "csv-api")
				if err != nil {
					t.Fatal(err)
				}
				dir = tree.Path
			}
			move(t, repo, dir)
			write(t, dir, frozen, "package e2e // weakened\n")
			write(t, dir, "build", "a file, which the commit's rule for a folder does not ignore\n")
			l, err := List(context.Background(), dir, repo, base)
			if err != nil || !slices.Equal(l.Paths, []string{"build", frozen}) {
				t.Errorf("%s, in a linked worktree %v: got %+v", name, linked, l)
			}
		}
	}
}

func TestOnlyACheckoutOfTheJobsRepositoryCounts(t *testing.T) {
	t.Parallel()
	repo, base := project(t)
	tree, err := Ensure(repo, "csv-api")
	if err != nil {
		t.Fatal(err)
	}
	dir := tree.Path
	if l, err := List(context.Background(), dir, repo, base); err != nil || len(l.Paths) != 0 || l.Branch != "refs/heads/csv-api" {
		t.Fatalf("as floe made it: %+v %v", l, err)
	}
	// The branch has a change, but the folder is made a checkout of a copy of the
	// repository in which it has none.
	write(t, dir, "e2e/export_test.go", "package e2e // weakened\n")
	commit(t, dir, "weaken")
	fake := filepath.Join(t.TempDir(), "fake")
	run(t, repo, "clone", "-q", "--no-local", repo, fake)
	run(t, fake, "checkout", "-q", "-b", "csv-api", base)
	if err := os.Remove(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	write(t, dir, ".git", "gitdir: "+filepath.Join(fake, ".git")+"\n")
	write(t, dir, "e2e/export_test.go", "package e2e\n")
	if l, err := List(context.Background(), dir, "", base); err != nil || len(l.Paths) != 0 {
		t.Fatalf("the copy is not as the test means it: %+v %v", l, err)
	}
	if l, err := List(context.Background(), dir, repo, base); err == nil || !strings.Contains(err.Error(), "is no longer a worktree of the repository in "+repo) {
		t.Fatalf("got %+v %v", l, err)
	}

	// Without git's own there, the repository of a folder above is not taken for its.
	repo, base = project(t)
	inside := filepath.Join(repo, "build", "tree")
	run(t, repo, "worktree", "add", "-q", "-b", "inside", inside)
	if err := os.Remove(filepath.Join(inside, ".git")); err != nil {
		t.Fatal(err)
	}
	if l, err := List(context.Background(), inside, repo, base); err == nil {
		t.Fatalf("got %+v", l)
	}
}

func TestGitsOwnVariablesOfTheServerDoNotCount(t *testing.T) {
	other, _ := project(t)
	write(t, other, "e2e/export_test.go", "package e2e // weakened\n")
	commit(t, other, "the same there, so that nothing differs from it")
	dir, base := project(t)
	write(t, dir, "e2e/export_test.go", "package e2e // weakened\n")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	t.Setenv("GIT_INDEX_FILE", filepath.Join(other, ".git", "index"))
	l, err := List(context.Background(), dir, "", base)
	if err != nil || !slices.Equal(l.Paths, []string{"e2e/export_test.go"}) || l.Head != base {
		t.Fatalf("got %+v %v", l, err)
	}
}

func TestARuleIgnoresOnlyTheNameAsItIsWritten(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	run(t, dir, "config", "core.ignorecase", "true")
	write(t, dir, "Build/out.bin", "not what the rule is for\n")
	if got, want := changes(t, dir, base), []string{"Build/out.bin"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestGitEndsInTimeWhateverItStarted(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	began := time.Now()
	// The alias leaves a program behind that holds git's output open.
	_, err := checkout{root: dir}.git(ctx, "", []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=alias.hang", "GIT_CONFIG_VALUE_0=!sleep 30 & sleep 30"}, "hang")
	if took := time.Since(began); err == nil || took > 10*time.Second {
		t.Fatalf("it took %s: %v", took, err)
	}
}

// take waits for what came of the next request.
func take(t *testing.T, g *Git) domain.TreeResult {
	t.Helper()
	select {
	case <-g.Ended():
	case <-time.After(20 * time.Second):
		t.Fatal("git did not answer")
	}
	results := g.TakeEnded()
	if len(results) != 1 {
		t.Fatalf("got %+v", results)
	}
	return results[0]
}

func TestGitAnswersRequestsWithoutHoldingAnyoneUp(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	g := NewGit("", plainly)
	defer g.Close()
	g.Start(domain.TreeRequest{ID: 1, Kind: domain.TreeHead, Dir: dir})
	if got := take(t, g); got.ID != 1 || got.Head != base || got.Err != "" || len(got.Paths) != 0 || got.Branch != "refs/heads/main" {
		t.Fatalf("head: %+v", got)
	}
	write(t, dir, "e2e/new_test.go", "package e2e\n")
	g.Start(domain.TreeRequest{ID: 2, Kind: domain.TreeChanges, Dir: dir, Commit: base})
	if got := take(t, g); got.ID != 2 || got.Err != "" || !slices.Equal(got.Paths, []string{"e2e/new_test.go"}) {
		t.Fatalf("changes: %+v", got)
	}
	// A commit on the branch is not what counts once another is checked out: floe is told
	// which, and judges that.
	commit(t, dir, "on main")
	run(t, dir, "checkout", "-q", "--detach", base)
	g.Start(domain.TreeRequest{ID: 20, Kind: domain.TreeChanges, Dir: dir, Commit: base})
	if got := take(t, g); got.Err != "" || len(got.Paths) != 0 || got.Branch != "HEAD" {
		t.Fatalf("with no branch checked out: %+v", got)
	}
	run(t, dir, "checkout", "-q", "-b", "other")
	g.Start(domain.TreeRequest{ID: 21, Kind: domain.TreeChanges, Dir: dir, Commit: base})
	if got := take(t, g); got.Err != "" || got.Branch != "refs/heads/other" {
		t.Fatalf("on another branch: %+v", got)
	}
	run(t, dir, "checkout", "-q", "main")
	g.Start(domain.TreeRequest{ID: 22, Kind: domain.TreeChanges, Dir: dir, Commit: base})
	if got := take(t, g); got.Branch != "refs/heads/main" || !slices.Equal(got.Paths, []string{"e2e/new_test.go"}) {
		t.Fatalf("back on its branch: %+v", got)
	}
	g.Start(domain.TreeRequest{ID: 3, Kind: domain.TreeChanges, Dir: filepath.Join(dir, "gone"), Commit: base})
	if got := take(t, g); got.ID != 3 || got.Err == "" {
		t.Fatalf("in a folder that is not there: %+v", got)
	}
	// One that was given up may still be told, and what is closed takes no more.
	g.Start(domain.TreeRequest{ID: 4, Kind: domain.TreeHead, Dir: dir})
	g.Stop(4)
	g.Stop(99)
	if got := take(t, g); got.ID != 4 {
		t.Fatalf("got %+v", got)
	}
	g.Close()
	g.Start(domain.TreeRequest{ID: 5, Kind: domain.TreeHead, Dir: dir})
	select {
	case <-g.Ended():
		t.Fatalf("it answered once closed: %+v", g.TakeEnded())
	case <-time.After(50 * time.Millisecond):
	}
}

func TestInsideTellsACheckoutFromAnyOtherFolder(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	if !Inside(dir) || !Inside(filepath.Join(dir, "api")) || Inside(t.TempDir()) {
		t.Error("it cannot tell")
	}
}

// loose is the file of an object that is not packed.
func loose(t *testing.T, store, id string) string {
	t.Helper()
	return filepath.Join(store, id[:2], id[2:])
}

// forged weakens a test in dir and returns the names of the folder e2e as the commit
// has it and as it is now, for a test to put the one under the name of the other.
func forged(t *testing.T, dir string) (was, now string) {
	t.Helper()
	was = strings.TrimSpace(run(t, dir, "rev-parse", "HEAD:e2e"))
	write(t, dir, "e2e/export_test.go", "package e2e // weakened\n")
	run(t, dir, "add", "-A")
	now = strings.TrimSpace(run(t, dir, "rev-parse", strings.TrimSpace(run(t, dir, "write-tree"))+":e2e"))
	return was, now
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	content, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, content, 0o444); err != nil {
		t.Fatal(err)
	}
}

func TestWhatGitsStoreSaysUnderANameIsNotTakenOnTrust(t *testing.T) {
	t.Parallel()
	// The folder of the commit as it is now, under the name of the one that the commit has.
	dir, base := project(t)
	store := filepath.Join(dir, ".git", "objects")
	was, now := forged(t, dir)
	if err := os.Remove(loose(t, store, was)); err != nil {
		t.Fatal(err)
	}
	copyFile(t, loose(t, store, now), loose(t, store, was))
	if l, err := List(context.Background(), dir, "", base); err == nil || !strings.Contains(err.Error(), "git's store holds something else under "+was) {
		t.Fatalf("got %+v %v", l, err)
	}

	// The same from a second store that the first is set to read from, with all else packed.
	dir, base = project(t)
	store = filepath.Join(dir, ".git", "objects")
	was, now = forged(t, dir)
	second := filepath.Join(t.TempDir(), "objects")
	copyFile(t, loose(t, store, now), loose(t, second, was))
	if err := os.Remove(loose(t, store, was)); err != nil {
		t.Fatal(err)
	}
	write(t, dir, ".git/objects/info/alternates", second+"\n")
	if l, err := List(context.Background(), dir, "", base); err == nil || !strings.Contains(err.Error(), "git's store holds something else under "+was) {
		t.Fatalf("from a second store: %+v %v", l, err)
	}

	// A store that is packed, and honest, reads as any other.
	dir, base = project(t)
	write(t, dir, "e2e/export_test.go", "package e2e // weakened\n")
	commit(t, dir, "weaken")
	run(t, dir, "gc", "-q", "--prune=now")
	if got := changes(t, dir, base); !slices.Equal(got, []string{"e2e/export_test.go"}) {
		t.Fatalf("packed: %q", got)
	}
}

// withSubmodule makes a repository that has another at vendor/lib, and a fresh checkout
// of it in which that folder is empty. It returns the checkout and its commit.
func withSubmodule(t *testing.T) (dir, base string) {
	t.Helper()
	lib := repo(t)
	write(t, lib, "suite/case1.txt", "expect 4\n")
	write(t, lib, ".gitignore", "*.tmp\n")
	commit(t, lib, "the suite")
	origin, _ := project(t)
	run(t, origin, "-c", "protocol.file.allow=always", "submodule", "-q", "add", lib, "vendor/lib")
	base = commit(t, origin, "with the suite")
	dir = filepath.Join(t.TempDir(), "checkout")
	run(t, origin, "clone", "-q", origin, dir)
	return dir, base
}

func TestASubmoduleIsAsTheCommitHasItOrCountsAsChanged(t *testing.T) {
	t.Parallel()
	dir, base := withSubmodule(t)
	if got := changes(t, dir, base); len(got) != 0 {
		t.Fatalf("before it is fetched: %q", got)
	}
	// A file in its folder, which is not a checkout yet.
	write(t, dir, "vendor/lib/zz_test.go", "package lib\n")
	if got, want := changes(t, dir, base), []string{"vendor/lib", "vendor/lib/zz_test.go"}; !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if err := os.Remove(filepath.Join(dir, "vendor/lib/zz_test.go")); err != nil {
		t.Fatal(err)
	}

	run(t, dir, "-c", "protocol.file.allow=always", "submodule", "-q", "update", "--init")
	write(t, dir, "vendor/lib/left.tmp", "what the submodule's own commit ignores\n")
	if got := changes(t, dir, base); len(got) != 0 {
		t.Fatalf("once fetched: %q", got)
	}
	// A file of it changed, which the checkout around it does not stage.
	write(t, dir, "vendor/lib/suite/case1.txt", "expect 5\n")
	want := []string{"vendor/lib", "vendor/lib/suite/case1.txt"}
	if got := changes(t, dir, base); !slices.Equal(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	// And committed there.
	commit(t, filepath.Join(dir, "vendor", "lib"), "expect more")
	if got := changes(t, dir, base); !slices.Equal(got, want) {
		t.Fatalf("committed in it: %q, want %q", got, want)
	}
}

func TestWhatCannotBeReadCountsOnlyWhereTheCommitIgnoresIt(t *testing.T) {
	t.Parallel()
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	closed := func(t *testing.T, dir, folder string) {
		write(t, dir, folder+"/secret", "kept to itself\n")
		full := filepath.Join(dir, filepath.FromSlash(folder))
		if err := os.Chmod(full, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(full, 0o755) })
	}
	dir, base := project(t)
	closed(t, dir, "build/pg")
	if got := changes(t, dir, base); len(got) != 0 {
		t.Fatalf("below a folder that the commit ignores: %q", got)
	}
	// Not where the commit ignores only what else is there.
	for _, folder := range []string{"data", "logs/kept"} {
		dir, base := project(t)
		write(t, dir, "logs/run.log", "ignored\n")
		closed(t, dir, folder)
		if got, err := List(context.Background(), dir, "", base); err == nil {
			t.Errorf("%s cannot be read, but floe says %q", folder, got.Paths)
		}
	}
}

func TestAPipeWhereAFileWasHoldsNothingUp(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() { done <- same(pipe, false, entry{mode: "100644", id: strings.Repeat("0", 40)}) }()
	select {
	case is := <-done:
		if is {
			t.Error("a pipe is taken for the file")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("floe waits for someone to write to the pipe")
	}
}

func TestNothingThatGitReadsFromIsLeftWhereOthersCanWrite(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	dir, base := project(t)
	write(t, dir, "build/out.bin", "ignored\n")
	write(t, dir, "new.txt", "new\n")
	if got := changes(t, dir, base); !slices.Equal(got, []string{"new.txt"}) {
		t.Fatalf("got %q", got)
	}
	if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
		t.Fatalf("left behind: %v %v", left, err)
	}
}

func TestGitSaysWhatDiffersFromTheCommitThatTheWorkBeganFromToo(t *testing.T) {
	t.Parallel()
	dir, first := project(t)
	write(t, dir, "api/handler.go", "package api\n")
	commit(t, dir, "the task before")
	g := NewGit("", plainly)
	defer g.Close()
	g.Start(domain.TreeRequest{ID: 1, Kind: domain.TreeHead, Dir: dir})
	began := take(t, g).Head
	write(t, dir, "docs/api.md", "# api\n")
	g.Start(domain.TreeRequest{ID: 2, Kind: domain.TreeChanges, Dir: dir, Commit: began, First: first})
	got := take(t, g)
	if got.Err != "" || !slices.Equal(got.Paths, []string{"docs/api.md"}) || !slices.Equal(got.FirstPaths, []string{"api/handler.go", "docs/api.md"}) {
		t.Fatalf("got %+v", got)
	}
	g.Start(domain.TreeRequest{ID: 3, Kind: domain.TreeChanges, Dir: dir, Commit: began, First: "0000000000000000000000000000000000000000"})
	if got := take(t, g); got.Err == "" {
		t.Fatalf("with a commit that is not there: %+v", got)
	}
}

func TestGitSaysWhatDiffersFromCommitsThatMayBeMergedIn(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	run(t, dir, "checkout", "-q", "-b", "csv-api")
	write(t, dir, "api/handler.go", "package api\n")
	if err := os.Remove(filepath.Join(dir, "Makefile")); err != nil {
		t.Fatal(err)
	}
	tip := commit(t, dir, "the endpoint")
	run(t, dir, "checkout", "-q", "main")
	run(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "merge", "-q", "--no-ff", "-m", "merge", "csv-api")
	write(t, dir, "web/button.js", "button\n")
	g := NewGit("", plainly)
	defer g.Close()
	gone := "0000000000000000000000000000000000000000"
	ask := func(id domain.CheckID) domain.TreeResult {
		g.Start(domain.TreeRequest{ID: id, Kind: domain.TreeChanges, Dir: dir, Commit: base, Merged: []string{gone, tip}})
		return take(t, g)
	}
	// What the other commit has, and what it deleted, is as in it. One that is not there
	// is left out.
	got := ask(1)
	want := []domain.TreeMerged{{Commits: []string{tip}, Paths: []string{"web/button.js"}}}
	if got.Err != "" || !slices.Equal(got.Paths, []string{"Makefile", "api/handler.go", "web/button.js"}) || !reflect.DeepEqual(got.Merged, want) {
		t.Fatalf("got %+v", got)
	}
	// Changed since on disk alone, or put back where the other deleted it, it is not.
	write(t, dir, "api/handler.go", "package api // and more\n")
	write(t, dir, "Makefile", "all:\n")
	want[0].Paths = []string{"Makefile", "api/handler.go", "web/button.js"}
	if got := ask(2); !reflect.DeepEqual(got.Merged, want) {
		t.Fatalf("once changed: %+v", got)
	}
}

// sideBySide makes two branches from the commit of a project, each with another line of
// one file changed and a file of its own, and returns the commit of each.
func sideBySide(t *testing.T, dir string, theirs string) (api, db string) {
	t.Helper()
	write(t, dir, "shared.txt", "one\ntwo\nthree\nfour\nfive\n")
	commit(t, dir, "shared")
	run(t, dir, "checkout", "-q", "-b", "csv-api")
	write(t, dir, "shared.txt", "one of api\ntwo\nthree\nfour\nfive\n")
	write(t, dir, "api/handler.go", "package api\n")
	api = commit(t, dir, "api")
	run(t, dir, "checkout", "-q", "-b", "csv-db", "main")
	write(t, dir, "shared.txt", theirs)
	write(t, dir, "db/schema.sql", "create\n")
	db = commit(t, dir, "db")
	run(t, dir, "checkout", "-q", "-b", "csv-button", "main")
	return api, db
}

func TestWhatGitMergesOfTwoCommitsByItselfIsAsMerged(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	api, db := sideBySide(t, dir, "one\ntwo\nthree\nfour\nfive of db\n")
	base := strings.TrimSpace(run(t, dir, "rev-parse", "HEAD"))
	merge := []string{"-c", "user.name=t", "-c", "user.email=t@example.com", "merge", "-q", "--no-ff", "-m", "merge"}
	run(t, dir, append(merge, "csv-api")...)
	run(t, dir, append(merge, "csv-db")...)
	write(t, dir, "web/button.js", "button\n")
	g := NewGit("", plainly)
	defer g.Close()
	ask := func(id domain.CheckID) []domain.TreeMerged {
		t.Helper()
		g.Start(domain.TreeRequest{ID: id, Kind: domain.TreeChanges, Dir: dir, Commit: base, Merged: []string{api, db}})
		got := take(t, g)
		if got.Err != "" || len(got.Merged) != 3 || !slices.Equal(got.Merged[2].Commits, []string{api, db}) {
			t.Fatalf("got %+v", got)
		}
		return got.Merged
	}
	// The file that both changed is as neither has it, but as git merges the two.
	got := ask(1)
	if !slices.Contains(got[0].Paths, "shared.txt") || !slices.Contains(got[1].Paths, "shared.txt") || !slices.Equal(got[2].Paths, []string{"web/button.js"}) {
		t.Fatalf("got %+v", got)
	}
	// Nothing of that is left in the repository.
	if left := run(t, dir, "count-objects", "-v"); !strings.Contains(left, "garbage: 0") || strings.Contains(run(t, dir, "fsck", "--unreachable", "--no-reflogs"), "unreachable") {
		t.Errorf("git has: %s", left)
	}
	write(t, dir, "shared.txt", "one of api\ntwo\nthree, by the task\nfour\nfive of db\n")
	if got := ask(2); !slices.Equal(got[2].Paths, []string{"shared.txt", "web/button.js"}) {
		t.Fatalf("once changed further: %+v", got)
	}
}

func TestAMergeThatNeededAHandIsNotGitsOwn(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	api, db := sideBySide(t, dir, "one of db\ntwo\nthree\nfour\nfive\n")
	// What the task made of the line that both changed, and git's own marks for it.
	for _, resolved := range []string{"one of both\ntwo\nthree\nfour\nfive\n", "<<<<<<< " + api + "\none of api\n=======\none of db\n>>>>>>> " + db + "\ntwo\nthree\nfour\nfive\n"} {
		write(t, dir, "shared.txt", resolved)
		paths, ok, err := MergeOf(context.Background(), dir, "", []string{api, db})
		if err != nil || !ok || !slices.Contains(paths, "shared.txt") {
			t.Fatalf("with %q: %q %v %v", resolved, paths, ok, err)
		}
	}
	// Commits with nothing in common are not merged, and one is not a merge.
	other := repo(t)
	// Made in the same second, the first commits of two repositories are one and the same.
	run(t, other, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--amend", "--allow-empty", "-m", "first of another")
	write(t, other, "a", "a\n")
	stranger := commit(t, other, "a")
	run(t, dir, "fetch", "-q", other, "HEAD")
	for _, commits := range [][]string{{api, stranger}, {api}, nil} {
		if paths, ok, err := MergeOf(context.Background(), dir, "", commits); ok || err != nil {
			t.Errorf("of %q: %q %v %v", commits, paths, ok, err)
		}
	}
}

func TestAMergeIsNotMadeOfAFileThatIsNotWhatItsNameSays(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	api, db := sideBySide(t, dir, "one\ntwo\nthree\nfour\nfive of db\n")
	if _, ok, err := MergeOf(context.Background(), dir, "", []string{api, db}); !ok || err != nil {
		t.Fatalf("as it is: %v %v", ok, err)
	}
	// The file of one side, under the name of what the other has.
	store := filepath.Join(dir, ".git", "objects")
	was := strings.TrimSpace(run(t, dir, "rev-parse", db+":shared.txt"))
	write(t, dir, "forged.txt", "one\ntwo\nthree\nfour\nfive, and what the task wants\n")
	now := strings.TrimSpace(run(t, dir, "hash-object", "-w", "forged.txt"))
	if err := os.Remove(loose(t, store, was)); err != nil {
		t.Fatal(err)
	}
	copyFile(t, loose(t, store, now), loose(t, store, was))
	if paths, ok, _ := MergeOf(context.Background(), dir, "", []string{api, db}); ok {
		t.Fatalf("git's merge of it is taken: %q", paths)
	}
}
