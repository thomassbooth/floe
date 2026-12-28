package domain

import (
	"fmt"
	"slices"
	"time"
)

// Cost is what a job with a name has taken so far, as floe counts it and nobody words
// it. The zero Cost is that of a job that floe counts nothing of.
type Cost struct {
	// Planned is how many tasks the job began with, and Tasks how many it has now.
	Planned, Tasks int
	// Dropped is how many more were dropped, as the receipt lists them.
	Dropped int
	// Agents is how many it has opened or taken in, ever.
	Agents int
	// Regiven is how often one of its tasks was given again under its name, as Task.Past
	// counts it, those of tasks that were dropped since included.
	Regiven int
	// For is how long it has run, until its last task was done.
	For time.Duration
}

// Cost is what the job has taken by now.
func (j Job) Cost(now time.Time) Cost {
	if j.Begun.IsZero() {
		return Cost{}
	}
	until := now
	if j.AllDone() {
		until = j.Begun
		for _, t := range j.Tasks {
			if t.Since.After(until) {
				until = t.Since
			}
		}
	}
	return Cost{
		Planned: j.Planned, Tasks: len(j.Tasks), Dropped: len(j.Dropped) + j.DroppedLost,
		Agents: len(j.Crew), Regiven: j.Regiven, For: max(until.Sub(j.Begun), 0),
	}
}

// Counted reports whether floe counted anything of the job.
func (c Cost) Counted() bool { return c != Cost{} }

// Grown reports whether the job has had more tasks than it began with. Those that were
// dropped count, or dropping one would make room for another.
func (c Cost) Grown() bool { return c.Planned > 0 && c.Tasks+c.Dropped > c.Planned }

// String is the cost in a line, such as "began with 5 tasks and has 29, 3 more dropped,
// in 15 agents, 2 given again, over 3h".
func (c Cost) String() string {
	out := fmt.Sprintf("began with %s and has %d", count(c.Planned, "task"), c.Tasks)
	if c.Planned == 0 {
		out = "has " + count(c.Tasks, "task")
	}
	if c.Dropped > 0 {
		out += fmt.Sprintf(", %d more dropped", c.Dropped)
	}
	out += ", in " + count(c.Agents, "agent")
	if c.Regiven > 0 {
		out += fmt.Sprintf(", %d given again", c.Regiven)
	}
	return out + ", over " + Lasted(c.For)
}

func count(n int, what string) string { return fmt.Sprintf("%d %s", n, what) + plural(n, "", "s") }

// Lasted rounds how long something took down: 40s, 12m, 3h, 2h5m or 4d.
func Lasted(d time.Duration) string {
	switch h, m := int(d.Hours()), int(d.Minutes())%60; {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", m)
	case d >= 24*time.Hour:
		return fmt.Sprintf("%dd", h/24)
	case m == 0:
		return fmt.Sprintf("%dh", h)
	default:
		return fmt.Sprintf("%dh%dm", h, m)
	}
}

// grown is what a leader is told of a job that has more tasks than it began with, or "".
func (j Job) grown(now time.Time) string {
	if c := j.Cost(now); c.Grown() {
		return "This job " + c.String() + "."
	}
	return ""
}

// seat counts an agent that the job opened or took in. One that counts already costs
// nothing, and one whose window has closed still counts. This is the one place where
// the agents of a job are counted.
func (j *Job) seat(agent Party) {
	if j.Name == "" || agent.Pane != 0 && slices.ContainsFunc(j.Crew, func(p Party) bool { return p.Pane == agent.Pane }) {
		return
	}
	j.Crew = append(slices.Clone(j.Crew), agent)
}

// begin starts the count of a job with a name.
func (j *Job) begin(now time.Time) {
	if j.Name != "" && j.Begun.IsZero() {
		j.Begun = now
	}
}

// planned notes how many tasks the job began with, once it has its first.
func (j *Job) planned(tasks int) {
	if j.Name != "" && j.Planned == 0 {
		j.Planned = tasks
	}
}

// recount has a job from before floe counted count from what it has: the tasks that
// are left of it, and their agents.
func (j *Job) recount() {
	if j.Name == "" || !j.Begun.IsZero() || len(j.Tasks) == 0 {
		return
	}
	j.Planned, j.Crew, j.Regiven = len(j.Tasks), nil, 0
	for _, t := range j.Tasks {
		j.Regiven += t.Past.Times
		if given := cmpTime(t.Given, t.Since); j.Begun.IsZero() || given.Before(j.Begun) {
			j.Begun = given
		}
		if !slices.Contains(j.Crew, t.Agent) {
			j.Crew = append(j.Crew, t.Agent)
		}
	}
}

func cmpTime(a, b time.Time) time.Time {
	if a.IsZero() {
		return b
	}
	return a
}
