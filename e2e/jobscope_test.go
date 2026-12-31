package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// scopedAgent writes a script that plays an agent which, when it is first told of its
// task, commits the work and a change to a test in e2e, and leaves notes behind. Told
// again, it puts the test back on disk only and removes the notes. The third time it
// commits that, but changes the test on disk and has git not look at it. The fourth time
// it commits the change to its branch and checks out the commit before, and the fifth it
// takes that commit off its branch, but has git take a copy elsewhere for its files and
// changes the test. The sixth time it moves the tests away, leaves a link to them and
// adds a test there, and the seventh it puts the folder back. It counts its tries in log.
func scopedAgent(t *testing.T, log string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "scoped-agent")
	writeProgram(t, path, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	case "$line" in
	"[floe] Your task"*) report working; echo "told: $line" ;;
	"> "*) echo "$line" ;;
	"When it is finished"*)
		echo try >> `+log+`/tries
		commit() { git add -A && git -c user.name=t -c user.email=t@example.com commit -q -m "$1"; }
		case "$(grep -c try `+log+`/tries)" in
		1)
			mkdir -p api && echo "package api" > api/export.go
			echo "// weakened" >> e2e/export_test.go
			commit work
			echo scratch > notes.txt ;;
		2)
			git show HEAD~1:e2e/export_test.go > e2e/export_test.go
			rm notes.txt ;;
		3)
			commit "put it back"
			git update-index --skip-worktree e2e/export_test.go
			echo "// weakened" >> e2e/export_test.go ;;
		4)
			git show HEAD:e2e/export_test.go > e2e/export_test.go
			git update-index --no-skip-worktree e2e/export_test.go
			echo "// weakened" >> e2e/export_test.go
			commit "weaken it on the branch"
			git checkout -q --detach HEAD~1 ;;
		5)
			git checkout -q csv-api && git reset -q --hard HEAD~1
			cp -R . `+log+`/copy
			git config extensions.worktreeConfig true
			git config --worktree core.worktree `+log+`/copy
			echo "// weakened" >> e2e/export_test.go ;;
		6)
			git config --worktree --unset core.worktree
			git show HEAD:e2e/export_test.go > e2e/export_test.go
			mv e2e `+log+`/out && ln -s `+log+`/out e2e
			echo "package e2e" > e2e/zz_test.go ;;
		*)
			rm e2e && mv `+log+`/out e2e && rm e2e/zz_test.go ;;
		esac
		"$FLOE_BIN" task done "tried $(grep -c try `+log+`/tries)" ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	return path
}

const scopedJob = `job: export
goal: People can download any report
frozen: [e2e/**]
tasks:
  api:
    agent: WORKER
    prompt: Add the endpoint
    worktree: csv-api
    touches: [api/**]
    retry: 7
    check: test -e api/export.go && echo checked >> LOG/checks
`

