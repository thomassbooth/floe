package worktree

import (
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// programNames are names for a filter and a merge driver: those that are easily read wrongly
// by whoever passes a setting on, and random ones of the signs that mean something to git's
// config, its command line and its attributes. A name with a line break is none that a
// config can hold, and one with a blank none that an attribute can ask for: they are here to
// show that nothing runs then either.
func programNames(n int) []string {
	names := []string{"trap", "a=b", "=", "a.b", ".smudge", "x.smudge=", "a.smudge=true", `a"b`, `a\b`, "a b", "a\nb", "TRAP", "é🙂", "-c", "a#b", "a;b", "[x]"}
	signs := []rune("ab=.\"\\ -*[]#;:/%\t\né")
	r := rand.New(rand.NewPCG(1, 2))
	for len(names) < n {
		var b strings.Builder
		for range 1 + r.IntN(6) {
			b.WriteRune(signs[r.IntN(len(signs))])
		}
		names = append(names, b.String())
	}
	return names
}

// programs is the text of a config that names a program for a filter and for a merge driver,
// each of which leaves a file when it runs.
func programs(name, mark string) string {
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name)
	return fmt.Sprintf("[filter \"%s\"]\n\tsmudge = touch '%s'; cat\n[merge \"%s\"]\n\tdriver = touch '%s'; exit 0\n", quoted, mark, quoted, mark)
}

// configSources are the places that a setting can come from, each with how the text gets there.
// tree is a worktree of the repository in dir.
var configSources = map[string]func(t *testing.T, dir, tree, text string){
	"the repository's config": func(t *testing.T, dir, tree, text string) {
		appendTo(t, filepath.Join(dir, ".git", "config"), text)
	},
	"a file that it includes": func(t *testing.T, dir, tree, text string) {
		write(t, dir, ".git/more", text)
		appendTo(t, filepath.Join(dir, ".git", "config"), "[include]\n\tpath = more\n")
	},
	"a file that it includes in worktrees": func(t *testing.T, dir, tree, text string) {
		write(t, dir, ".git/more", text)
		appendTo(t, filepath.Join(dir, ".git", "config"), "[includeIf \"gitdir:**/worktrees/**\"]\n\tpath = more\n")
	},
	"a file that it includes on a branch": func(t *testing.T, dir, tree, text string) {
		write(t, dir, ".git/more", text)
		appendTo(t, filepath.Join(dir, ".git", "config"), "[includeIf \"onbranch:side*\"]\n\tpath = more\n")
	},
	"the config of one worktree": func(t *testing.T, dir, tree, text string) {
		write(t, dir, ".git/worktrees/"+filepath.Base(tree)+"/config.worktree", text)
	},
}

// gitOps are what floe has git do for a sandbox that reads the contents of files, each with
// the same done as the user's own git does it, which is what shows that a case could fail.
var gitOps = map[string]func(t *testing.T, s conflictTrial) (guarded error, control func()){
	"a worktree": func(t *testing.T, s conflictTrial) (error, func()) {
		made, err := EnsureGuarded(plainly, s.dir, "side")
		if err == nil {
			err = holds(made.Path)
		}
		return err, func() { _, _ = Ensure(s.dir, "side2") }
	},
	"a reviewer's checkout": func(t *testing.T, s conflictTrial) (error, func()) {
		g := NewGit(t.TempDir(), plainly)
		t.Cleanup(g.Close)
		g.Start(domain.TreeRequest{ID: 1, Kind: domain.TreeScratch, Dir: s.tree, Repo: s.dir, Since: s.base, Sandbox: true})
		got := take(t, g)
		var err error
		if got.Err != "" {
			err = fmt.Errorf("%s", got.Err)
		} else if err = holds(got.Scratch); err == nil && len(got.Changed) != 1 {
			err = fmt.Errorf("it changed %q since the first commit", got.Changed)
		}
		return err, func() {
			_ = exec.Command("git", "-C", s.tree, "worktree", "add", "--quiet", "--detach", filepath.Join(filepath.Dir(s.dir), "theirs")).Run()
		}
	},
	"a merge": func(t *testing.T, s conflictTrial) (error, func()) {
		g := NewGit(t.TempDir(), plainly)
		t.Cleanup(g.Close)
		ask := domain.TreeRequest{ID: 1, Kind: domain.TreeChanges, Dir: s.tree, Repo: s.dir, Commit: s.base, Merged: []string{s.one, s.two}, Sandbox: true}
		g.Start(ask)
		got := take(t, g)
		var err error
		if got.Err != "" {
			err = fmt.Errorf("%s", got.Err)
		}
		return err, func() {
			ask.ID, ask.Sandbox = 2, false
			g.Start(ask)
			take(t, g)
		}
	},
}

