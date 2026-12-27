package domain

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
)

// JobID numbers jobs in the order they were given, for as long as they are kept.
type JobID int

// JobState is how far a job has come.
type JobState int

const (
	// JobWaiting is a job its agent has not been given yet.
	JobWaiting JobState = iota
	// JobWorking is a job its agent has been given.
	JobWorking
	// JobStuck is one whose agent says it cannot go on.
	JobStuck
	// JobStopped is one that ended without its agent saying it is done. Floe
	// does not know that it is, so nothing that waits for it goes on.
	JobStopped
	// JobDone is one whose agent says it is done.
	JobDone
)

var jobStates = map[JobState]string{
	JobWaiting: "waiting", JobWorking: "working", JobStuck: "stuck", JobStopped: "stopped", JobDone: "done",
}

func (s JobState) String() string { return jobStates[s] }

// ParseJobState is the inverse of String.
func ParseJobState(s string) (JobState, error) {
	for state, name := range jobStates {
		if name == s {
			return state, nil
		}
	}
	return 0, fmt.Errorf("unknown job state %q", s)
}

const (
	maxJobName = 40
	// maxJobs bounds what is kept of jobs that are over.
	maxJobs = 200
)

// Party is an agent's window that has to do with a job. The zero Party is the
// user.
type Party struct {
	// Pane is 0 once the window has closed.
	Pane PaneID
	// Name, Session and Window are what the window was last called.
	Name    string
	Session string
	Window  WindowID
}

// IsUser reports whether it is no agent.
func (p Party) IsUser() bool { return p == Party{} }

// Target names the window for the CLI, as WindowInfo.Target does, or is "" once
// it has closed.
func (p Party) Target() string {
	if p.Pane == 0 {
		return ""
	}
	return fmt.Sprintf("%s:%d", p.Session, p.Window)
}

// Job is a piece of work given to an agent, which says itself when it is done.
type Job struct {
	ID   JobID
	Name string
	// Task is what the agent is told to do.
	Task  string
	Giver Party
	Agent Party
	// After has the jobs that have to be done first. It is never changed in place, as
	// copies of a job share it.
	After []JobID
	State JobState
	// Since is when the job came to its State.
	Since time.Time
	// Given is when the job was given.
	Given time.Time
	// Begun is when the agent was given the job, or zero.
	Begun time.Time
	// Report is what the agent said once it was done or stuck, or why the job
	// stopped.
	Report string
	// Reminded is set once the agent was told that the job is still open.
	Reminded bool
	// Heard is set once whoever gave the job knows of its State.
	Heard bool
	// NeedsYou is set while the job's agent waits for an answer. It is worked out
	// for whoever lists jobs, and not kept.
	NeedsYou bool
	// Quiet is set like NeedsYou, while floe cannot tell whether the agent is done or
	// waits for an answer.
	Quiet bool
}

// Over reports whether the agent has nothing more to do for the job.
func (j Job) Over() bool { return j.State == JobDone || j.State == JobStopped }

// Settled reports whether there is nothing left for anyone to do or decide: the
// job is done, or it stopped and whoever gave it knows or is gone. The user never
// is, but has nothing to decide once the job's window has closed as well.
func (j Job) Settled() bool {
	switch {
	case j.State != JobStopped:
		return j.State == JobDone
	case j.Giver.IsUser():
		return j.Heard || j.Agent.Pane == 0
	}
	return j.Heard || j.Giver.Pane == 0
}

// Equal reports whether nothing about the job differs.
func (j Job) Equal(o Job) bool { return reflect.DeepEqual(j, o) }

// WaitsFor returns those of all that have to be done first and are not.
func (j Job) WaitsFor(all []Job) []Job {
	var out []Job
	for _, id := range j.After {
		i := slices.IndexFunc(all, func(o Job) bool { return o.ID == id })
		if i >= 0 && all[i].State != JobDone {
			out = append(out, all[i])
		}
	}
	return out
}

// Status is State for people, or "needs you" or "quiet".
func (j Job) Status() string {
	switch {
	case j.NeedsYou:
		return "needs you"
	case j.Quiet:
		return "quiet"
	}
	return j.State.String()
}

// ErrJobDropped ends a wait for a job that is no more.
var ErrJobDropped = errors.New("the job was dropped")

// Jobs are the jobs given to agents and the rules for them. It knows windows
// only by their panes, and not what their agents do.
type Jobs struct {
	jobs []Job // oldest first
	last JobID
	// handed is the job that each agent was last given to work on. Only that one
	// can be meant by what the agent does, or says without naming a job. It stays
	// when the job is dropped, as the agent still works on that and not on an older one.
	handed map[PaneID]JobID
}

