package domain

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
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
	// Ran is set if the check ran to its end, and so said itself whether it passed.
	Ran bool
	// Run is what whoever ran it kept of it.
	Run CheckRun
}

// CheckFailure is how a check failed. It is zero if it did not.
type CheckFailure struct {
	// How goes on from "the check failed", such as "with exit code 1".
	How string
	// Output is the end of what it printed.
	Output string
	// Scope is set if no command failed: floe looked at what a task changed, and Output
	// has the paths that it may not change, or what git said.
	Scope bool
	// Review is set if not the task's check failed, but the command of a finding of its
	// reviewer, which is the last of the task's Reviews.
	Review bool
}

// Failed reports whether it did.
func (f CheckFailure) Failed() bool { return f != CheckFailure{} }

func (f CheckFailure) clean() CheckFailure {
	if !f.Failed() {
		return f
	}
	return CheckFailure{How: cmp.Or(CleanAgentText(f.How, maxAgentMessage), "for a reason that is not known"), Output: CleanOutput(f.Output), Scope: f.Scope, Review: f.Review}
}

// CheckState is how far the check of a job's criterion is.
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

// checked reports whether nothing is to come of the job's checks any more.
func (j Job) checked() bool {
	return !slices.ContainsFunc(j.Criteria, func(c Criterion) bool { return c.Check != "" && c.State != CheckOver })
}

// Checking reports whether all tasks are done, and the job is once its checks have passed.
func (j Job) Checking() bool { return j.AllDone() && j.pending() >= 0 }

// FailedCheck reports whether all tasks are done and every check ran, but not all passed.
func (j Job) FailedCheck() bool { return j.AllDone() && j.pending() < 0 && !j.checked() }

// Over reports whether all tasks are done and what comes of the job's check is known.
func (j Job) Over() bool { return j.AllDone() && !j.Checking() }

// Finished reports whether all tasks are done and the job's check passed, if it has one.
func (j Job) Finished() bool { return j.AllDone() && j.checked() }

// ToCheck returns the checks that have to be running now. Those of jobs whose tasks
// are all done begin with this, and begun is set if any did.
func (js *Jobs) ToCheck() (checks []Check, begun bool) {
	for _, t := range js.tasks {
		if t.State == TaskChecking && !t.Scoping {
			job, _ := js.Job(t.Job)
			checks = append(checks, Check{ID: t.CheckID, Job: t.Job, Command: t.Check, Dir: cmp.Or(t.Dir, job.Dir)})
		}
		if t.State == TaskReviewing && t.Round.Phase == ReviewRunning {
			checks = append(checks, Check{ID: t.CheckID, Job: t.Job, Command: t.Round.Finding.Command, Dir: t.Round.Proof})
		}
	}
	for i := range js.jobs {
		j := &js.jobs[i]
		// This is asked after all that happens, so what is quick to tell comes first.
		at := j.pending()
		if at < 0 || !js.whole(*j).AllDone() {
			continue
		}
		if j.Criteria[at].State == CheckDue {
			j.setCriterion(at, CheckRunning, CheckFailure{})
			j.CheckID, begun = js.newCheck(), true
		}
		checks = append(checks, Check{ID: j.CheckID, Job: j.ID, Command: j.Criteria[at].Check, Dir: j.Dir})
	}
	return checks, begun
}

func (js *Jobs) newCheck() CheckID {
	js.lastCheck++
	return js.lastCheck
}

// Checked takes what came of a check, and reports false if that does not count any
// more: what it was for was dropped, given again, changed or said to be done anew.
func (js *Jobs) Checked(end CheckEnd, now time.Time) bool {
	id := end.ID
	if id == 0 {
		return false
	}
	failure := end.Failure.clean()
	if i := slices.IndexFunc(js.tasks, func(t Task) bool {
		return t.State == TaskReviewing && t.Round.Phase == ReviewRunning && t.CheckID == id
	}); i >= 0 {
		js.proven(&js.tasks[i], end, failure, now)
		return true
	}
	if i := slices.IndexFunc(js.tasks, func(t Task) bool { return t.State == TaskChecking && !t.Scoping && t.CheckID == id }); i >= 0 {
		t := &js.tasks[i]
		t.Run = end.Run.clean()
		switch {
		// What the check left is told from the agent's work now, also for the next time.
		case failure.Failed() && t.reviewed():
			t.CheckID, t.Scoping, t.Checked, t.Failing, t.Pending = js.newCheck(), true, true, true, failure
			return true
		case failure.Failed():
		case js.scoped(*t):
			t.CheckID, t.Scoping, t.Checked = js.newCheck(), true, true
			return true
		default:
			js.passed(t, now)
			return true
		}
		js.failed(t, failure, now)
		return true
	}
	i := slices.IndexFunc(js.jobs, func(j Job) bool { return j.CheckID == id && j.running() >= 0 && js.whole(j).AllDone() })
	if i < 0 {
		return false
	}
	j := &js.jobs[i]
	state := CheckOver
	if failure.Failed() {
		state = CheckFailed
	}
	at := j.running()
	j.setCriterion(at, state, failure)
	j.Criteria[at].Run = end.Run.clean()
	j.Told = false
	return true
}

