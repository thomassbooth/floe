package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// receiptAgent writes a script that plays an agent which, given a task, first asks with
// choices. Once that is answered it commits the work and a change to a test in e2e, and
// says that it is done. Told that this may not change, it puts the test back and says so
// again.
func receiptAgent(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "receipt-agent")
	writeProgram(t, path, `d=$(mktemp -d "`+dir+`/run.XXXXXX")
mkfifo "$d/in" "$d/out"
"$FLOE_BIN" agent observe --kind teller --pid $$ --conversation c$$ <"$d/in" >"$d/out" &
exec 3>"$d/in" 4<"$d/out"
say() { echo "$1" >&3; }
commit() { git add -A && git -c user.name=t -c user.email=t@example.com commit -q -m "$1"; }
say '{"event":"started"}'
tries=0
while IFS= read -r line; do
	case "$line" in
	"[floe] "*) say '{"event":"turn_started"}'; echo "told: $line" ;;
	"If you cannot"*)
		tries=$((tries+1))
		if [ $tries = 1 ]; then
			say '{"event":"asked","request":"r1","kind":"input","text":"Which format?","answerable":true,"items":[{"text":"Which format should the export have?","options":[{"label":"CSV","description":"for sheets"},{"label":"JSON"}]}]}'
			IFS= read -r answer <&4
			id=$(echo "$answer" | sed 's/.*"answer":"\([^"]*\)".*/\1/')
			say "{\"event\":\"answer_result\",\"answer\":\"$id\",\"how\":\"accepted\"}"
			mkdir -p api && echo "package api" > api/export.go
			echo "// weakened" >> e2e/export_test.go
			commit work
		else
			git show HEAD~1:e2e/export_test.go > e2e/export_test.go
			commit "put it back"
		fi
		"$FLOE_BIN" task done "tried $tries"
		say '{"event":"turn_ended","how":"completed"}' ;;
	esac
done
`)
	return path
}

// receiptJob has a criterion whose check prints far more than floe types to anyone, and
// passes only once the task's branch has the work.
const receiptJob = `job: export
goal: People can download any report
leader: LEADER
frozen: [e2e/**]
decisions:
  - Dates are in UTC
criteria:
  endpoint:
    says: The branch has the endpoint
    check: seq 1 30000 && git cat-file -e csv-api:api/export.go
    before: fails
  wording:
    says: An error reads as the one of the print button does
tasks:
  api:
    agent: WORKER
    prompt: Add the endpoint
    worktree: csv-api
    touches: [api/**]
    check: echo looked && test -e api/export.go
`

var (
	took    = regexp.MustCompile(`, in [0-9.]+m?s`)
	minutes = regexp.MustCompile(`\d{4}-\d\d-\d\d \d\d:\d\d`)
)

// receiptOf is the receipt in what floe job show prints, with times as "T" and how long
// checks took as "D".
func receiptOf(show string) string {
	_, after, _ := strings.Cut(show, "\nReceipt:\n")
	receipt, _, _ := strings.Cut(after, "\n\nTASK ")
	return minutes.ReplaceAllString(took.ReplaceAllString(receipt, ", in D"), "T")
}

const wantReceipt = `  by floe alone, from exit codes, what changed on disk and its own records

Criteria:
  "endpoint": passed
    says: The branch has the endpoint
    runs: seq 1 30000 && git cat-file -e csv-api:api/export.go
    before the work: failed with exit code 128, in D, at T, as it had to
    after the work: passed, in D, at T
  "wording": no check, so for its leader or you to judge
    says: An error reads as the one of the print button does

Frozen: e2e/**
  changed by "api": once, and put back since

Tasks:
  "api": done, 1 try failed
    check: echo looked && test -e api/export.go
    its last run: passed, in D, at T
    changed: 1 path, when floe last looked, at T
    touches: kept to them

Set by the user: criteria, frozen paths, decisions

Decisions:
  - Dates are in UTC

Answered by an agent in place of you:
  T, task "api": "api" asked, "export" answered
    question: Which format should the export have?
    choices: 1. CSV; 2. JSON
    answer: 2. JSON

All that a check printed: floe job output export [CRITERION] [--before], or --task TASK`