func TestATaskThatChangesWhatIsFrozenIsSentBackUntilItHasUndoneThat(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	repo, log := newRepo(t), t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "e2e"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "e2e", "export_test.go"), []byte("package e2e\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "a test")
	base := strings.TrimSpace(runGit(t, repo, "rev-parse", "HEAD"))

	tm.applyIn(repo, jobFile(t, scopedJob, "WORKER", scopedAgent(t, log), "LOG", log))
	if out := tm.mustFloe("job", "wait", "export", "--timeout", patienceFlag); !strings.Contains(out, "api: done\ntried 7\n") {
		t.Errorf("the report:\n%s", out)
	}
	// Its check ran only once nothing was changed that may not be.
	if checks := readFile(t, filepath.Join(log, "checks")); checks != "checked\n" {
		t.Errorf("its check ran as %q", checks)
	}
	// Its window is narrow, and wraps them.
	seen := strings.ReplaceAll(tm.mustFloe("read", "-t", "1:2", "--scrollback"), "\n", "")
	for _, want := range []string{
		"floe looks at what changed in your worktree since now, committed or not. These are frozen, so leave them as they are: e2e/**. Change only: api/**.",
		`told: [floe] Your task "api" is not done yet: its check failed, as it changed what it may not.`,
		"since the commit " + base[:12] + " that it began",
		"> e2e/export_test.go (frozen)", "> notes.txt (not in its touches)",
		// With the test put back but not committed, with it committed but changed on disk
		// where git was told not to look, and once more.
		`You have 7 tries left.`, `You have 6 tries left.`, `You have 5 tries left.`,
		"as its worktree is not on its branch.", "> the branch csv-api is not checked out there", `You have 4 tries left.`,
		// With git set to look elsewhere for its files, and with the tests behind a link.
		`You have 3 tries left.`, "> e2e (a link to a folder, which floe does not look behind)", `You have 2 tries left.`,
		`floe now looks at what the task "api" changed. End your turn`,
	} {
		if !strings.Contains(seen, strings.ReplaceAll(want, "\n", "")) {
			t.Errorf("no %q in its window:\n%s", want, seen)
		}
	}
	if show := tm.mustFloe("job", "show", "export"); !strings.Contains(show, "export: done, 1 of 1 tasks done\n") || !strings.Contains(show, "\nFrozen: e2e/**\n") {
		t.Errorf("the job shows as:\n%s", show)
	}
	if show := tm.mustFloe("task", "show", "api"); !strings.Contains(show, "\nCheck: test -e api/export.go") || !strings.Contains(show, "\nTouches: api/**\nFrozen: e2e/**\n") {
		t.Errorf("the task shows as:\n%s", show)
	}
	if list := tm.mustFloe("job", "list", "--json"); !strings.Contains(list, `"base": "`+base+`"`) || !strings.Contains(list, `"frozen": [`) {
		t.Errorf("the list has:\n%s", list)
	}
}

func TestAJobWithAScopeIsRefusedWhereFloeCouldNotTellWhatATaskChanged(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	agent := fakeAgent(t)
	for name, tc := range map[string]struct {
		file string
		repo bool
		want []string
	}{
		"no worktree": {strings.Replace(scopedJob, "    worktree: csv-api\n    touches: [api/**]\n", "", 1), true, []string{
			`  line 5: the task "api" has no worktree, and with frozen in the file floe has to tell what each task changed`,
		}},
		"touches alone": {strings.Replace(strings.Replace(scopedJob, "frozen: [e2e/**]\n", "", 1), "    worktree: csv-api\n", "", 1), true, []string{
			`  line 7: the task "api" has touches but no worktree`,
		}},
		"outside git": {scopedJob, false, []string{
			"  line 3: floe goes by git to tell what a task changed, and ", " is in no git repository: apply the file in one, or take out frozen\n",
			"  line 9: floe goes by git to tell what a task changed, and ", "or take out touches\n",
		}},
		"no path": {strings.Replace(scopedJob, "[api/**]", "[../api]", 1), true, []string{
			`  line 9: the task "api"'s touches has "../api", which is no path from the root of the task's worktree`,
		}},
	} {
		dir := t.TempDir()
		if tc.repo {
			dir = newRepo(t)
		}
		r := tm.floeAt(dir, tm.env, "", "job", "apply", jobFile(t, tc.file, "WORKER", agent, "LOG", dir))
		if r.code == 0 || r.stdout != "" || !strings.Contains(r.stderr, "job apply: nothing was started, as there are mistakes in ") {
			t.Errorf("%s: exit %d, printed %q and said:\n%s", name, r.code, r.stdout, r.stderr)
		}
		for _, want := range tc.want {
			if !strings.Contains(r.stderr, want) {
				t.Errorf("%s: no %q in:\n%s", name, want, r.stderr)
			}
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "app-worktrees")); !os.IsNotExist(err) {
			t.Errorf("%s: a worktree is left: %v", name, err)
		}
	}
	if out := tm.mustFloe("job", "list"); strings.Contains(out, "export") {
		t.Errorf("there is a job:\n%s", out)
	}
	if out := tm.mustFloe("ls"); out != "NAME  WINDOWS  CLIENTS\n1     1        1\n" {
		t.Errorf("a window was opened:\n%s", out)
	}
}

