package worktree

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// entries are the names of what a folder has, or none if it is not there.
func entries(t *testing.T, dir string) []string {
	t.Helper()
	found, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var names []string
	for _, e := range found {
		names = append(names, e.Name())
	}
	return names
}

func TestAScratchCheckoutHasTheCommitAndCannotChangeTheWork(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	run(t, dir, "checkout", "-q", "-b", "csv-api")
	write(t, dir, "api/export.go", "package api // csv\n")
	write(t, dir, "docs/new.md", "new\n")
	head := commit(t, dir, "the work")
	write(t, dir, "build/out", "ignored\n")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	g := NewGit(root, plainly)
	defer g.Close()

	g.Start(domain.TreeRequest{ID: 7, Kind: domain.TreeScratch, Dir: dir, Since: base})
	got := take(t, g)
	if got.Err != "" || got.Head != head || got.Branch != "refs/heads/csv-api" || len(got.Paths) != 0 || !slices.Equal(got.Changed, []string{"api/export.go", "docs/new.md"}) {
		t.Fatalf("got %+v", got)
	}
	scratch := got.Scratch
	if filepath.Dir(filepath.Dir(scratch)) != root || strings.HasPrefix(scratch, dir) {
		t.Fatalf("it is in %s", scratch)
	}
	if text, err := os.ReadFile(filepath.Join(scratch, "api", "export.go")); err != nil || string(text) != "package api // csv\n" {
		t.Errorf("it has %q, %v", text, err)
	}
	if _, err := os.Stat(filepath.Join(scratch, "build")); err == nil {
		t.Error("it has what git ignores")
	}
	// Git shows there what changed, and knows nothing of the other's branches.
	if names := run(t, scratch, "diff", "--name-only", base, "HEAD"); names != "api/export.go\ndocs/new.md" {
		t.Errorf("git diff says %q", names)
	}
	if out := run(t, scratch, "status", "--porcelain"); out != "" {
		t.Errorf("it is not clean: %q", out)
	}
	if out := run(t, scratch, "for-each-ref"); out != "" {
		t.Errorf("it has the refs %q", out)
	}
	// Whoever works there, and even commits, changes nothing of the work.
	write(t, scratch, "api/export.go", "package api // spoiled\n")
	commit(t, scratch, "by the reviewer")
	run(t, scratch, "branch", "-f", "csv-api")
	if now := strings.TrimSpace(run(t, dir, "rev-parse", "csv-api")); now != head {
		t.Errorf("the branch moved to %s", now)
	}
	if out := run(t, dir, "status", "--porcelain"); out != "" {
		t.Errorf("the worktree changed: %q", out)
	}
	if out := run(t, dir, "worktree", "list"); strings.Contains(out, "\n") {
		t.Errorf("git lists it as a worktree:\n%s", out)
	}

	// The command of a finding gets one of the commit that nobody wrote to.
	g.Start(domain.TreeRequest{ID: 8, Kind: domain.TreeScratch, Dir: dir, Commit: head})
	proof := take(t, g)
	if proof.Err != "" || proof.Head != head || proof.Scratch == scratch || len(proof.Changed) != 0 {
		t.Fatalf("got %+v", proof)
	}
	if text, _ := os.ReadFile(filepath.Join(proof.Scratch, "api", "export.go")); string(text) != "package api // csv\n" {
		t.Errorf("it has %q", text)
	}

	// Only what floe made is removed.
	for id, other := range []string{dir, filepath.Dir(scratch), root, filepath.Join(scratch, "api"), ""} {
		g.Start(domain.TreeRequest{ID: domain.CheckID(20 + id), Kind: domain.TreeDiscard, Dir: other})
		if got := take(t, g); !strings.Contains(got.Err, "is no checkout that floe made") {
			t.Errorf("asked to remove %q: %+v", other, got)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "Makefile")); err != nil {
		t.Fatal(err)
	}
	// Go's modules are written so that they cannot be removed as they are.
	if err := os.Chmod(filepath.Join(scratch, "api"), 0o500); err != nil {
		t.Fatal(err)
	}
	for id, made := range []string{scratch, proof.Scratch} {
		g.Start(domain.TreeRequest{ID: domain.CheckID(30 + id), Kind: domain.TreeDiscard, Dir: made})
		if got := take(t, g); got.Err != "" {
			t.Errorf("removing %s: %+v", made, got)
		}
	}
	if left := entries(t, filepath.Dir(scratch)); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
	// And all of it once floe ends.
	g.Start(domain.TreeRequest{ID: 9, Kind: domain.TreeScratch, Dir: dir, Commit: head})
	take(t, g)
	g.Close()
	if left := entries(t, root); len(left) != 0 {
		t.Errorf("left behind after the end: %v", left)
	}
}

