package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (tm *term) wantClean(repo string) {
	tm.t.Helper()
	if out := runGit(tm.t, repo, "status", "--porcelain", "--untracked-files=all"); out != "" {
		tm.t.Errorf("git status of %s:\n%s", repo, out)
	}
}

func wantNoFloeFolder(t *testing.T, dir string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(dir, ".floe")); !os.IsNotExist(err) {
		t.Errorf("there is a .floe in %s: %v", dir, err)
	}
}

func TestAJobThatIsPipedInIsSavedInTheProject(t *testing.T) {
	t.Parallel()
	tm := launch(t, 140, 40)
	tm.waitPrompts(1)
	repo := newRepo(t)
	sub := filepath.Join(repo, "web")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	job := "# Ours.\n" + strings.ReplaceAll(exportJob, "WORKER", fakeAgent(t))
	saved := filepath.Join(repo, ".floe", "jobs", "csv-export.yaml")

	r := tm.floeAt(sub, tm.env, job, "job", "apply", "-")
	if r.code != 0 || !strings.Contains(r.stderr, "saved the job in "+saved) {
		t.Fatalf("apply: %+v", r)
	}
	if got := readFile(t, saved); got != job {
		t.Errorf("saved:\n%s", got)
	}
	if got := readFile(t, filepath.Join(repo, ".floe", ".gitignore")); got != "*\n" {
		t.Errorf(".gitignore: %q", got)
	}
	wantNoFloeFolder(t, sub)
	tm.wantClean(repo)

	r = tm.floeAt(sub, tm.env, job, "job", "apply", "-")
	if r.code != 0 || !strings.Contains(r.stdout, "is as the file says already") || r.stderr != "" {
		t.Errorf("the same again: %+v", r)
	}

	more := job + "  docs:\n    agent: " + fakeAgent(t) + "\n    prompt: Write them\n    worktree: docs\n"
	r = tm.floeAt(sub, tm.env, more, "job", "apply", "-")
	if r.code != 1 || !strings.Contains(r.stderr, `run: floe job apply "`+saved+`"`) {
		t.Errorf("another: %+v", r)
	}
	if got := readFile(t, saved); got != job {
		t.Errorf("it was written over:\n%s", got)
	}
	if n := tm.windowCount(); n != 3 {
		t.Errorf("%d windows", n)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(repo), "app-worktrees")); !os.IsNotExist(err) {
		t.Errorf("it made a worktree: %v", err)
	}

	// Edited there, it is applied from there.
	if err := os.WriteFile(saved, []byte(more), 0o644); err != nil {
		t.Fatal(err)
	}
	r = tm.floeAt(repo, tm.env, "", "job", "apply", ".floe/jobs/csv-export.yaml")
	if r.code != 0 || !strings.Contains(r.stdout, "is updated: added docs.") || strings.Contains(r.stderr, "saved") {
		t.Errorf("from the file: %+v", r)
	}

	// Another job whose name comes to the same file is not told to edit this one.
	if err := os.WriteFile(filepath.Join(repo, ".floe", "jobs", "a-b.yaml"), []byte(strings.Replace(job, "csv-export", "a-b", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	r = tm.floeAt(repo, tm.env, strings.Replace(job, "csv-export", "a/b", 1), "job", "apply", "-")
	if r.code != 1 || !strings.Contains(r.stderr, `has another job, "a-b": give this one another name`) {
		t.Errorf("a name that comes to the same file: %+v", r)
	}
	tm.wantClean(repo)
}

func TestAJobIsSavedInTheWorktreeItIsAppliedIn(t *testing.T) {
	t.Parallel()
	tm := launch(t, 140, 40)
	tm.waitPrompts(1)
	repo := newRepo(t)
	tree := filepath.Join(filepath.Dir(repo), "tree")
	runGit(t, repo, "worktree", "add", "-q", "-b", "csv", tree)
	job := strings.ReplaceAll(exportJob, "WORKER", fakeAgent(t))
	if r := tm.floeAt(tree, tm.env, job, "job", "apply", "-"); r.code != 0 {
		t.Fatalf("apply: %+v", r)
	}
	saved := filepath.Join(tree, ".floe", "jobs", "csv-export.yaml")
	if got := readFile(t, saved); got != job {
		t.Errorf("saved:\n%s", got)
	}
	wantNoFloeFolder(t, repo)
	tm.wantClean(tree)

	// The job stays with its folder, wherever it is applied from.
	if r := tm.floeAt(repo, tm.env, "# Changed.\n"+job, "job", "apply", "-"); r.code != 1 || !strings.Contains(r.stderr, saved) {
		t.Errorf("from the main checkout: %+v", r)
	}
	wantNoFloeFolder(t, repo)
	// Git takes the worktree away with the job in it.
	runGit(t, repo, "worktree", "remove", tree)
}

func TestAJobThatIsNotAppliedIsNotSaved(t *testing.T) {
	t.Parallel()
	tm := launch(t, 140, 40)
	tm.waitPrompts(1)
	repo := newRepo(t)
	broken := filepath.Join(filepath.Dir(repo), "broken")
	if err := os.WriteFile(broken, []byte("#!/no/such/interpreter\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	job := strings.ReplaceAll(exportJob, "WORKER", fakeAgent(t))
	for name, text := range map[string]string{
		"a mistake":        strings.Replace(job, "[api]", "[apo]", 1),
		"no program":       strings.ReplaceAll(exportJob, "WORKER", "no-such-agent"),
		"none that starts": strings.ReplaceAll(exportJob, "WORKER", broken),
	} {
		if r := tm.floeAt(repo, tm.env, text, "job", "apply", "-"); r.code != 1 {
			t.Errorf("%s: %+v", name, r)
		}
		wantNoFloeFolder(t, repo)
	}
	if n := tm.windowCount(); n != 1 {
		t.Errorf("%d windows", n)
	}
}

func TestWhereAJobFileIsAppliedFrom(t *testing.T) {
	t.Parallel()
	tm := launch(t, 140, 40)
	tm.waitPrompts(1)
	repo := newRepo(t)
	job := strings.ReplaceAll(exportJob, "WORKER", fakeAgent(t))
	file := jobFile(t, job)
	if r := tm.floeAt(repo, tm.env, "", "job", "apply", file); r.code != 0 {
		t.Fatalf("apply: %+v", r)
	}
	wantNoFloeFolder(t, repo)

	// An agent writes the file itself, but not the .gitignore.
	jobs := filepath.Join(repo, ".floe", "jobs")
	if err := os.MkdirAll(jobs, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(jobs, "csv-export.yaml"), []byte(job), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := tm.floeAt(jobs, tm.env, "", "job", "apply", "csv-export.yaml"); r.code != 0 || r.stderr != "" {
		t.Errorf("from .floe: %+v", r)
	}
	tm.wantClean(repo)

	// One of the project's own stays as it is.
	ignore := filepath.Join(repo, ".floe", ".gitignore")
	if err := os.WriteFile(ignore, []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := tm.floeAt(repo, tm.env, "", "job", "apply", ".floe/jobs/csv-export.yaml"); r.code != 0 {
		t.Errorf("again: %+v", r)
	}
	if got := readFile(t, ignore); got != "mine\n" {
		t.Errorf(".gitignore: %q", got)
	}
}

func TestAJobIsCarriedOutWhereItCannotBeSaved(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores file permissions")
	}
	t.Parallel()
	tm := launch(t, 140, 40)
	tm.waitPrompts(1)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	job := strings.ReplaceAll(exportJob, "WORKER", fakeAgent(t))
	r := tm.floeAt(dir, tm.env, job, "job", "apply", "-")
	if r.code != 0 || !strings.Contains(r.stdout, "has begun") || !strings.Contains(r.stderr, "could not write it down in the project") || !strings.Contains(r.stderr, "permission denied") {
		t.Errorf("apply: %+v", r)
	}

	// Outside git the job is saved in the folder itself.
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if r := tm.floeAt(dir, tm.env, job, "job", "apply", "-"); r.code != 0 {
		t.Errorf("again: %+v", r)
	}
	if got := readFile(t, filepath.Join(dir, ".floe", "jobs", "csv-export.yaml")); got != job {
		t.Errorf("saved:\n%s", got)
	}
}