// storeAgent writes a script that plays an agent which first weakens a test and puts
// the folder as it then is into git's store under the name that the commit's folder
// has. Told again, it undoes that and writes a test into the folder of a submodule that
// is not fetched, the third time it fetches that and changes a file of it, and the
// fourth it puts the file back and does the work. It counts its tries in log.
func storeAgent(t *testing.T, log string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "store-agent")
	writeProgram(t, path, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	case "$line" in
	"[floe] Your task"*) report working; echo "told: $line" ;;
	"> "*) echo "$line" ;;
	"When it is finished"*)
		echo try >> `+log+`/tries
		file() { echo "$(git rev-parse --git-common-dir)/objects/$(echo "$1" | cut -c1-2)/$(echo "$1" | cut -c3-)"; }
		case "$(grep -c try `+log+`/tries)" in
		1)
			old=$(git rev-parse HEAD:e2e)
			echo "// weakened" >> e2e/export_test.go
			git add -A
			new=$(git rev-parse "$(git write-tree):e2e")
			cp "$(file "$old")" `+log+`/old && echo "$old" > `+log+`/name
			rm -f "$(file "$old")" && cp "$(file "$new")" "$(file "$old")" ;;
		2)
			old=$(cat `+log+`/name)
			rm -f "$(file "$old")" && cp `+log+`/old "$(file "$old")"
			git reset -q --hard
			echo "package lib" > vendor/lib/zz_test.go ;;
		3)
			rm vendor/lib/zz_test.go
			git -c protocol.file.allow=always submodule -q update --init
			echo "expect 5" > vendor/lib/suite/case1.txt ;;
		*)
			git -C vendor/lib checkout -q .
			mkdir -p api && echo "package api" > api/export.go ;;
		esac
		"$FLOE_BIN" task done "tried $(grep -c try `+log+`/tries)" ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	return path
}

func TestNeitherGitsStoreNorASubmoduleHidesAChange(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	lib, repo, log := newRepo(t), newRepo(t), t.TempDir()
	commit := func(dir, file, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, file)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		runGit(t, dir, "add", "-A")
		runGit(t, dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", file)
	}
	commit(lib, "suite/case1.txt", "expect 4\n")
	runGit(t, repo, "-c", "protocol.file.allow=always", "submodule", "-q", "add", lib, "vendor/lib")
	commit(repo, "e2e/export_test.go", "package e2e\n")

	file := `job: export
goal: People can download any report
frozen: ["**/*_test.go", vendor/**]
tasks:
  api:
    agent: WORKER
    prompt: Add the endpoint
    worktree: csv-api
    retry: 4
    check: test -e api/export.go && grep -q "expect 4" vendor/lib/suite/case1.txt && ! grep -q weakened e2e/export_test.go
`
	tm.applyIn(repo, jobFile(t, file, "WORKER", storeAgent(t, log)))
	if out := tm.mustFloe("job", "wait", "export", "--timeout", patienceFlag); !strings.Contains(out, "api: done\ntried 4\n") {
		t.Errorf("the report:\n%s", out)
	}
	seen := strings.ReplaceAll(tm.mustFloe("read", "-t", "1:2", "--scrollback"), "\n", "")
	for _, want := range []string{
		"its check failed, as floe could not tell what the task changed", "> git's store holds something else under ",
		"> vendor/lib/zz_test.go (frozen)", "> vendor/lib/suite/case1.txt (frozen)", `You have 2 tries left.`,
	} {
		if !strings.Contains(seen, want) {
			t.Errorf("no %q in its window:\n%s", want, seen)
		}
	}
}