func TestAScratchCheckoutIsOfTheCommitWhateverElseIsInTheWorktree(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	root := t.TempDir()
	g := NewGit(root, plainly)
	defer g.Close()
	// floe is told what is in no commit, apart from what differs from where the work began.
	write(t, dir, "docs/new.md", "new\n")
	head := commit(t, dir, "the docs")
	write(t, dir, "api/export.go", "package api // not committed\n")
	write(t, dir, "coverage.out", "mode: set\n")
	for id, r := range []domain.TreeRequest{{Kind: domain.TreeChanges, Commit: base, Uncommitted: true}, {Kind: domain.TreeHead, Uncommitted: true}, {Kind: domain.TreeChanges, Commit: base}} {
		r.ID, r.Dir = domain.CheckID(50+id), dir
		got := started(t, g, r)
		want := []string{"api/export.go", "coverage.out"}
		if id == 2 {
			want = nil
		}
		if got.Err != "" || !slices.Equal(got.Uncommitted, want) || (id != 1) != slices.Contains(got.Paths, "docs/new.md") {
			t.Errorf("%+v: got %+v", r, got)
		}
	}
	// The checkout has what is committed, and none of the rest.
	got := started(t, g, domain.TreeRequest{ID: 1, Kind: domain.TreeScratch, Dir: dir, Since: base})
	if got.Err != "" || got.Scratch == "" || got.Head != head || got.Branch != "refs/heads/main" || !slices.Equal(got.Paths, []string{"api/export.go", "coverage.out"}) || !slices.Equal(got.Changed, []string{"docs/new.md"}) {
		t.Fatalf("got %+v", got)
	}
	if text, _ := os.ReadFile(filepath.Join(got.Scratch, "api", "export.go")); string(text) != "package api\n" {
		t.Errorf("it has %q", text)
	}
	if _, err := os.Stat(filepath.Join(got.Scratch, "coverage.out")); err == nil {
		t.Error("it has what is in no commit")
	}
	started(t, g, domain.TreeRequest{ID: 2, Kind: domain.TreeDiscard, Dir: got.Scratch})
	// None is made of what is no commit, or where there is no repository.
	for id, r := range []domain.TreeRequest{
		{Kind: domain.TreeScratch, Dir: dir, Commit: "HEAD"},
		{Kind: domain.TreeScratch, Dir: dir, Commit: "--upload-pack=x"},
		{Kind: domain.TreeScratch, Dir: dir, Commit: strings.Repeat("0", 40)},
		{Kind: domain.TreeScratch, Dir: dir, Commit: base, Since: "main"},
		{Kind: domain.TreeScratch, Dir: t.TempDir(), Commit: base},
	} {
		r.ID = domain.CheckID(10 + id)
		if got := started(t, g, r); got.Err == "" || got.Scratch != "" {
			t.Errorf("%+v: got %+v", r, got)
		}
	}
	for _, run := range entries(t, root) {
		if left := entries(t, filepath.Join(root, run)); len(left) != 0 {
			t.Errorf("left behind after mistakes: %v", left)
		}
	}
}

// started has git answer one request.
func started(t *testing.T, g *Git, r domain.TreeRequest) domain.TreeResult {
	t.Helper()
	g.Start(r)
	return take(t, g)
}

func TestWhatAnEarlierRunLeftIsRemoved(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "old-1/3/api/export.go", "package api\n")
	write(t, root, "old-2/9/.git/HEAD", "ref: refs/heads/main\n")
	if err := os.Chmod(filepath.Join(root, "old-1", "3", "api"), 0o500); err != nil {
		t.Fatal(err)
	}
	s := newScratches(root)
	if err := os.MkdirAll(filepath.Join(s.run, "1"), 0o700); err != nil {
		t.Fatal(err)
	}
	s.sweep()
	if left := entries(t, root); !slices.Equal(left, []string{filepath.Base(s.run)}) {
		t.Errorf("left: %v", left)
	}
	if left := entries(t, s.run); !slices.Equal(left, []string{"1"}) {
		t.Errorf("its own: %v", left)
	}
	// Without a folder of its own floe makes none, and removes nothing.
	none := newScratches("")
	none.sweep()
	if got := none.scratch(t.Context(), domain.TreeRequest{ID: 1, Dir: root}); got.Err == "" {
		t.Errorf("got %+v", got)
	}
	if got := none.discard(domain.TreeRequest{ID: 1, Dir: filepath.Join(s.run, "1")}); got.Err == "" {
		t.Errorf("got %+v", got)
	}
}