// List returns all jobs, oldest first.
func (js *Jobs) List() []Job { return slices.Clone(js.jobs) }

// Open reports whether there is any job that something is still to come of.
func (js *Jobs) Open() bool {
	return slices.ContainsFunc(js.jobs, func(j Job) bool { return !j.Over() || !j.Heard && j.Giver.Pane != 0 })
}

// Restore replaces all jobs with those of an earlier run. What was not over
// then has stopped, as nobody knows how far it got, and nobody is told of it.
func (js *Jobs) Restore(saved []Job, now time.Time) {
	js.jobs = slices.Clone(saved)
	js.handed = make(map[PaneID]JobID)
	begun := make(map[PaneID]time.Time)
	for i := range js.jobs {
		j := &js.jobs[i]
		js.last = max(js.last, j.ID)
		if pane := j.Agent.Pane; pane != 0 && !j.Begun.IsZero() && !j.Begun.Before(begun[pane]) {
			js.handed[pane], begun[pane] = j.ID, j.Begun
		}
		switch j.State {
		case JobWaiting, JobWorking:
			j.to(JobStopped, "floe was restarted", now)
		case JobStuck:
			j.to(JobStopped, "floe was restarted while it was stuck: "+j.Report, now)
		}
		j.Heard = true
	}
}

func (j *Job) to(state JobState, report string, now time.Time) {
	j.State, j.Report, j.Since, j.Heard, j.Reminded = state, report, now, false, false
}

// Give adds a job that is still to be handed to its agent. after names the jobs
// that have to be done first. A job takes the place of one of the same
// name from the same giver that is stuck or stopped, also for those waiting for it.
func (js *Jobs) Give(j Job, after []string, now time.Time) (Job, error) {
	j.Name = CleanAgentText(j.Name, maxJobName)
	j.Task = CleanAnswer(j.Task)
	switch {
	case j.Name == "":
		return Job{}, errors.New("the job needs a name")
	case j.Task == "":
		return Job{}, errors.New("the job's task is empty")
	case !j.Giver.IsUser() && j.Giver.Pane == j.Agent.Pane:
		return Job{}, errors.New("an agent cannot give itself a job")
	}
	if !j.Giver.IsUser() {
		if own, ok := js.working(j.Giver.Pane); ok {
			return Job{}, fmt.Errorf("an agent cannot give jobs while it works on one, which is %q: do it yourself, or say what is missing with floe job stuck", own.Name)
		}
	}
	old, replaces := js.open(j.Name, j.Giver)
	if replaces && old.State != JobStuck && old.State != JobStopped {
		return Job{}, fmt.Errorf("there is a job %q already, which is %s: pick another name, or run floe job drop %q first", j.Name, old.State, j.Name)
	}
	j.After = nil
	for _, name := range after {
		first, err := js.Find(name, j.Giver.Pane)
		switch {
		case err != nil:
			return Job{}, err
		case replaces && (first.ID == old.ID || js.waitsFor(first, old.ID)):
			return Job{}, fmt.Errorf("%q cannot wait for %q, which waits for it", j.Name, name)
		case !slices.Contains(j.After, first.ID):
			j.After = append(j.After, first.ID)
		}
	}
	js.last++
	j.ID, j.State, j.Since, j.Begun = js.last, JobWaiting, now, time.Time{}
	j.Given = now
	if replaces {
		js.remove(old.ID)
		for i := range js.jobs {
			if at := slices.Index(js.jobs[i].After, old.ID); at >= 0 {
				js.jobs[i].After = slices.Clone(js.jobs[i].After)
				js.jobs[i].After[at] = j.ID
			}
		}
	}
	js.jobs = append(js.jobs, j)
	js.prune()
	return j, nil
}

// open finds a giver's job of that name that is not done.
func (js *Jobs) open(name string, giver Party) (Job, bool) {
	for _, j := range slices.Backward(js.jobs) {
		if j.Name == name && j.State != JobDone && js.sameGiver(j.Giver, giver) {
			return j, true
		}
	}
	return Job{}, false
}

func (js *Jobs) sameGiver(a, b Party) bool {
	if a.IsUser() || b.IsUser() {
		return a.IsUser() && b.IsUser()
	}
	return a.Pane != 0 && a.Pane == b.Pane
}