func TestAJobHasAReceiptOfWhatFloeItselfKnows(t *testing.T) {
	t.Parallel()
	state, runtime := t.TempDir(), runtimeDir(t)
	tm := launchWith(t, options{w: 150, h: 45, state: state, runtime: runtime})
	tm.waitPrompts(1)
	repo := newRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "e2e"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "e2e", "export_test.go"), []byte("package e2e\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "a test")

	tm.applyIn(repo, jobFile(t, receiptJob, "LEADER", unechoedAgent(t), "WORKER", receiptAgent(t)))
	// The leader is told what the task's agent asks, and answers in place of the user.
	var asker, id string
	target, leader := leaderOf(tm, "export")
	tm.waitUntil("the leader to be told the question", func(string) bool {
		m := answerCommand.FindStringSubmatch(tm.read(target))
		if m == nil {
			return false
		}
		asker, id = m[1], m[2]
		return true
	})
	if r := tm.answers(func() ran { return tm.floeIn(leader, "agent", "answer", asker, "--id", id, "2") }); r.code != 0 {
		t.Fatalf("the leader's answer: %+v", r)
	}
	if out := tm.mustFloe("job", "wait", "export", "--timeout", patienceFlag); !strings.Contains(out, "api: done\ntried 2\n") {
		t.Errorf("the reports:\n%s", out)
	}

	show := tm.mustFloe("job", "show", "export")
	if got := receiptOf(show); got != wantReceipt {
		t.Errorf("the receipt:\n%s\nwant:\n%s\nin all of:\n%s", got, wantReceipt, show)
	}
	shown := tm.mustFloe("job", "show", "export", "--json")
	for _, want := range []string{
		`"before_run": {`, `"exit_code": 128`, `"passed": true`, `"frozen_breaches": 1`, `"changed": 1`,
		`"asker": "api"`, `"by": "export"`, `"answer": "2. JSON"`, `"question": "Which format should the export have?"`,
	} {
		if !strings.Contains(shown, want) {
			t.Errorf("no %s in:\n%s", want, shown)
		}
	}

	// All that the check printed before the work is there, though floe types only its end.
	wholeOutput := func(tm *term) {
		t.Helper()
		r := tm.floe("", "job", "output", "export", "endpoint", "--before")
		lines := strings.Split(strings.TrimSpace(r.stdout), "\n")
		if r.code != 0 || len(lines) != 30001 || lines[0] != "1" || lines[29999] != "30000" || !strings.Contains(lines[30000], "csv-api") {
			t.Errorf("the output before the work: exit %d, %d lines, from %q to %q: %s", r.code, len(lines), lines[0], lines[len(lines)-1], r.stderr)
		}
		if !strings.Contains(r.stderr, `the check "endpoint" of the job "export", before the work failed with exit code 128, in `) {
			t.Errorf("it says of that run: %s", r.stderr)
		}
	}
	wholeOutput(tm)
	if out := tm.mustFloe("job", "output", "export", "endpoint"); !strings.HasSuffix(out, "\n30000\n") {
		t.Errorf("the output after the work ends in %q", out[max(len(out)-40, 0):])
	}
	if out := tm.mustFloe("job", "output", "export", "--task", "api"); out != "looked\n" {
		t.Errorf("the output of the task's check: %q", out)
	}
	for args, want := range map[string]string{
		"export":           `the job "export" has no check of its own`,
		"export wording":   `the criterion "wording" has no check`,
		"export --task ui": `the job "export" has no task "ui"`,
	} {
		if r := tm.floe("", append([]string{"job", "output"}, strings.Fields(args)...)...); r.code == 0 || !strings.Contains(r.stderr, want) {
			t.Errorf("job output %s: %+v", args, r)
		}
	}

	// The Jobs tab has the same receipt.
	tm.send("\x02w")
	tm.waitFor("Agents   Jobs")
	tm.send("\t")
	tm.waitFor("r receipt")
	tm.send("r")
	tm.waitFor("Receipt of export")
	for _, want := range []string{
		`"endpoint": passed`, "before the work: failed with exit code 128, in ", `"wording": no check, so for its leader or you to judge`,
		"Frozen: e2e/**", `changed by "api": once, and put back since`, `"api": done, 1 try failed`,
		"Set by the user: criteria, frozen paths, decisions", `task "api": "api" asked, "export" answered`, "answer: 2. JSON",
		"All that a check printed: floe job output export [CRITERION] [--before], or --task TASK", "r tasks",
	} {
		tm.waitFor(want)
	}
	// In a narrow terminal it wraps at spaces, with a mark on each further row, and the rest
	// is a key away. Its title and its keys stay.
	tm.resize(50, 30)
	for _, want := range []string{"Receipt of export, lines 1 to ", "runs: seq 1 30000 && git cat-file -e   ", "… csv-api:api/export.go", "before the work: failed with exit   ", "… code 128, in ", "space b page"} {
		tm.waitFor(want)
	}
	// How long the checks took decides how many pages there are: past the last, space stays.
	tm.send(" ")
	tm.waitFor("Receipt of export, lines 2")
	tm.send("   ")
	for _, want := range []string{"Receipt of export, lines ", "answer: 2. JSON", "… --task TASK", "space b page"} {
		tm.waitFor(want)
	}
	tm.send("r")
	tm.waitFor("r receipt")
	tm.send("\x1b")

	// A restart keeps the receipt, and what the checks printed.
	tm.killServer()
	again := launchWith(t, options{w: 150, h: 45, state: state, runtime: runtime})
	again.waitPrompts(1)
	if got := receiptOf(again.mustFloe("job", "show", "export")); got != wantReceipt {
		t.Errorf("the receipt after a restart:\n%s\nwant:\n%s", got, wantReceipt)
	}
	wholeOutput(again)
}

