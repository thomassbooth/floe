package sandbox

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// repository makes a git repository with a commit and a worktree of it, both under the
// trial's home, and has the server's own environment name that home as fsb goes by it.
func (tr *trial) repository(t *testing.T) (work, tree string) {
	t.Helper()
	work, tree = tr.folder(t, "work"), filepath.Join(tr.home, "tree")
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "--allow-empty", "-m", "x"}, {"worktree", "add", "-q", tree}} {
		if out, err := exec.Command("git", append([]string{"-C", work}, args...)...).CombinedOutput(); err != nil {
			t.Skipf("no git to make a project with: %s", out)
		}
	}
	t.Setenv("HOME", tr.home)
	return work, tree
}

// A check runs through fsb from the root of its project, and a folder that was swapped for
// a link is not followed to the project that the link leads to, where it could write.
func TestACheckRunsInTheSandboxOfItsOwnProject(t *testing.T) {
	tr := newTrial(t, realFsb(t))
	work, _ := tr.repository(t)
	other := tr.folder(t, "other")
	sub := filepath.Join(work, "sub")
	args, start, err := tr.Check("make test", sub)
	want := []string{tr.program, "--", "/bin/sh", "-c", `cd -- "$1" && exec /bin/sh -c "$2"`, "sh", sub, "make test"}
	if err != nil || start != work || !slices.Equal(args, want) {
		t.Fatalf("got %q in %s, %v", args, start, err)
	}
	// What it runs is in the sandbox: it writes in the project, and not beside it.
	cmd := exec.Command(args[0], append(args[1:len(args)-1], "echo in > wrote; echo out > "+filepath.Join(other, "stray"))...)
	cmd.Dir = start
	out, _ := cmd.CombinedOutput()
	if _, err := os.Stat(filepath.Join(sub, "wrote")); err != nil {
		t.Errorf("the check wrote nothing in its folder: %v: %s", err, out)
	}
	if _, err := os.Stat(filepath.Join(other, "stray")); err == nil {
		t.Error("the check wrote outside its project")
	}

	if err := os.RemoveAll(sub); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, sub); err != nil {
		t.Fatal(err)
	}
	if args, start, err := tr.Check("make test", sub); err == nil || args != nil || start != "" {
		t.Errorf("for a folder that is now a link to another project, it runs %q in %s", args, start)
	}
}

// The runs that floe starts for the folders of one repository are one sandbox, each with a
// gate of its own, and a folder that floe made beside a run gets a run of its own.
func TestTheRunsOfOneRepositoryAreOneSandbox(t *testing.T) {
	tr := newTrial(t, realFsb(t))
	work, tree := tr.repository(t)
	other := tr.folder(t, "other")
	if _, err := tr.Start(3, work, domain.Program{Sandbox: true}, tr.env()); err != nil {
		t.Fatal(err)
	}
	// A folder of another root is not one to join the run from, but floe's own may be beside it.
	if _, err := tr.Inside(3, tree, domain.Program{}); err != errOutside {
		t.Errorf("a worktree, as a folder of the run: %v", err)
	}
	prog, err := tr.Inside(3, tree, domain.Program{Args: []string{"agent"}, Own: true})
	if err != nil || !prog.Sandbox || prog.Join != 3 || !prog.Own {
		t.Fatalf("a worktree that floe made: %+v, %v", prog, err)
	}
	if _, err := tr.Inside(3, other, domain.Program{Own: true}); err != errOutside {
		t.Errorf("a folder of another project, as one that floe made: %v", err)
	}
	if _, err := tr.Start(5, other, domain.Program{Sandbox: true, Join: 3, Own: true}, tr.env()); err != errOutside {
		t.Errorf("starting in a folder of another project: %v", err)
	}
	start, err := tr.Start(4, tree, prog, tr.env())
	if err != nil {
		t.Fatal(err)
	}
	if tr.sandboxes[4] != 3 || tr.gates[4] != 4 || tr.told[4] == tr.told[3] || start.Root != tree {
		t.Errorf("the window in the worktree is in the sandbox of %d by the gate of %d, in the run %s of %s", tr.sandboxes[4], tr.gates[4], tr.told[4], start.Root)
	}
	if !slices.Contains(start.Args, "--name") || slices.Contains(start.Args, "--join") || !strings.HasSuffix(strings.Join(start.Env, " "), "FLOE_BIN=/opt/floe/bin/floe") {
		t.Errorf("it starts as %q", start.Args)
	}
}