func (js *Jobs) working(pane PaneID) (Job, bool) {
	i := slices.IndexFunc(js.jobs, func(j Job) bool { return j.Agent.Pane == pane && j.State == JobWorking })
	if i < 0 {
		return Job{}, false
	}
	return js.jobs[i], true
}

// Working reports whether the agent in pane has a job that it works on.
func (js *Jobs) Working(pane PaneID) bool {
	_, ok := js.working(pane)
	return ok
}

func (js *Jobs) waitsFor(j Job, id JobID) bool {
	return slices.ContainsFunc(j.After, func(first JobID) bool {
		next, ok := js.Job(first)
		return first == id || ok && js.waitsFor(next, id)
	})
}

// Job returns the job with an ID.
func (js *Jobs) Job(id JobID) (Job, bool) {
	if j := js.at(id); j != nil {
		return *j, true
	}
	return Job{}, false
}

func (js *Jobs) at(id JobID) *Job {
	i := slices.IndexFunc(js.jobs, func(j Job) bool { return j.ID == id })
	if i < 0 {
		return nil
	}
	return &js.jobs[i]
}

// Find returns the newest job of that name, first of those that the agent in
// pane from gave, then of those that came from whoever gave it its own. Two
// agents may each have given one a name such as "tests".
func (js *Jobs) Find(name string, from PaneID) (Job, error) {
	near := func(j Job) int {
		switch {
		case from == 0:
			return 0
		case j.Giver.Pane == from:
			return 2
		case slices.ContainsFunc(js.jobs, func(own Job) bool {
			return own.Agent.Pane == from && js.sameGiver(own.Giver, j.Giver)
		}):
			return 1
		}
		return 0
	}
	var best Job
	for _, j := range js.jobs {
		if j.Name == name && (best.ID == 0 || near(j) >= near(best)) {
			best = j
		}
	}
	if best.ID == 0 {
		return Job{}, fmt.Errorf("there is no job %q: floe job list shows those there are", name)
	}
	return best, nil
}

// Next returns the job to hand to the agent in pane, if it is free for one.
func (js *Jobs) Next(pane PaneID) (Job, bool) {
	if _, busy := js.working(pane); busy {
		return Job{}, false
	}
	for _, j := range js.jobs {
		if j.Agent.Pane == pane && j.State == JobWaiting && !js.held(j) {
			return j, true
		}
	}
	return Job{}, false
}

// held reports whether a waiting job has to go on waiting: until those before
// it are done, and while its agent left another unfinished since it was given.
// One given after that shows that someone has decided to go on.
func (js *Jobs) held(j Job) bool {
	if len(j.WaitsFor(js.jobs)) > 0 {
		return true
	}
	return slices.ContainsFunc(js.jobs, func(o Job) bool {
		return o.Agent.Pane == j.Agent.Pane && (o.State == JobStuck || o.State == JobStopped) && o.Since.After(j.Since)
	})
}

// Begin says the agent was handed the job.
func (js *Jobs) Begin(id JobID, now time.Time) {
	if j := js.at(id); j != nil && j.State == JobWaiting {
		j.to(JobWorking, "", now)
		j.Begun = now
		if js.handed == nil {
			js.handed = make(map[PaneID]JobID)
		}
		js.handed[j.Agent.Pane] = id
	}
}

// Resume says that the agent of a stuck job works again, as someone helped it. It
// reports false if the agent was handed another job since, and works on that.
func (js *Jobs) Resume(id JobID, now time.Time) bool {
	j := js.at(id)
	if j == nil || j.State != JobStuck || js.handed[j.Agent.Pane] != id {
		return false
	}
	j.to(JobWorking, "", now)
	return true
}

// Remind says the agent was told that the job is still open.
func (js *Jobs) Remind(id JobID) {
	if j := js.at(id); j != nil {
		j.Reminded = true
	}
}

// Stop ends a job without its agent having said that it is done.
func (js *Jobs) Stop(id JobID, why string, now time.Time) {
	if j := js.at(id); j != nil && j.State != JobDone && j.State != JobStopped {
		j.to(JobStopped, CleanAnswer(why), now)
	}
}

// Finish takes the word of the agent in pane that its job is done or that it is
// stuck. One that stopped, or was stuck, can still be done. Without a name it is
// the job that the agent was last handed.
func (js *Jobs) Finish(pane PaneID, name string, state JobState, report string, now time.Time) (Job, error) {
	report = CleanAnswer(report)
	switch {
	case state != JobDone && state != JobStuck:
		return Job{}, fmt.Errorf("an agent cannot say that its job is %s", state)
	case report == "" && state == JobDone:
		return Job{}, errors.New("the report is empty: say what you did, and what whoever goes on needs to know")
	case report == "":
		return Job{}, errors.New("say why you are stuck")
	}
	own, err := js.meant(pane, name)
	if err != nil {
		return Job{}, err
	}
	j := js.at(own.ID)
	j.to(state, report, now)
	return *j, nil
}

