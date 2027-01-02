package worktree

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// A folder is a repository without a .git too, if what that would hold is in the folder
// itself. On Linux fsb puts an empty .git in a project that is no repository, so that
// nobody in the sandbox makes one there, and git then takes the folder itself for one.
func TestARepositoryThatTheSandboxLaidOpenInItsProjectGetsNoWorktree(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	mark := filepath.Join(t.TempDir(), "ran")
	write(t, dir, ".gitattributes", "* filter=trap\n")
	commit(t, dir, "a filter for all files")
	run(t, dir, "config", "filter.trap.smudge", "touch '"+mark+"'; cat")
	for _, name := range []string{"HEAD", "config", "objects", "refs"} {
		if err := os.Rename(filepath.Join(dir, ".git", name), filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	made, err := EnsureGuarded(dir, "side")
	if _, ran := os.Stat(mark); ran == nil {
		t.Errorf("git ran a filter that someone in the sandbox names, for a worktree in %q (%v)", made.Path, err)
	}
	if err == nil {
		t.Errorf("it made a worktree in %s", made.Path)
	}
}

// filtered is a project whose config names a program for every file, as a filter on
// checkout and as a merge driver, each of which leaves a file when it runs. The config may
// be the user's own: what such a program runs in turn is the sandbox's to change, and
// .gitattributes, which says for which files it runs, is too.
func filtered(t *testing.T) (dir, base, smudged, merged string) {
	t.Helper()
	dir, _ = project(t)
	marks := t.TempDir()
	smudged, merged = filepath.Join(marks, "smudged"), filepath.Join(marks, "merged")
	write(t, dir, ".gitattributes", "* filter=trap merge=trap\n")
	base = commit(t, dir, "programs for all files")
	run(t, dir, "config", "filter.trap.smudge", "touch '"+smudged+"'; cat")
	run(t, dir, "config", "filter.trap.required", "true")
	run(t, dir, "config", "merge.trap.driver", "touch '"+merged+"'; exit 0")
	return dir, base, smudged, merged
}

func ran(mark string) bool {
	_, err := os.Stat(mark)
	return err == nil
}

// The user's own worktree is checked out through the filters of their config, as ever, and
// one that floe makes for a sandbox through none.
func TestAWorktreeForASandboxIsCheckedOutThroughNoFilter(t *testing.T) {
	t.Parallel()
	dir, _, smudged, _ := filtered(t)
	made, err := EnsureGuarded(dir, "side")
	if err != nil || ran(smudged) {
		t.Fatalf("for a sandbox: %v, and the filter ran: %v", err, ran(smudged))
	}
	if text, err := os.ReadFile(filepath.Join(made.Path, ".gitattributes")); err != nil || len(text) == 0 {
		t.Errorf("the worktree has %q, %v", text, err)
	}
	if _, err := Ensure(dir, "mine"); err != nil || !ran(smudged) {
		t.Errorf("the user's own: %v, and the filter ran: %v", err, ran(smudged))
	}
}

// Asked what a task in a sandbox changed, floe has git merge what it merged without the
// merge drivers of the config, so a file that one was to merge counts as not merged. For a
// task outside git merges as the user set it.
func TestWhatATaskInASandboxMergedIsMergedByNoProgram(t *testing.T) {
	t.Parallel()
	for name, sandbox := range map[string]bool{"outside": false, "in a sandbox": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, base, _, merged := filtered(t)
			run(t, dir, "config", "--unset", "filter.trap.smudge")
			run(t, dir, "config", "--unset", "filter.trap.required")
			run(t, dir, "checkout", "-q", "-b", "one")
			write(t, dir, "README.md", "one\n")
			one := commit(t, dir, "one")
			run(t, dir, "checkout", "-q", "-b", "two", base)
			write(t, dir, "README.md", "two\n")
			two := commit(t, dir, "two")
			g := NewGit(t.TempDir())
			defer g.Close()
			g.Start(domain.TreeRequest{ID: 1, Kind: domain.TreeChanges, Dir: dir, Repo: dir, Commit: base, Merged: []string{one, two}, Sandbox: sandbox})
			got := take(t, g)
			if got.Err != "" {
				t.Fatal(got.Err)
			}
			if ran(merged) == sandbox {
				t.Errorf("the merge driver ran: %v", ran(merged))
			}
			// Both changed the file, so only a merge of the two spares the task that path.
			together := slices.ContainsFunc(got.Merged, func(m domain.TreeMerged) bool { return len(m.Commits) == 2 && slices.Contains(m.Paths, "README.md") })
			if together == sandbox {
				t.Errorf("the file counts as merged by git: %v, in %+v", together, got.Merged)
			}
		})
	}
}