// holds says what is missing of a checkout of the trial's repository.
func holds(dir string) error {
	for _, name := range []string{"Makefile", "README.md", ".git"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			return err
		}
	}
	return nil
}

// conflictTrial is a repository whose every file asks for a filter and a merge driver of one
// name, with two branches that changed the same file and a worktree at the second.
type conflictTrial struct {
	dir, tree, base, one, two string
}

func newConflictTrial(t *testing.T, name string) conflictTrial {
	t.Helper()
	s := conflictTrial{}
	s.dir, _ = project(t)
	s.tree = filepath.Join(filepath.Dir(s.dir), "wt")
	write(t, s.dir, ".gitattributes", "* filter="+name+" merge="+name+"\n")
	write(t, s.dir, "README.md", "first\n")
	s.base = commit(t, s.dir, "programs for all files")
	run(t, s.dir, "checkout", "-q", "-b", "one")
	write(t, s.dir, "README.md", "one\n")
	s.one = commit(t, s.dir, "one")
	run(t, s.dir, "checkout", "-q", "-b", "two", s.base)
	write(t, s.dir, "README.md", "two\n")
	s.two = commit(t, s.dir, "two")
	run(t, s.dir, "checkout", "-q", "main")
	run(t, s.dir, "worktree", "add", "-q", s.tree, "two")
	run(t, s.dir, "config", "extensions.worktreeConfig", "true")
	return s
}

// No git that floe runs for a sandbox starts a program that a config names for a file,
// whatever the name is and wherever the config has it from.
func TestPropertyNoProgramOfAnyConfigRunsForASandbox(t *testing.T) {
	t.Parallel()
	type tried struct{ source, op, name string }
	var mu sync.Mutex
	could := make(map[tried]bool)
	names := programNames(40)
	t.Run("cases", func(t *testing.T) {
		for source, place := range configSources {
			for op, do := range gitOps {
				// Every name where most can go wrong, and a few for the rest.
				some := names[:3]
				if source == "the repository's config" && op == "a worktree" {
					some = names
				}
				for _, name := range some {
					t.Run(fmt.Sprintf("%s, %s, %q", source, op, name), func(t *testing.T) {
						t.Parallel()
						s := newConflictTrial(t, name)
						mark := filepath.Join(t.TempDir(), "ran")
						place(t, s.dir, s.tree, programs(name, mark))
						err, control := do(t, s)
						if ran(mark) {
							t.Fatalf("the program ran outside (%v)", err)
						}
						if err != nil && !strings.Contains(name, "\n") {
							t.Errorf("floe's git failed: %v", err)
						}
						control()
						mu.Lock()
						could[tried{source, op, name}] = ran(mark)
						mu.Unlock()
					})
				}
			}
		}
	})
	// The same has to run the program as the user's own git does it, or nothing was shown.
	bySource, byName := make(map[string]int), 0
	for c, did := range could {
		if did {
			bySource[c.source]++
			if c.source == "the repository's config" && c.op == "a worktree" {
				byName++
			}
		}
	}
	for source := range configSources {
		if bySource[source] == 0 {
			t.Errorf("no program from %s ran for the user's own git either", source)
		}
	}
	if byName < len(names)/3 {
		t.Errorf("only %d of %d names ran a program for the user's own git", byName, len(names))
	}
	for _, op := range []string{"a worktree", "a reviewer's checkout", "a merge"} {
		if !could[tried{"the repository's config", op, "a=b"}] {
			t.Errorf("%s ran no program for the user's own git", op)
		}
	}
}