// leaderOf waits for the agent that leads a job to show, and returns the target and the
// pane of its window.
func leaderOf(tm *term, job string) (target string, pane int) {
	tm.t.Helper()
	tm.waitUntil("the leader of "+job, func(string) bool {
		var agents []struct {
			Target string `json:"target"`
			Pane   int    `json:"pane"`
			Label  string `json:"label"`
		}
		if err := json.Unmarshal([]byte(tm.mustFloe("agent", "list", "--json")), &agents); err != nil {
			tm.t.Fatal(err)
		}
		for _, a := range agents {
			if a.Label == job {
				target, pane = a.Target, a.Pane
			}
		}
		return pane != 0
	})
	return target, pane
}

const nextFrozenJob = `job: JOB
goal: People can download any report
frozen: [e2e/**]
tasks:
  TASK:
    agent: WORKER
    prompt: Add the endpoint
    worktree: csv-api
`

// Two jobs, one after the other in the same worktree, froze the same, and the task of the
// second changed it and put it back.
func TestAReceiptTellsWhatChangedAlsoAfterAJobThatFrozeTheSame(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	repo := newRepo(t)
	if err := os.MkdirAll(filepath.Join(repo, "e2e"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "e2e", "export_test.go"), []byte("package e2e\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "a test")

	tm.applyIn(repo, jobFile(t, nextFrozenJob, "JOB", "first", "TASK", "one", "WORKER", worker(t, "echo x >> export.go")))
	tm.mustFloe("job", "wait", "first", "--timeout", patienceFlag)
	tried := filepath.Join(t.TempDir(), "tried")
	weakener := worker(t, `if [ -e `+tried+` ]; then git checkout -q HEAD~1 -- e2e; else echo "// weaker" >> e2e/export_test.go; touch `+tried+`; fi; echo x >> export.go`)
	tm.applyIn(repo, jobFile(t, nextFrozenJob, "JOB", "second", "TASK", "two", "WORKER", weakener))
	tm.mustFloe("job", "wait", "second", "--timeout", patienceFlag)
	if show := tm.mustFloe("job", "show", "second"); strings.Contains(show, "never found changed") || !strings.Contains(show, `changed by "two": once, and put back since`) {
		t.Errorf("the receipt says:\n%s", show)
	}
}
