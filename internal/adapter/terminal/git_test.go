package terminal

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTheNameOfADirectory(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(root, "me")
	notes := filepath.Join(home, "notes")
	if err := os.MkdirAll(notes, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(home, link); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", link)
	for dir, want := range map[string]string{
		notes:                       "notes",
		home:                        "~",
		link:                        "~",
		"/":                         "/",
		filepath.Join(root, "gone"): "gone",
		"":                          "",
	} {
		if got := dirName(dir); got != want {
			t.Errorf("dirName(%q) = %q, want %q", dir, got, want)
		}
	}
}

func TestTheBranchADirectoryIsOn(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	repo := filepath.Join(root, "repo")
	write(t, filepath.Join(repo, ".git", "HEAD"), "ref: refs/heads/feature/login\n")
	if err := os.MkdirAll(filepath.Join(repo, "internal", "auth"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A worktree beside the repository, as floe agent start --worktree
	// makes them.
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
				got, ok = branchIn(head, false)
			}
			if got != c.want || ok != c.ok {
				t.Errorf("branch = %q, %v; want %q, %v", got, ok, c.want, c.ok)
			}
		})
	}
}

func TestWhatIsNoFileOfGitsIsLeftAlone(t *testing.T) {
	t.Parallel()
	pipe := filepath.Join(t.TempDir(), "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Fatal(err)
	}
	// Somebody has this one open and writes nothing.
	held := filepath.Join(t.TempDir(), "held")
	if err := syscall.Mkfifo(held, 0o600); err != nil {
		t.Fatal(err)
	}
	writer, err := os.OpenFile(held, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	for _, path := range []string{pipe, held, "/dev/zero", t.TempDir()} {
		done := make(chan bool, 1)
		go func() {
			_, ok := branchIn(path, false)
			done <- ok
		}()
		select {
		case ok := <-done:
			if ok {
				t.Errorf("%s names a branch", path)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("reading %s does not end", path)
		}
	}
}

// What is in a sandbox can write a .git file in its folder that leads to another
// repository of the user's. The window shows the branch of the repository that is held for
// its folder, and never the one that such a file leads to.
func TestAWindowInASandboxShowsNoBranchOfAnotherRepository(t *testing.T) {
	t.Parallel()
	other, held, work := t.TempDir(), t.TempDir(), t.TempDir()
	for file, text := range map[string]string{
		filepath.Join(other, "HEAD"): "ref: refs/heads/secret-plan\n",
		filepath.Join(held, "HEAD"):  "ref: refs/heads/main\n",
		filepath.Join(work, ".git"):  "gitdir: " + other + "\n",
	} {
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	at := func(boxed bool, answer func(string) (string, bool)) string {
		woken := make(chan struct{}, 1)
		p := &pane{name: "sh", held: answer}
		l := newPaneLook(p, func() { woken <- struct{}{} })
		l.findDir = func(int) (string, bool) { return work, true }
		seen := paneSnapshot{startDir: work, boxed: boxed}
		branch, _ := l.place(p, seen, 1)
		// The watcher is also woken for where the agent works, which is asked beside it.
		for l.holding != nil {
			select {
			case <-woken:
			case <-time.After(5 * time.Second):
				t.Fatal("the watcher is not told of the answer")
			}
			branch, _ = l.place(p, seen, 1)
		}
		return branch
	}
	if got := at(false, nil); got != "secret-plan" {
		t.Fatalf("outside a sandbox the window shows %q, so this shows little", got)
	}
	for name, c := range map[string]struct {
		answer func(string) (string, bool)
		want   string
	}{
		"nothing is held":        {func(string) (string, bool) { return "", false }, ""},
		"nobody to ask":          {nil, ""},
		"a repository is held":   {func(string) (string, bool) { return filepath.Join(held, "HEAD"), true }, "main"},
		"its HEAD became a link": {func(string) (string, bool) { return linkTo(t, filepath.Join(other, "HEAD")), true }, ""},
	} {
		if got := at(true, c.answer); got != c.want {
			t.Errorf("%s: the window shows the branch %q, want %q", name, got, c.want)
		}
	}
}

func linkTo(t *testing.T, file string) string {
	t.Helper()
	link := filepath.Join(t.TempDir(), "HEAD")
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	return link
}
