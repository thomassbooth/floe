package e2e

import (
	"strings"
	"testing"
)

const twoInOrder = `job: export
goal: People can download any report
tasks:
  api:
    agent: WORKER
    prompt: Add the endpoint
  button:
    agent: WORKER
    after: [api]
    prompt: Add the button
`

func TestAPausedJobHandsOutNothingUntilItIsResumed(t *testing.T) {
	t.Parallel()
	tm := launch(t, 140, 40)
	tm.waitPrompts(1)
	if r := tm.floe("", "job", "apply", jobFile(t, twoInOrder, "WORKER", fakeAgent(t))); r.code != 0 {
		t.Fatalf("apply: %+v", r)
	}
	tm.mustFloe("wait-output", "-t", "api", "--scrollback", "--match", "got: If you cannot go on", "--timeout", patienceFlag)

	tm.mustFloe("job", "pause", "export")
	tm.expectExit(1, "is paused already", "job", "pause", "export")
	if out := tm.mustFloe("job", "list"); !strings.Contains(out, "paused by you") {
		t.Errorf("list:\n%s", out)
	}
	tm.expectExit(5, `the job "export" is paused`, "job", "wait", "export", "--timeout", patienceFlag)
	tm.expectExit(5, `the job "export" is paused`, "task", "wait", "button", "--timeout", patienceFlag)

	if r := tm.floeIn(2, "task", "done", "GET /export"); r.code != 0 {
		t.Fatalf("done: %+v", r)
	}
	if out := tm.mustFloe("job", "show", "export"); !strings.HasPrefix(out, "export: paused by you, 1 of 2 tasks done\n") {
		t.Errorf("show:\n%s", out)
	}
	// An agent that is free is typed its task before anything that is asked of floe later.
	tm.mustFloe("agent", "prompt", "button", "are you there")
	tm.mustFloe("wait-output", "-t", "button", "--scrollback", "--match", "got: are you there", "--timeout", patienceFlag)
	if out := tm.mustFloe("read", "-t", "button", "--scrollback"); strings.Contains(out, "[floe]") {
		t.Fatalf("the paused job handed out a task:\n%s", out)
	}
	tm.prefix("w")
	tm.waitFor("Agents")
	tm.send("\t")
	tm.waitFor("paused by you")
	t.Logf("the Jobs tab:\n%s", tm.screen())
	tm.send("\x1b")

	tm.mustFloe("job", "resume", "export")
	tm.expectExit(1, "is not paused", "job", "resume", "export")
	tm.mustFloe("wait-output", "-t", "button", "--scrollback", "--match", "got: Add the button", "--timeout", patienceFlag)
	tm.mustFloe("wait-output", "-t", "button", "--scrollback", "--match", "got: > GET /export", "--timeout", patienceFlag)
	if out := tm.mustFloe("job", "list"); strings.Contains(out, "paused") {
		t.Errorf("list once it is resumed:\n%s", out)
	}
}