func TestAnInterruptedCheckoutIsMadeAgain(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	g := NewGit(t.TempDir(), plainly)
	defer g.Close()
	for range 5 {
		g.Start(domain.TreeRequest{ID: 7, Kind: domain.TreeScratch, Dir: dir})
		g.Interrupt()
		if told := g.TakeEnded(); len(told) != 0 {
			t.Fatalf("it told of %+v", told)
		}
	}
	g.Start(domain.TreeRequest{ID: 7, Kind: domain.TreeScratch, Dir: dir})
	got := take(t, g)
	if got.Err != "" || got.Head != base {
		t.Fatalf("got %+v", got)
	}
	if out := run(t, got.Scratch, "status", "--porcelain"); out != "" {
		t.Errorf("it is not clean: %q", out)
	}
}

// For a task in a sandbox the checkout is a worktree of its repository, which a program in
// that sandbox can read, at no branch. Making and removing it runs no hook of the repository.
func TestAScratchCheckoutForASandboxIsAWorktreeOfItsRepository(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	run(t, dir, "checkout", "-q", "-b", "csv-api")
	write(t, dir, "api/export.go", "package api // csv\n")
	head := commit(t, dir, "the work")
	run(t, dir, "config", "core.hooksPath", hooked(t))
	g := NewGit(t.TempDir(), plainly)
	defer g.Close()

	g.Start(domain.TreeRequest{ID: 7, Kind: domain.TreeScratch, Dir: dir, Since: base, Sandbox: true})
	got := take(t, g)
	if got.Err != "" || got.Head != head || !slices.Equal(got.Changed, []string{"api/export.go"}) {
		t.Fatalf("got %+v", got)
	}
	scratch := got.Scratch
	if common := run(t, scratch, "rev-parse", "--path-format=absolute", "--git-common-dir"); common != filepath.Join(dir, ".git") {
		t.Errorf("it is a checkout of %s", common)
	}
	if at, branch := run(t, scratch, "rev-parse", "HEAD"), run(t, scratch, "rev-parse", "--abbrev-ref", "HEAD"); at != head || branch != "HEAD" {
		t.Errorf("it is at %s, on %s", at, branch)
	}
	if left := entries(t, scratch); slices.Contains(left, "1") || slices.Contains(left, "0") {
		t.Errorf("making it ran a hook of the repository: %q", left)
	}
	g.Start(domain.TreeRequest{ID: 8, Kind: domain.TreeDiscard, Dir: scratch})
	if got := take(t, g); got.Err != "" {
		t.Fatalf("got %+v", got)
	}
	if _, err := os.Stat(scratch); err == nil {
		t.Error("the checkout is still there")
	}
	if list := run(t, dir, "worktree", "list"); strings.Contains(list, scratch) {
		t.Errorf("git still knows of it:\n%s", list)
	}
}

// floe makes the worktree of a task in a sandbox itself, and removes it again with its
// branch if the job does not begin.
func TestFloeMakesAndRemovesTheWorktreeOfATask(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	g := NewGit(t.TempDir(), plainly)
	defer g.Close()
	g.Start(domain.TreeRequest{ID: 1, Kind: domain.TreeMake, Dir: dir, Branch: "side"})
	made := take(t, g)
	if made.Err != "" || made.Made != Dir(dir, "side") || !made.Created || !made.NewBranch {
		t.Fatalf("got %+v", made)
	}
	if branch := run(t, made.Made, "rev-parse", "--abbrev-ref", "HEAD"); branch != "side" {
		t.Errorf("it is on %s", branch)
	}
	g.Start(domain.TreeRequest{ID: 2, Kind: domain.TreeMake, Dir: dir, Branch: "side"})
	if again := take(t, g); again.Err != "" || again.Made != made.Made || again.Created || again.NewBranch {
		t.Errorf("asked for again: %+v", again)
	}
	g.Start(domain.TreeRequest{ID: 3, Kind: domain.TreeUnmake, Dir: dir, Branch: "side", Made: made.Made, NewBranch: true})
	if got := take(t, g); got.Err != "" {
		t.Fatalf("got %+v", got)
	}
	if _, err := os.Stat(made.Made); err == nil {
		t.Error("the worktree is still there")
	}
	if branches := run(t, dir, "branch", "--list", "side"); branches != "" {
		t.Errorf("its branch is still there: %q", branches)
	}
}

