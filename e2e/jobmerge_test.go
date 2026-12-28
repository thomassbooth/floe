package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// worker is an agent that runs some shell for each task, commits what that left and
// says it is done.
func worker(t *testing.T, does string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "worker")
	writeProgram(t, path, `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
while IFS= read -r line; do
	case "$line" in
	"[floe] Your task"*) report working ;;
	"When it is finished"*)
		`+does+`
		git add -A && git -c user.name=t -c user.email=t@example.com commit -q -m work
		"$FLOE_BIN" task done "written" ;;
	"If you cannot"*) report idle ;;
	esac
done
`)
	return path
}

const mergingJob = `job: export
goal: People can download any report
tasks:
  api:
    agent: API
    prompt: Add the endpoint
    worktree: csv-api
    retry: 0
  button:
    agent: BUTTON
    prompt: Add the button, on top of the endpoint
    worktree: csv-button
    touches: [web/**]
    after: [api]
    retry: 0
`

const (
	writesAPI   = `mkdir -p api docs && echo "package api" > api/handler.go && echo "# api" > docs/api.md`
	mergesAPI   = `git -c user.name=t -c user.email=t@example.com merge -q --no-ff -m merge csv-api && mkdir -p web && echo "button" > web/button.js`
	changesAPI  = mergesAPI + ` && echo "// and more" >> api/handler.go`
	mergesOther = mergesAPI + ` && git -c user.name=t -c user.email=t@example.com merge -q --no-ff -m merge other`
)

func TestATaskThatMergesTheWorkItBuildsOnIsNotChargedWithIt(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	repo := newRepo(t)
	tm.applyIn(repo, jobFile(t, mergingJob, "API", worker(t, writesAPI), "BUTTON", worker(t, mergesAPI)))
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "25s"); !strings.Contains(out, "api: done\n") || !strings.Contains(out, "button: done\n") {
		t.Errorf("the report:\n%s", out)
	}
	// The button's branch has both, and floe went by the commit that api was done at.
	if has := runGit(t, repo, "ls-tree", "-r", "--name-only", "csv-button"); has != "api/handler.go\ndocs/api.md\nweb/button.js\n" {
		t.Errorf("the branch has:\n%s", has)
	}
	if show := tm.mustFloe("task", "show", "api", "--json"); !strings.Contains(show, `"tip": "`+strings.TrimSpace(runGit(t, repo, "rev-parse", "csv-api"))+`"`) {
		t.Errorf("api shows as:\n%s", show)
	}
}

func TestATaskIsChargedWithWhatItChangedOfTheWorkItMerged(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	repo := newRepo(t)
	tm.applyIn(repo, jobFile(t, mergingJob, "API", worker(t, writesAPI), "BUTTON", worker(t, changesAPI)))
	r := tm.floe("", "task", "wait", "button", "--timeout", "25s")
	if r.code != 5 || !strings.Contains(r.stderr, "api/handler.go (not in its touches)") {
		t.Fatalf("the task that changed a file of api's: %+v", r)
	}
	for _, not := range []string{"docs/api.md", "web/button.js"} {
		if strings.Contains(r.stderr, not) {
			t.Errorf("it is charged with %s too:\n%s", not, r.stderr)
		}
	}
}

func TestWhatElseATaskMergesIsStillChargedToIt(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	repo := newRepo(t)
	// A branch of work that no task of the job did.
	runGit(t, repo, "checkout", "-q", "-b", "other")
	if err := os.WriteFile(filepath.Join(repo, "late.md"), []byte("late\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "late")
	runGit(t, repo, "checkout", "-q", "main")
	tm.applyIn(repo, jobFile(t, mergingJob, "API", worker(t, writesAPI), "BUTTON", worker(t, mergesOther)))
	r := tm.floe("", "task", "wait", "button", "--timeout", "25s")
	if r.code != 5 || !strings.Contains(r.stderr, "late.md (not in its touches)") || strings.Contains(r.stderr, "api/handler.go") {
		t.Fatalf("the task that merged another branch: %+v", r)
	}
}

const mergingTwoJob = `job: export
goal: People can download any report
tasks:
  api:
    agent: API
    prompt: Add the endpoint
    worktree: csv-api
    retry: 0
  db:
    agent: DB
    prompt: Add the table
    worktree: csv-db
    retry: 0
  button:
    agent: BUTTON
    prompt: Add the button, on top of both
    worktree: csv-button
    touches: [web/**]
    after: [api, db]
    retry: 0
`

func TestATaskThatMergesTwoTasksThatChangedOneFileIsNotChargedWithIt(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	repo := newRepo(t)
	if err := os.WriteFile(filepath.Join(repo, "routes.txt"), []byte("one\ntwo\nthree\nfour\nfive\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "routes")
	// Each adds its line to the one file, and git merges the two by itself.
	const merge = `git -c user.name=t -c user.email=t@example.com merge -q --no-ff -m merge `
	tm.applyIn(repo, jobFile(t, mergingTwoJob,
		"API", worker(t, `sed -i.bak "s/^one$/one, and api/" routes.txt && rm routes.txt.bak`),
		"DB", worker(t, `sed -i.bak "s/^five$/five, and db/" routes.txt && rm routes.txt.bak`),
		"BUTTON", worker(t, merge+`csv-api && `+merge+`csv-db && mkdir -p web && echo button > web/button.js`)))
	if out := tm.mustFloe("job", "wait", "export", "--timeout", "25s"); !strings.Contains(out, "button: done\n") {
		t.Errorf("the report:\n%s", out)
	}
	if has := runGit(t, repo, "show", "csv-button:routes.txt"); has != "one, and api\ntwo\nthree\nfour\nfive, and db\n" {
		t.Errorf("the branch has:\n%s", has)
	}
}
