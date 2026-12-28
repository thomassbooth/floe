package e2e

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// criteriaJob writes the file of a job with one task and these criteria, and returns it
// and its folder.
func criteriaJob(t *testing.T, criteria string) (file, dir string) {
	t.Helper()
	text := "job: export\ngoal: People can download any report\ncriteria:\n" + criteria +
		"tasks:\n  api:\n    agent: WORKER\n    prompt: Add the endpoint\n"
	return jobFile(t, text, "WORKER", checkedAgent(t)), t.TempDir()
}

func TestAJobDoesNotBeginUnlessItsChecksDoBeforeTheWorkWhatItsFileSays(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	file, dir := criteriaJob(t, `  export:
    says: The API has an export
    check: echo tried >> trials
    before: fails
  tests:
    check: echo "FAIL TestOld"; exit 2
    before: passes
`)
	r := tm.floeAt(dir, tm.env, "", "job", "apply", file)
	for _, want := range []string{
		`floe: before any work, the check "export" has to fail: running it in `,
		`floe: before any work, the check "tests" has to pass: running it in `,
		"job apply: nothing was started, as what the file says of its checks does not hold:",
		`  the check "export" passes already, before any work, so it cannot show that the work was done`,
		`  the check "tests" fails already, before any work, with exit code 2, so it cannot show that the work broke nothing`,
		"  > FAIL TestOld",
	} {
		if !strings.Contains(r.stderr, want) {
			t.Errorf("no %q in:\n%s", want, r.stderr)
		}
	}
	if r.code == 0 || r.stdout != "" {
		t.Errorf("exit %d, printed %q", r.code, r.stdout)
	}
	if out := tm.mustFloe("job", "list"); strings.Contains(out, "export") {
		t.Errorf("there is a job:\n%s", out)
	}
	if out := tm.mustFloe("ls"); out != "NAME  WINDOWS  CLIENTS\n1     1        1\n" {
		t.Errorf("a window was opened:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(dir, "tries")); err == nil {
		t.Error("its agent worked")
	}
}

func TestTheCriteriaOfAJobAreCheckedInTurnOnceItsTasksAreDone(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	file, dir := criteriaJob(t, `  export:
    says: The API has an export
    check: echo export >> order; test -e tries
    before: fails
  tests:
    check: echo tests >> order
    before: passes
  lint:
    check: echo lint >> order; echo "2 warnings"; exit 4
  tone:
    says: Errors read as those of the print button
`)
	if r := tm.applyIn(dir, file); strings.Count(r.stderr, "floe: before any work, ") != 2 {
		t.Errorf("apply said %q", r.stderr)
	}
	r := tm.floe("", "job", "wait", "export", "--timeout", "19s")
	if r.code != 5 || !strings.Contains(r.stderr, `the check "lint" of the job "export" failed, with exit code 4`) || !strings.Contains(r.stderr, "> 2 warnings") ||
		strings.Contains(r.stderr, `"tests"`) {
		t.Errorf("exit %d:\n%s", r.code, r.stderr)
	}
	// Two were tried before the work, and then all three ran, in the order of the file.
	if order := readFile(t, filepath.Join(dir, "order")); order != "export\ntests\nexport\ntests\nlint\n" {
		t.Errorf("they ran as %q", order)
	}
	show := tm.mustFloe("job", "show", "export")
	for _, want := range []string{
		"export: failed, 1 of 1 tasks done",
		"When the check \"lint\" last failed, with exit code 4, the end of what it printed was:\n2 warnings\n",
	} {
		if !strings.Contains(show, want) {
			t.Errorf("no %q in:\n%s", want, show)
		}
	}
	for _, want := range []string{
		"Criteria:\n  \"export\": passed\n    says: The API has an export\n    runs: echo export >> order; test -e tries\n" +
			"    before the work: failed with exit code 1, in D, at T, as it had to\n    after the work: passed, in D, at T\n",
		"  \"tests\": passed\n    runs: echo tests >> order\n    before the work: passed, in D, at T, as it had to\n    after the work: passed, in D, at T\n",
		"  \"lint\": failed with exit code 4\n    runs: echo lint >> order; echo \"2 warnings\"; exit 4\n    after the work: failed with exit code 4, in D, at T\n",
		"  \"tone\": no check, so for you to judge\n    says: Errors read as those of the print button\n",
	} {
		if receipt := receiptOf(show); !strings.Contains(receipt, want) {
			t.Errorf("no %q in:\n%s", want, receipt)
		}
	}
	list := tm.mustFloe("job", "list", "--json")
	for _, want := range []string{`"name": "export",`, `"before": "fails",`, `"status": "passed"`, `"status": "no check"`, `"how": "with exit code 4",`} {
		if !strings.Contains(list, want) {
			t.Errorf("no %s in:\n%s", want, list)
		}
	}
}

func TestInterruptingAnApplyEndsTheCheckItTries(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 140, h: 40})
	tm.waitPrompts(1)
	file, dir := criteriaJob(t, "  tests:\n    check: sleep 600 & echo $$ $! > pids; wait\n    before: passes\n")
	cmd := exec.Command(binary, "job", "apply", file)
	cmd.Dir, cmd.Env = dir, tm.env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	pids := strings.Fields(waitWritten(t, filepath.Join(dir, "pids")))
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(15 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("it went on: %s", stderr.String())
	}
	if code := cmd.ProcessState.ExitCode(); code != 130 {
		t.Errorf("exit %d: %s", code, stderr.String())
	}
	for _, f := range pids {
		pid, err := strconv.Atoi(f)
		if err != nil {
			t.Fatal(err)
		}
		if syscall.Kill(pid, 0) == nil {
			t.Errorf("process %d of the check is still there", pid)
		}
	}
	if out := tm.mustFloe("job", "list"); strings.Contains(out, "export") {
		t.Errorf("there is a job:\n%s", out)
	}
}