// git fetches an object that a repository misses with the program that its config names.
// floe's git for a sandbox fetches nothing.
func TestGitForASandboxFetchesNothingThatIsMissing(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	fetched := filepath.Join(t.TempDir(), "fetched")
	for _, kv := range [][2]string{
		{"core.repositoryformatversion", "1"}, {"extensions.partialClone", "origin"}, {"remote.origin.url", dir},
		{"remote.origin.promisor", "true"}, {"remote.origin.uploadpack", "touch '" + fetched + "'; false"},
	} {
		run(t, dir, "config", kv[0], kv[1])
	}
	tree := run(t, dir, "rev-parse", "HEAD^{tree}")
	if err := os.Remove(filepath.Join(dir, ".git", "objects", tree[:2], tree[2:])); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureGuarded(dir, "side"); err == nil {
		t.Error("a worktree was made of a commit whose files are missing")
	}
	g := NewGit(t.TempDir())
	defer g.Close()
	g.Start(domain.TreeRequest{ID: 1, Kind: domain.TreeScratch, Dir: dir, Repo: dir, Sandbox: true})
	take(t, g)
	g.Start(domain.TreeRequest{ID: 2, Kind: domain.TreeHead, Dir: dir, Repo: dir, Sandbox: true})
	take(t, g)
	if ran(fetched) {
		t.Error("git went to fetch what was missing, with the program of the repository's config")
	}
}

// Nor does the git that compares a reviewer's checkout in a sandbox with an earlier commit.
func TestAReviewersCheckoutInASandboxFetchesNothingThatIsMissing(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	write(t, dir, "Makefile", "all: more\n")
	commit(t, dir, "more")
	fetched := filepath.Join(t.TempDir(), "fetched")
	for _, kv := range [][2]string{
		{"core.repositoryformatversion", "1"}, {"extensions.partialClone", "origin"}, {"remote.origin.url", dir},
		{"remote.origin.promisor", "true"}, {"remote.origin.uploadpack", "touch '" + fetched + "'; false"},
	} {
		run(t, dir, "config", kv[0], kv[1])
	}
	tree := run(t, dir, "rev-parse", base+"^{tree}")
	if err := os.Remove(filepath.Join(dir, ".git", "objects", tree[:2], tree[2:])); err != nil {
		t.Fatal(err)
	}
	g := NewGit(t.TempDir())
	defer g.Close()
	g.Start(domain.TreeRequest{ID: 1, Kind: domain.TreeScratch, Dir: dir, Repo: dir, Since: base, Sandbox: true})
	if got := take(t, g); got.Err == "" {
		t.Errorf("it told what changed since a commit whose files are missing: %+v", got)
	}
	if ran(fetched) {
		t.Error("git went to fetch what was missing, with the program of the repository's config")
	}
}

// floe tries once whether the git that is installed goes by what keeps it from all that, and
// runs it on no folder of a sandbox if not: an older git takes the settings and ignores them.
func TestAGitThatIsTooOldIsNotRunForASandbox(t *testing.T) {
	t.Parallel()
	if err := tryGit(strict(), noFetch); err != nil {
		t.Fatalf("the git that is installed: %v", err)
	}
	// As a git that knows neither would do.
	if err := tryGit(guard, noFetch); err == nil || !strings.Contains(err.Error(), "safe.bareRepository") || !strings.Contains(err.Error(), "Install git") {
		t.Errorf("without the setting for bare repositories: %v", err)
	}
	if err := tryGit(strict(), "GIT_UNKNOWN=1"); err == nil || !strings.Contains(err.Error(), "GIT_NO_LAZY_FETCH") {
		t.Errorf("without the variable against fetching: %v", err)
	}
}

// Not parallel: it has floe find the git that is installed too old, which holds for all
// that runs meanwhile.
func TestWithAGitThatIsTooOldNoneIsRunForASandbox(t *testing.T) {
	dir, _, smudged, _ := filtered(t)
	was := fit
	fit = func() error { return errors.New("git is too old: install a later one") }
	defer func() { fit = was }()
	if _, err := EnsureGuarded(dir, "side"); err == nil || !strings.Contains(err.Error(), "too old") {
		t.Errorf("a worktree for a sandbox: %v", err)
	}
	g := NewGit(t.TempDir())
	defer g.Close()
	for i, kind := range []domain.TreeRequestKind{domain.TreeHead, domain.TreeScratch, domain.TreeMake} {
		g.Start(domain.TreeRequest{ID: domain.CheckID(i + 1), Kind: kind, Dir: dir, Repo: dir, Branch: "other", Sandbox: true})
		if got := take(t, g); !strings.Contains(got.Err, "too old") {
			t.Errorf("asked %v for a sandbox, git said %+v", kind, got)
		}
	}
	if ran(smudged) {
		t.Error("the filter ran")
	}
	// Outside a sandbox that git is as good as any.
	g.Start(domain.TreeRequest{ID: 9, Kind: domain.TreeHead, Dir: dir, Repo: dir})
	if got := take(t, g); got.Err != "" || got.Head == "" {
		t.Errorf("outside a sandbox: %+v", got)
	}
}