func TestTheFolderOfAJobIsOfTheProjectThatItIsAppliedIn(t *testing.T) {
	tr := newTrial(t, realFsb(t))
	work, tree := tr.repository(t)
	other := tr.folder(t, "other")
	if _, err := tr.Start(3, work, domain.Program{Sandbox: true}, tr.env()); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(work, "link")
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(work, "sub")
	if real, root, err := tr.Folder(3, sub); err != nil || real != sub || root != work {
		t.Errorf("a folder of the run: %s in %s, %v", real, root, err)
	}
	for _, dir := range []string{other, link, tree, filepath.Join(work, "none"), "/"} {
		if real, root, err := tr.Folder(3, dir); err != errOutside {
			t.Errorf("%s from inside: %s in %s, %v", dir, real, root, err)
		}
	}
	// The user's own is wherever they apply it, with its links followed.
	if real, root, err := tr.Folder(0, link); err != nil || real != other || root != other {
		t.Errorf("a link that the user applies a job in: %s in %s, %v", real, root, err)
	}
	if home, ok := Home(tr.program, work); ok {
		t.Errorf("before anything ran in a sandbox there, the project has the home %s", home)
	}
}

// fsb lets a run read the program that it is given and the folder that is in. A window that
// is asked for from inside and begins a run names that program from inside, so floe gives
// fsb none that is named by a path, and none that the PATH leads to in the project.
func TestAProgramNamedFromInsideOpensNoFolderToItsRun(t *testing.T) {
	tr := newTrial(t, realFsb(t))
	work, tree := tr.repository(t)
	papers := filepath.Join(tr.home, "documents", "papers")
	if err := os.MkdirAll(papers, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tool", "letter"} {
		if err := os.WriteFile(filepath.Join(papers, name), []byte("x"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(papers, "tool"), filepath.Join(tree, "planted")); err != nil {
		t.Fatal(err)
	}
	if _, err := tr.Start(3, work, domain.Program{Sandbox: true}, tr.env()); err != nil {
		t.Fatal(err)
	}
	for i, named := range [][]string{{filepath.Join(papers, "tool")}, {"./planted"}, {"planted"}, {"../documents/papers/tool", "x"}} {
		pane := domain.PaneID(10 + i)
		prog, err := tr.Inside(3, tree, domain.Program{Args: named, Own: true})
		if err != nil {
			t.Fatal(err)
		}
		// The PATH of a user who has a folder of the project on it.
		start, err := tr.Start(pane, tree, prog, append(tr.env(), "PATH="+tree+":/usr/bin:/bin"))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(start.Args, "--name") {
			t.Fatalf("%q does not begin a run: %q", named, start.Args)
		}
		at := slices.Index(start.Args, "--")
		if got := start.Args[at+1:]; !slices.Equal(got, append([]string{"/bin/sh", "-c", `exec "$@"`, "sh"}, named...)) {
			t.Errorf("%q is given to fsb as %q", named, got)
		}
		// And fsb itself says what the run could read.
		// Without the gate and floe's own binary, which the trial has none of.
		cmd := exec.Command(start.Args[0], append([]string{"--dry-run"}, start.Args[at:]...)...)
		cmd.Dir, cmd.Env = start.Dir, start.Env
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%q: %v: %s", named, err, out)
		}
		for line := range strings.SplitSeq(string(out), "\n") {
			if strings.Contains(line, papers) && !strings.HasPrefix(line, "command") {
				t.Errorf("%q: the run could read a folder outside its sandbox: %s", named, line)
			}
		}
		tr.Over(pane)
	}
}

// A program that is named by its name alone is the one on the user's PATH, which is how an
// agent that is installed in the home folder can be read in a run that begins with it.
func TestAProgramNamedFromInsideByItsNameIsTheOneOnThePath(t *testing.T) {
	t.Parallel()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inside, bin, linked := filepath.Join(root, "project", "bin"), filepath.Join(root, "bin"), filepath.Join(root, "linked")
	if err := os.Symlink(inside, linked); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{inside, bin} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	link := func(dir, name, to string) {
		t.Helper()
		if err := os.Symlink(to, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	link(bin, "agent", "/bin/sh")
	link(inside, "theirs", "/bin/sh")
	link(inside, "other", "/bin/sh")
	link(bin, "led", filepath.Join(inside, "theirs"))
	env := []string{"PATH=relative:" + linked + ":" + inside + ":" + bin}
	shell := []string{"/bin/sh", "-c", `exec "$@"`, "sh"}
	for name, want := range map[string][]string{
		"agent":          {filepath.Join(bin, "agent"), "-x"},
		"theirs":         append(slices.Clone(shell), "theirs", "-x"),
		"led":            append(slices.Clone(shell), "led", "-x"),
		"other":          append(slices.Clone(shell), "other", "-x"),
		"unknown":        append(slices.Clone(shell), "unknown", "-x"),
		"/bin/sh":        append(slices.Clone(shell), "/bin/sh", "-x"),
		"bin/theirs":     append(slices.Clone(shell), "bin/theirs", "-x"),
		"../../bin/tool": append(slices.Clone(shell), "../../bin/tool", "-x"),
	} {
		if got := notNamed([]string{name, "-x"}, env, filepath.Join(root, "project")); !slices.Equal(got, want) {
			t.Errorf("%s is started as %q, want %q", name, got, want)
		}
	}
}