// A commit that moves a repository inside to another commit changed it, and the reviewer is
// told so, though git is kept from looking into such repositories.
func TestAReviewerIsToldOfARepositoryInsideThatACommitMoved(t *testing.T) {
	t.Parallel()
	dir, _ := project(t)
	at := run(t, dir, "rev-parse", "HEAD")
	// An empty folder is a repository inside that is not checked out, which git add leaves be.
	if err := os.Mkdir(filepath.Join(dir, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	run(t, dir, "update-index", "--add", "--cacheinfo", "160000,"+at+",lib")
	base := commit(t, dir, "a library")
	write(t, dir, "api/export.go", "package api // csv\n")
	run(t, dir, "add", "api")
	run(t, dir, "update-index", "--cacheinfo", "160000,"+base+",lib")
	commit(t, dir, "the work")
	for name, sandbox := range map[string]bool{"outside": false, "for a sandbox": true} {
		g := NewGit(t.TempDir(), plainly)
		g.Start(domain.TreeRequest{ID: 7, Kind: domain.TreeScratch, Dir: dir, Since: base, Sandbox: sandbox})
		if got := take(t, g); got.Err != "" || !slices.Equal(got.Changed, []string{"api/export.go", "lib"}) {
			t.Errorf("%s: got %+v", name, got)
		}
		g.Close()
	}
}

// The reviewer of a task in a sandbox that stays for the next round gets that round's
// checkout in the folder that it is in, as its sandbox reaches no other. The folder itself
// stays, and floe runs no git in what the reviewer left there.
func TestACheckoutForASandboxIsMadeAnewWhereItIs(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	write(t, dir, "out.txt", "bug\n")
	first := commit(t, dir, "the work")
	g := NewGit(t.TempDir(), plainly)
	defer g.Close()
	g.Start(domain.TreeRequest{ID: 7, Kind: domain.TreeScratch, Dir: dir, Since: base, Sandbox: true})
	scratch := take(t, g).Scratch
	before, err := os.Stat(scratch)
	if err != nil {
		t.Fatal(err)
	}
	// What the reviewer left: a file of its own, and a repository in place of the checkout's.
	write(t, scratch, "notes.txt", "mine\n")
	if err := os.Remove(filepath.Join(scratch, ".git")); err != nil {
		t.Fatal(err)
	}
	run(t, scratch, "init", "-q")
	run(t, scratch, "config", "core.hooksPath", hooked(t))
	write(t, dir, "out.txt", "good\n")
	second := commit(t, dir, "the fix")

	g.Start(domain.TreeRequest{ID: 8, Kind: domain.TreeScratch, Dir: dir, Since: base, Sandbox: true, Into: scratch})
	got := take(t, g)
	if got.Err != "" || got.Scratch != scratch || got.Head != second || got.Head == first {
		t.Fatalf("got %+v", got)
	}
	after, err := os.Stat(scratch)
	if err != nil || !os.SameFile(before, after) {
		t.Errorf("the folder is another than before: %v", err)
	}
	if text, _ := os.ReadFile(filepath.Join(scratch, "out.txt")); string(text) != "good\n" {
		t.Errorf("it has %q", text)
	}
	if left := entries(t, scratch); slices.Contains(left, "notes.txt") || slices.Contains(left, "1") {
		t.Errorf("it has what the reviewer left, or a hook of its repository ran: %q", left)
	}
	if common := run(t, scratch, "rev-parse", "--path-format=absolute", "--git-common-dir"); common != filepath.Join(dir, ".git") {
		t.Errorf("it is a checkout of %s", common)
	}
	// Only a checkout that floe made for a sandbox, in this run, is made anew.
	other := t.TempDir()
	write(t, other, "keep.txt", "mine\n")
	g.Start(domain.TreeRequest{ID: 9, Kind: domain.TreeScratch, Dir: dir, Since: base, Sandbox: true, Into: other})
	if got := take(t, g); got.Err == "" || got.Scratch != "" {
		t.Errorf("into a folder that is not floe's: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(other, "keep.txt")); err != nil {
		t.Errorf("what was in that folder is gone: %v", err)
	}
}

// Checkouts are named by their real path, also when floe's folder for them is reached by a
// link and is not there yet: a sandbox goes by the real one, and a check is run in it only
// in a folder that is named as its project is.
func TestCheckoutsAreNamedWithoutLinks(t *testing.T) {
	t.Parallel()
	dir, base := project(t)
	real, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(real, "link")
	if err := os.Symlink(filepath.Join(real, "state"), link); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(real, "state"), 0o700); err != nil {
		t.Fatal(err)
	}
	g := NewGit(filepath.Join(link, "floe", "reviews"), plainly)
	defer g.Close()
	g.Start(domain.TreeRequest{ID: 7, Kind: domain.TreeScratch, Dir: dir, Since: base})
	got := take(t, g)
	if got.Err != "" || !strings.HasPrefix(got.Scratch, filepath.Join(real, "state", "floe", "reviews")+string(filepath.Separator)) {
		t.Errorf("got %+v", got)
	}
}