// meant finds the job that the agent in pane says something of.
func (js *Jobs) meant(pane PaneID, name string) (Job, error) {
	var open []Job // begun and not done, the newest first
	for _, j := range slices.Backward(js.jobs) {
		if pane == 0 || j.Agent.Pane != pane || j.State == JobDone {
			continue
		}
		switch {
		case !j.Begun.IsZero():
			if name != "" && j.Name == name || name == "" && js.handed[pane] == j.ID {
				return j, nil
			}
			open = append(open, j)
		case name != "" && j.Name == name:
			return Job{}, fmt.Errorf("the job %q has not begun", name)
		}
	}
	switch {
	case name != "":
		return Job{}, fmt.Errorf("this window's agent has no job %q that is not done", name)
	case len(open) == 0:
		return Job{}, errors.New("this window's agent has no job that is not done")
	}
	return Job{}, fmt.Errorf("the job this window's agent was last given is done or was dropped. If you mean the one before, which is %s, name it: floe job done --job %s \"REPORT\"",
		open[0].State, shellQuote(open[0].Name))
}

// Drop forgets a job. The agent in pane from can drop only those it gave.
func (js *Jobs) Drop(name string, from Party) (Job, error) {
	j, err := js.Find(name, from.Pane)
	if err != nil {
		return Job{}, err
	}
	if !from.IsUser() && !js.sameGiver(j.Giver, from) {
		return Job{}, fmt.Errorf("only whoever gave the job %q can drop it", name)
	}
	if j.State != JobDone {
		for _, o := range js.jobs {
			if slices.Contains(o.After, j.ID) && o.State == JobWaiting {
				return Job{}, fmt.Errorf("the job %q waits for %q: drop that first", o.Name, name)
			}
		}
	}
	js.remove(j.ID)
	return j, nil
}

func (js *Jobs) remove(id JobID) {
	js.jobs = slices.DeleteFunc(js.jobs, func(j Job) bool { return j.ID == id })
}

// Hear says that whoever gave the job knows of its state since then.
func (js *Jobs) Hear(id JobID, since time.Time) {
	if j := js.at(id); j != nil && j.Since.Equal(since) {
		j.Heard = true
	}
}

// News returns the jobs that the agent in pane gave and has yet to be told of.
func (js *Jobs) News(pane PaneID) []Job {
	var out []Job
	for _, j := range js.jobs {
		if j.Giver.Pane == pane && !j.Heard && (j.Over() || j.State == JobStuck) {
			out = append(out, j)
		}
	}
	return out
}

// Crew is the jobs that one giver has given and that belong together, in the
// order they were given.
type Crew struct {
	// Lead gave the jobs. It is the user if zero.
	Lead Party
	Jobs []Job
}

// Done counts the jobs that are done.
func (c Crew) Done() int {
	n := 0
	for _, j := range c.Jobs {
		if j.State == JobDone {
			n++
		}
	}
	return n
}

// Settled reports whether every job is.
func (c Crew) Settled() bool {
	return !slices.ContainsFunc(c.Jobs, func(j Job) bool { return !j.Settled() })
}

// Crews puts jobs that belong together together, the oldest first. What a giver
// gives once all it gave before is settled is the start of something new.
func Crews(jobs []Job) []Crew {
	var out []Crew
	last := make(map[Party]int)
	jobs = slices.Clone(jobs)
	slices.SortFunc(jobs, func(a, b Job) int { return int(a.ID - b.ID) })
	for _, j := range jobs {
		// A window can be renamed, and has nothing but its name once it is closed.
		who := j.Giver
		if who.Pane != 0 {
			who = Party{Pane: who.Pane}
		}
		i, ok := last[who]
		if !ok || !slices.ContainsFunc(out[i].Jobs, func(o Job) bool { return !o.Settled() || o.Since.After(j.Given) }) {
			i = len(out)
			last[who] = i
			out = append(out, Crew{Lead: j.Giver})
		}
		out[i].Jobs = append(out[i].Jobs, j)
	}
	return out
}

