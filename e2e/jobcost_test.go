package e2e

import (
	"regexp"
	"strings"
	"testing"
)

const costJob = `job: csv-export
goal: People can download any report
tasks:
  button:
    agent: SLOW
    after: [api]
    prompt: Add the button
  api:
    agent: WORKER
    prompt: Add the endpoint
`

func TestALeaderIsToldWhatItsJobHasGrownTo(t *testing.T) {
	t.Parallel()
	state, runtime := t.TempDir(), runtimeDir(t)
	tm := launchWith(t, options{w: 140, h: 40, state: state, runtime: runtime})
	tm.waitPrompts(1)
	tm.typeLine(unechoedAgent(t))
	tm.waitFor("fake agent ready")
	tm.mustFloe("rename-window", "-t", "1:1", "export")
	// The agent of button never says that it is done, so the job stays open.
	programs := []string{"WORKER", taskAgent(t), "SLOW", fakeAgent(t)}
	if r := tm.floeIn(1, "job", "apply", jobFile(t, costJob, programs...), "--lead"); r.code != 0 ||
		!regexp.MustCompile(`\nSo far: began with 2 tasks and has 2, in 2 agents, over \d+s\n`).MatchString(r.stdout) {
		t.Fatalf("apply: %+v", r)
	}
	// What the leader is told wraps in its window.
	told := func() string {
		return strings.ReplaceAll(tm.mustFloe("read", "-t", "1:1", "--scrollback"), "\n", "")
	}
	tm.waitUntil("the leader to hear of api", func(string) bool {
		return strings.Contains(told(), `1 of the 2 tasks of the job "csv-export" are done.`)
	})
	if s := told(); strings.Contains(s, "This job began") || !strings.Contains(s, "Keep to your plan: a fix goes back to its author") {
		t.Errorf("a job that is as it began was told:\n%s", s)
	}

	// A fix goes to the agent that did the work, which is no new agent.
	if r := tm.floeIn(1, "task", "give", "1:3", "Close the file", "--name", "fix"); r.code != 0 {
		t.Fatalf("give: %+v", r)
	}
	grew := regexp.MustCompile(`2 of the 3 tasks of the job "csv-export" are done. (got: )?This job began with 2 tasks and has 3, in 2 agents, over \d+[sm]\.`)
	tm.waitUntil("the leader to hear that the job grew", func(string) bool { return grew.MatchString(told()) })

	// Two more tasks, each with a new agent.
	more := costJob + "  docs:\n    agent: WORKER\n    prompt: Write them\n  review:\n    agent: WORKER\n    prompt: Read it\n"
	if r := tm.floeIn(1, "job", "apply", jobFile(t, more, programs...)); r.code != 0 || !strings.HasPrefix(r.stdout, "The job \"csv-export\" is updated: added docs, review.\n") {
		t.Fatalf("the leader adds tasks: %+v", r)
	}
	again := regexp.MustCompile(`4 of the 5 tasks of the job "csv-export" are done. (got: )?This job began with 2 tasks and has 5, in 4 agents, over \d+[sm]\.`)
	tm.waitUntil("the leader to hear what the job has now", func(string) bool { return again.MatchString(told()) })

	soFar := regexp.MustCompile(`\nSo far: began with 2 tasks and has 5, in 4 agents, over \d+[sm]\n`)
	if show := tm.mustFloe("job", "show", "csv-export"); !soFar.MatchString(show) {
		t.Errorf("show:\n%s", show)
	}
	cost := regexp.MustCompile(`"cost": \{\s+"planned_tasks": 2,\s+"tasks": 5,\s+"dropped": 0,\s+"agents": 4,\s+"given_again": 0,\s+"seconds": \d+\s+\}`)
	if list := tm.mustFloe("job", "list", "--json"); !cost.MatchString(list) {
		t.Errorf("the list has:\n%s", list)
	}
	tm.killServer()
	tm.waitExit()

	back := launchWith(t, options{w: 140, h: 40, state: state, runtime: runtime})
	back.waitPrompts(1)
	if show := back.mustFloe("job", "show", "csv-export"); !soFar.MatchString(show) {
		t.Errorf("after a restart:\n%s", show)
	}
}