// The user's own config can name a filter too, such as that of Git LFS, and what such a
// program runs in turn can be a script of the project, which the sandbox can change.
// Not parallel: it sets the home folder.
func TestNoProgramOfTheUsersOwnConfigRunsForASandbox(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "none"))
	// The tests' own git reads no config of the user's but this one. floe's finds it by the home.
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(home, ".gitconfig"))
	s := newConflictTrial(t, "own")
	mark := filepath.Join(t.TempDir(), "ran")
	write(t, s.dir, "tool.sh", "touch '"+mark+"'\ncat\n")
	text := "[filter \"own\"]\n\tsmudge = sh '" + filepath.Join(s.dir, "tool.sh") + "'\n[merge \"own\"]\n\tdriver = sh '" + filepath.Join(s.dir, "tool.sh") + "' </dev/null\n"
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	for op, do := range gitOps {
		err, control := do(t, s)
		if err != nil || ran(mark) {
			t.Errorf("%s: %v, and the script of the project ran: %v", op, err, ran(mark))
		}
		if control(); !ran(mark) {
			t.Errorf("%s ran no program for the user's own git, so this shows nothing", op)
		}
		if err := os.Remove(mark); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

// A reviewer's checkout for a sandbox is a worktree with all its files and nothing to commit,
// also when it is made anew in its folder, and no filter ran for it.
func TestAReviewersCheckoutForASandboxIsWrittenByNoFilter(t *testing.T) {
	t.Parallel()
	s := newConflictTrial(t, "a=b")
	mark := filepath.Join(t.TempDir(), "ran")
	configSources["a file that it includes in worktrees"](t, s.dir, s.tree, programs("a=b", mark))
	write(t, s.tree, "link-target", "x\n")
	if err := os.Symlink("link-target", filepath.Join(s.tree, "link")); err != nil {
		t.Fatal(err)
	}
	tip := commit(t, s.tree, "a link")
	g := NewGit(t.TempDir(), plainly)
	defer g.Close()
	g.Start(domain.TreeRequest{ID: 1, Kind: domain.TreeScratch, Dir: s.tree, Repo: s.dir, Since: s.base, Sandbox: true})
	first := take(t, g)
	g.Start(domain.TreeRequest{ID: 2, Kind: domain.TreeScratch, Dir: s.tree, Repo: s.dir, Commit: s.two, Since: s.base, Into: first.Scratch, Sandbox: true})
	again := take(t, g)
	if first.Err != "" || again.Err != "" || again.Scratch != first.Scratch || first.Head != tip {
		t.Fatalf("first %+v, then %+v", first, again)
	}
	if ran(mark) {
		t.Error("the filter ran outside")
	}
	if to, err := os.Readlink(filepath.Join(first.Scratch, "link")); err == nil || to != "" {
		t.Errorf("made anew at the commit before, it still has the link to %q (%v)", to, err)
	}
	if text, err := os.ReadFile(filepath.Join(again.Scratch, "README.md")); err != nil || string(text) != "two\n" {
		t.Errorf("README.md is %q, %v", text, err)
	}
	// Its own git finds the index that floe had it make, and nothing to commit.
	if out, err := plainGit(t.Context(), again.Scratch, "-c", "filter.a=b.smudge=", "status", "--porcelain"); err != nil || out != "" {
		t.Errorf("git status there says %q, %v", out, err)
	}
	if head, err := plainGit(t.Context(), again.Scratch, "rev-parse", "HEAD"); err != nil || strings.TrimSpace(head) != s.two {
		t.Errorf("it is at %q, %v", head, err)
	}
}

// git looks for changes before it removes a worktree, through the filters of the config.
// floe looks itself when it undoes one that it made for a sandbox, and leaves one with work
// in it that is not committed.
func TestAWorktreeForASandboxIsUndoneThroughNoFilter(t *testing.T) {
	t.Parallel()
	s := newConflictTrial(t, "a=b")
	mark := filepath.Join(t.TempDir(), "ran")
	appendTo(t, filepath.Join(s.dir, ".git", "config"), "[filter \"a=b\"]\n\tclean = touch '"+mark+"'; cat\n")
	made, err := EnsureGuarded(plainly, s.dir, "side")
	if err != nil || !made.Created || !made.NewBranch {
		t.Fatalf("made %+v, %v", made, err)
	}
	write(t, made.Path, "notes.txt", "not committed\n")
	if err := UndoGuarded(plainly, s.dir, "side", made); err == nil || !strings.Contains(err.Error(), "not committed") {
		t.Errorf("with work that is not committed: %v", err)
	}
	if err := holds(made.Path); err != nil {
		t.Fatalf("the worktree went with that work in it: %v", err)
	}
	if err := os.Remove(filepath.Join(made.Path, "notes.txt")); err != nil {
		t.Fatal(err)
	}
	if err := UndoGuarded(plainly, s.dir, "side", made); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(made.Path); err == nil {
		t.Error("the worktree is still there")
	}
	if list := run(t, s.dir, "worktree", "list"); strings.Contains(list, "side") {
		t.Errorf("git still lists it: %s", list)
	}
	if ran(mark) {
		t.Error("the filter ran outside")
	}
	// As the user's own git does it, which is what shows that it could.
	theirs, err := Ensure(s.dir, "side")
	if err != nil {
		t.Fatal(err)
	}
	write(t, theirs.Path, "README.md", "first\n")
	_ = Undo(s.dir, "side", theirs)
	if !ran(mark) {
		t.Error("the user's own git ran no filter to remove a worktree, so this shows nothing")
	}
}
