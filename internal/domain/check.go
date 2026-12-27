package domain

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"
)

// MaxCheckTime is how long a check may run before floe ends it.
const MaxCheckTime = 30 * time.Minute

// maxCheckOutput bounds what is kept of the end of a check's output.
const maxCheckOutput = 4000

// CheckID numbers the runs of checks. Each run has its own, so that what comes of one
// that nobody waits for any more is not taken for another's.
type CheckID int

// Check is a run of a shell command that a task or a job has to pass.
type Check struct {
	ID CheckID
	// Job is the one that it is for, or that its task is part of.
	Job     JobID
	Command string
	Dir     string
}

// CheckEnd is what came of a run of a check.
type CheckEnd struct {
	ID      CheckID
	Failure CheckFailure
}

// CheckFailure is how a check failed. It is zero if it did not.
type CheckFailure struct {
	// How goes on from "the check failed", such as "with exit code 1".
	How string
	// Output is the end of what it printed.
	Output string
}

// Failed reports whether it did.
func (f CheckFailure) Failed() bool { return f != CheckFailure{} }

func (f CheckFailure) clean() CheckFailure {
	if !f.Failed() {
		return f
	}
	return CheckFailure{How: cmp.Or(CleanAgentText(f.How, maxAgentMessage), "for a reason that is not known"), Output: CleanOutput(f.Output)}
}

// CheckState is how far the check of a job is.
type CheckState int

const (
	// CheckDue is one that runs once all tasks are done.
	CheckDue CheckState = iota
	CheckRunning
	CheckFailed
	// CheckOver is one that passed, or that is not to run as the job was done before
	// floe ran any.
	CheckOver
)

// checked reports whether nothing is to come of the job's check any more.
func (j Job) checked() bool { return j.Check == "" || j.CheckState == CheckOver }

// Checking reports whether all tasks are done, and the job is once its check passes.
func (j Job) Checking() bool {
	return j.AllDone() && !j.checked() && j.CheckState != CheckFailed
}

// FailedCheck reports whether all tasks are done, but the job's check failed.
func (j Job) FailedCheck() bool { return j.AllDone() && !j.checked() && j.CheckState == CheckFailed }

// Over reports whether all tasks are done and what comes of the job's check is known.
func (j Job) Over() bool { return j.AllDone() && !j.Checking() }

// Finished reports whether all tasks are done and the job's check passed, if it has one.
func (j Job) Finished() bool { return j.AllDone() && j.checked() }

// ToCheck returns the checks that have to be running now. Those of jobs whose tasks
// are all done begin with this, and begun is set if any did.
func (js *Jobs) ToCheck() (checks []Check, begun bool) {
	for _, t := range js.tasks {
		if t.State == TaskChecking {
			job, _ := js.Job(t.Job)
			checks = append(checks, Check{ID: t.CheckID, Job: t.Job, Command: t.Check, Dir: cmp.Or(t.Dir, job.Dir)})
		}
	}
	for i := range js.jobs {
		j := &js.jobs[i]
		// This is asked after all that happens, so what is quick to tell comes first.
		if j.checked() || j.CheckState == CheckFailed || !js.whole(*j).Checking() {
			continue
		}
		if j.CheckState == CheckDue {
			j.CheckState, j.CheckID, begun = CheckRunning, js.newCheck(), true
		}
		checks = append(checks, Check{ID: j.CheckID, Job: j.ID, Command: j.Check, Dir: j.Dir})
	}
	return checks, begun
}

func (js *Jobs) newCheck() CheckID {
	js.lastCheck++
	return js.lastCheck
}

// Checked takes what came of a check, and reports false if that does not count any
// more: what it was for was dropped, given again, changed or said to be done anew.
func (js *Jobs) Checked(id CheckID, failure CheckFailure, now time.Time) bool {
	if id == 0 {
		return false
	}
	failure = failure.clean()
	if i := slices.IndexFunc(js.tasks, func(t Task) bool { return t.State == TaskChecking && t.CheckID == id }); i >= 0 {
		t := &js.tasks[i]
		if !failure.Failed() {
			t.to(TaskDone, t.Report, now)
			t.Failure = CheckFailure{}
			return true
		}
		t.Failure = failure
		switch again := t.tryAgain(); {
		case !again:
			t.to(TaskStopped, t.checkFailed(), now)
		case t.Agent.Pane == 0:
			t.to(TaskStopped, t.checkFailed()+", and the window of its agent is closed", now)
		default:
			t.to(TaskWorking, "", now)
			t.Untold = true
		}
		return true
	}
	i := slices.IndexFunc(js.jobs, func(j Job) bool { return j.CheckID == id && js.whole(j).Checking() })
	if i < 0 {
		return false
	}
	j := &js.jobs[i]
	j.CheckState, j.Failure, j.Told = CheckOver, failure, false
	if failure.Failed() {
		j.CheckState = CheckFailed
	}
	return true
}

// checkAnew has a job's check run once all of its tasks are done, also if it ran before.
func (j *Job) checkAnew() {
	j.CheckState, j.CheckID, j.Failure, j.Told = CheckDue, 0, CheckFailure{}, false
}

// tryAgain counts a failed try of a task, and reports whether its Retry allows another.
func (t *Task) tryAgain() bool {
	t.Tries++
	return t.Tries <= t.Retry.Max()
}

// TriesLeft is how often the task can still be tried.
func (t Task) TriesLeft() int { return max(t.Retry.Max()-t.Tries+1, 0) }

// ToldFailure says that the agent of a task knows how its check failed, if that is
// still the last time that it did.
func (js *Jobs) ToldFailure(told Task) {
	if t := js.at(told.ID); t != nil && t.Tries == told.Tries {
		t.Untold = false
	}
}

// escapes are what a terminal takes for commands rather than text. Those that set a
// title or the like go up to their end, or to that of the line if it was cut off.
var escapes = regexp.MustCompile(`(?:\x1b\[|\x{9b})[0-?]*[ -/]*[@-~]?|(?:\x1b[\]PX^_]|[\x{90}\x{98}\x{9d}-\x{9f}])[^\x07\x1b\x{9c}\n]*(?:\x07|\x1b\\|\x{9c})?|\x1b[ -/]*[0-~]?`)

// CleanOutput is the end of what a program printed as plain text, without what only a
// terminal understands. Of a line that was written over, as progress is, the last is kept.
func CleanOutput(s string) string {
	s = escapes.ReplaceAllString(strings.ToValidUTF8(s, ""), "")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, "\r")
		lines[i] = strings.TrimRight(strings.Map(func(r rune) rune {
			if hidden(r) || directs(r) {
				return -1
			}
			return r
		}, l[strings.LastIndexByte(l, '\r')+1:]), " \t")
	}
	s = strings.Trim(strings.Join(lines, "\n"), "\n")
	r := []rune(s)
	if len(r) <= maxCheckOutput {
		return s
	}
	r = r[len(r)-maxCheckOutput+2:]
	// Rather a line less than half of one, unless that is most of it.
	if at := slices.Index(r, '\n'); at >= 0 && at < len(r)/2 {
		r = r[at+1:]
	}
	return "…\n" + string(r)
}

// directs reports whether r has text around it run the other way, which can make it read
// as something else.
func directs(r rune) bool { return r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 }