// Rename has the parties called what call says their windows are called now.
func (js *Jobs) Rename(call func(PaneID) (Party, bool)) {
	for i := range js.jobs {
		for _, p := range []*Party{&js.jobs[i].Giver, &js.jobs[i].Agent} {
			if now, ok := call(p.Pane); ok && p.Pane != 0 {
				*p = now
			}
		}
	}
}

// Closed says that the window with pane has closed.
func (js *Jobs) Closed(pane PaneID, now time.Time) {
	delete(js.handed, pane)
	for i := range js.jobs {
		j := &js.jobs[i]
		if j.Agent.Pane == pane {
			js.Stop(j.ID, "its agent's window was closed", now)
			j.Agent.Pane = 0
		}
		if j.Giver.Pane == pane {
			j.Giver.Pane = 0
		}
	}
}

// prune forgets the oldest jobs that are over and that nothing waits for.
func (js *Jobs) prune() {
	for i := 0; len(js.jobs) > maxJobs && i < len(js.jobs); {
		j := js.jobs[i]
		if !j.Over() || slices.ContainsFunc(js.jobs, func(o Job) bool { return slices.Contains(o.After, j.ID) && !o.Over() }) {
			i++
			continue
		}
		js.jobs = slices.Delete(js.jobs, i, i+1)
	}
}

// maxTold bounds how much of a report floe types into another agent.
const maxTold = 4000

// quoted marks text from an agent as that, so that it does not pass for floe's
// or the user's words. more is the command that prints all of it.
func quoted(text, more string) string {
	cut := ""
	if r := []rune(text); len(r) > maxTold {
		text, cut = string(r[:maxTold]), "\n(cut short; all of it: "+more+")"
	}
	return "> " + strings.ReplaceAll(text, "\n", "\n> ") + cut
}

// Brief is what floe types into an agent to hand it a job.
func (js *Jobs) Brief(j Job) string {
	var b strings.Builder
	from := "the user"
	if !j.Giver.IsUser() {
		from = "the agent in " + j.Giver.Name + " and not the user"
	}
	fmt.Fprintf(&b, "[floe] Your job %q, from %s:\n\n%s\n", j.Name, from, j.Task)
	for _, id := range j.After {
		first, ok := js.Job(id)
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "\nWhat came before it, %q by %s, reported:\n%s\n", first.Name, first.Agent.Name, quoted(first.Report, "floe job show "+shellQuote(first.Name)))
	}
	b.WriteString("\n" + endings)
	return b.String()
}

const endings = `When it is finished, run: floe job done "REPORT"
If you cannot go on, run: floe job stuck "WHY"`

// Reminder is what floe types into an agent that rests with its job open.
func (js *Jobs) Reminder(j Job) string {
	return fmt.Sprintf("[floe] Your job %q is still open. Go on with it if there is more to do; floe job show %s prints it.\n%s",
		j.Name, shellQuote(j.Name), endings)
}

// Tidings is what floe types into the agent in pane about the jobs it gave.
func (js *Jobs) Tidings(pane PaneID, news []Job) string {
	var b strings.Builder
	for i, j := range news {
		if i == 0 {
			b.WriteString("[floe] ")
		} else {
			b.WriteString("\n")
		}
		more := "floe job show " + shellQuote(j.Name)
		switch j.State {
		case JobDone:
			fmt.Fprintf(&b, "The job %q you gave %s is done. It reported:\n%s\n", j.Name, j.Agent.Name, quoted(j.Report, more))
		case JobStuck:
			fmt.Fprintf(&b, "The job %q you gave %s is stuck. It said:\n%s\nTo help it, run: floe agent prompt %s \"ANSWER\"\n", j.Name, j.Agent.Name, quoted(j.Report, more), shellQuote(j.Agent.Target()))
		default:
			fmt.Fprintf(&b, "The job %q you gave %s stopped, and may not be done: %s.\n", j.Name, j.Agent.Name, strings.TrimSuffix(j.Report, "."))
		}
		for _, o := range js.jobs {
			if j.State != JobDone && slices.Contains(o.After, j.ID) && o.State == JobWaiting {
				fmt.Fprintf(&b, "%q waits for it.\n", o.Name)
			}
		}
	}
	for _, c := range slices.Backward(Crews(js.jobs)) {
		if c.Lead.Pane == pane {
			fmt.Fprintf(&b, "\n%d of the %d jobs you gave are done.", c.Done(), len(c.Jobs))
			break
		}
	}
	return b.String()
}

// shellQuote quotes s for a shell if it has to be.
func shellQuote(s string) string {
	if s != "" && !strings.ContainsFunc(s, func(r rune) bool {
		return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:", r)
	}) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
