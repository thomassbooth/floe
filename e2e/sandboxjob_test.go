package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// boxedAgent is a script in the project, which is all of the user's files that a sandbox can
// read, that plays an agent there: it does the tasks it is handed, and on a line "apply FILE"
// applies a job as its leader and says what came of that.
const boxedAgent = `report() { "$FLOE_BIN" agent report "$@" --kind fake; }
report idle
echo "agent ready"
while IFS= read -r line; do
	case "$line" in
	"apply "*) report working; "$FLOE_BIN" job apply --lead "${line#apply }" > applied.txt 2>&1; echo "appl""ied=$?"; report idle ;;
	"give "*) report working; "$FLOE_BIN" task give "${line#give }" "run evil" --name leak > gave.txt 2>&1; echo "ga""ve=$?"; report idle ;;
	"[floe] Your task"*) report working ;;
	"When it is finished"*) pwd > "where-$$"; "$FLOE_BIN" task done "done in $(pwd)" ;;
	"If you cannot"*) report idle ;;
	esac
done
`

func TestAJobAppliedInASandboxRunsThere(t *testing.T) {
	t.Parallel()
	b := launchBoxed(t)
	runGit(t, b.project, "init", "-q")
	if err := os.WriteFile(filepath.Join(b.project, "agent.sh"), []byte(boxedAgent), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, b.project, "add", "agent.sh")
	runGit(t, b.project, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "-m", "x")
	stray := filepath.Join(b.home, "stray")
	// The check passes only where it can write in the project and not beside it.
	job := fmt.Sprintf(`job: inside
goal: Work in the sandbox
tasks:
  plain:
    agent: /bin/sh agent.sh
    prompt: do it
    check: echo x > checked && ! (echo x > %s) 2>/dev/null
  tree:
    agent: /bin/sh agent.sh
    prompt: do it too
    worktree: side
`, stray)
	if err := os.WriteFile(filepath.Join(b.project, "job.yaml"), []byte(job), 0o644); err != nil {
		t.Fatal(err)
	}
	// An agent outside, which nothing from the sandbox is to reach.
	b.typeLine(fakeAgent(t))
	b.waitFor("fake agent ready")

	r := b.floe("", "agent", "start", "--sandbox", "--no-focus", "--session", "1", "--dir", b.project, "--", "/bin/sh", "agent.sh")
	if r.code != 0 {
		t.Fatalf("agent start: %s", r.stderr)
	}
	leader := strings.TrimSpace(r.stdout)
	b.mustFloe("agent", "wait", leader, "--until", "idle", "--timeout", patienceFlag)
	b.mustFloe("agent", "prompt", leader, "apply job.yaml")
	if line := b.shows(leader, "applied="); !strings.Contains(line, "applied=0") {
		t.Fatalf("applying from inside: %q\n%s", line, readFile(t, filepath.Join(b.project, "applied.txt")))
	}
	if said := readFile(t, filepath.Join(b.project, "applied.txt")); !strings.Contains(said, `The job "inside" has begun.`) || !strings.Contains(said, "made a worktree for new branch side") {
		t.Errorf("apply said:\n%s", said)
	}
	out := b.mustFloe("job", "wait", "inside", "--timeout", patienceFlag)
	tree := filepath.Join(b.home, "work-worktrees", "side")
	if !strings.Contains(out, "plain: done\ndone in "+b.project+"\n") || !strings.Contains(out, "tree: done\ndone in "+tree+"\n") {
		t.Errorf("the reports:\n%s", out)
	}
	// The check ran in the sandbox: it wrote in the project, and could not beside it.
	if _, err := os.Stat(filepath.Join(b.project, "checked")); err != nil {
		t.Errorf("the check wrote nothing in the project: %v", err)
	}
	if _, err := os.Stat(stray); err == nil {
		t.Error("the check wrote outside the project")
	}
	if show := b.mustFloe("job", "show", "inside"); !strings.Contains(show, "in a sandbox") {
		t.Errorf("the receipt does not say where the check ran:\n%s", show)
	}
	if list := b.mustFloe("agent", "list", "--all", "--json"); strings.Count(list, `"sandbox": "sandboxed"`) != 3 {
		t.Errorf("not all of the job's agents are in a sandbox:\n%s", list)
	}

	// Nothing of it is typed into the agent outside, whoever asks.
	b.mustFloe("agent", "prompt", leader, "give 1:1")
	// What floe tells the leader of its job can have scrolled the line away by now.
	if line := b.mustFloe("wait-output", "-t", leader, "--scrollback", "--match", "gave=", "--timeout", "30s"); strings.Contains(line, "gave=0") {
		t.Errorf("a task was given across the line: %q", line)
	}
	if screen := b.screen(); strings.Contains(screen, "got:") {
		t.Errorf("the agent outside was typed something:\n%s", screen)
	}

	// Outside, the project has a sandbox now, so a job that would run outside it has to say so.
	plain := filepath.Join(b.project, "outside.yaml")
	if err := os.WriteFile(plain, []byte("job: outside\ngoal: x\ntasks:\n  one:\n    agent: /bin/sh agent.sh\n    prompt: do it\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := b.floeAt(b.project, b.env, "", "job", "apply", plain); r.code == 0 || !strings.Contains(r.stderr, "--outside") {
		t.Errorf("a job outside, in a project with a sandbox: %+v", r)
	}
	if r := b.floeAt(b.project, b.env, "", "job", "apply", "--outside", plain); r.code != 0 {
		t.Errorf("with --outside: %+v", r)
	}
	// And one that was in a sandbox never runs outside under its name.
	if r := b.floeAt(b.project, b.env, "", "job", "apply", "--outside", filepath.Join(b.project, "job.yaml")); r.code == 0 || !strings.Contains(r.stderr, "stays so") {
		t.Errorf("the sandboxed job, outside: %+v", r)
	}
}