func (j Job) running() int {
	return slices.IndexFunc(j.Criteria, func(c Criterion) bool { return c.State == CheckRunning })
}

// checkAnew has a job's checks run once all of its tasks are done, also if they ran before.
// What is kept of how each last went no longer says how the job stands, and goes.
func (j *Job) checkAnew() {
	j.Criteria = slices.Clone(j.Criteria)
	for i := range j.Criteria {
		j.Criteria[i].State, j.Criteria[i].Failure, j.Criteria[i].Run = CheckDue, CheckFailure{}, CheckRun{}
	}
	j.CheckID, j.Told = 0, false
}

// restoreChecks is for a job of an earlier run: a check that was cut off runs again. Had
// none begun though all tasks were done, floe ran no checks then, and runs none now.
func (j *Job) restoreChecks() {
	begun := slices.ContainsFunc(j.Criteria, func(c Criterion) bool { return c.State != CheckDue })
	j.Criteria = slices.Clone(j.Criteria)
	for i := range j.Criteria {
		switch c := &j.Criteria[i]; {
		case c.State == CheckRunning:
			c.State = CheckDue
		case c.State == CheckDue && !begun && j.AllDone():
			c.State = CheckOver
		}
	}
}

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

// PlainOutput is what a program printed as plain text, without what only a terminal
// understands. Of a line that was written over, as progress is, the last is kept.
func PlainOutput(s string) string {
	s = escapes.ReplaceAllString(strings.ToValidUTF8(s, ""), "")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		l = strings.TrimRight(l, "\r")
		lines[i] = strings.TrimRight(visible(l[strings.LastIndexByte(l, '\r')+1:]), " \t")
	}
	return strings.Trim(strings.Join(lines, "\n"), "\n")
}

// CleanOutput is the end of PlainOutput, as much as floe keeps with a job or types to
// an agent.
func CleanOutput(s string) string {
	s = PlainOutput(s)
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

// flags are emoji such as that of Scotland, spelled out in invisible letters.
var flags = regexp.MustCompile(`^\x{1f3f4}[\x{e0030}-\x{e0039}\x{e0061}-\x{e007a}]{3,6}\x{e007f}`)

// visible is a line without what does not show, as that can make it read as something
// else or carry what only an agent sees. What scripts and emoji need stays.
func visible(line string) string {
	var b strings.Builder
	var last rune
	for i := 0; i < len(line); {
		r, size := utf8.DecodeRuneInString(line[i:])
		if r == '\U0001f3f4' {
			size = max(size, len(flags.FindString(line[i:])))
			b.WriteString(line[i : i+size])
			i, last = i+size, r
			continue
		}
		i += size
		switch {
		case hidden(r), r == '\u2028', r == '\u2029':
			continue
		case unicode.Is(unicode.Prepended_Concatenation_Mark, r):
			// These do show, as the sign around the number of a verse does.
		case unicode.Is(unicode.Cf, r) && !(shapes(r) && shaped(last)):
			continue
		}
		b.WriteRune(r)
		last = r
	}
	return b.String()
}

// shapes reports whether r joins or parts what is around it, or says which way it runs.
func shapes(r rune) bool { return r >= '\u200c' && r <= '\u200f' || r == '\u061c' }

// shaped reports whether a rune is of a script or emoji for which that can matter, which
// it does not for Latin letters.
func shaped(r rune) bool { return r > '\u024f' && unicode.In(r, unicode.L, unicode.M, unicode.S) }
