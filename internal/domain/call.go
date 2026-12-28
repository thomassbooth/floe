package domain

import (
	"regexp"
	"slices"
	"strings"
)

// CallReason is why the user is called.
type CallReason int

const (
	// CallState is for what the agent's own state says, such as that it is done.
	CallState CallReason = iota
	// CallAsks is for an agent at rest whose last message asks the user something.
	CallAsks
	// CallJobDone is for a job of which all is done.
	CallJobDone
	// CallJobHalted is for a job whose leader rests though nothing in it goes on.
	CallJobHalted
	// CallCheckFailed is for the check of a job without a leader.
	CallCheckFailed
	// CallTaskStuck and CallTaskStopped are for tasks of a job without a leader.
	CallTaskStuck
	CallTaskStopped
)

// Call says what the user is called for, where an agent's state does not tell.
type Call struct {
	Reason CallReason
	// Job is the job's name, or "" for one without, and Tasks how many it has.
	Job   string
	Tasks int
	// Led is set for a job with an agent that leads it.
	Led bool
	// Task is the one that is stuck or stopped, or the only one of a job without a name.
	Task string
	// Why is what there is to say of that, or "".
	Why string
}

// CallFor is a call about the job.
func (j Job) CallFor(reason CallReason, led bool) Call {
	c := Call{Reason: reason, Job: j.Name, Tasks: len(j.Tasks), Led: led}
	if len(j.Tasks) == 1 {
		c.Task = j.Tasks[0].Name
	}
	if reason == CallCheckFailed {
		c.Why = CleanAgentText(j.Failure.How, maxAgentMessage)
	}
	return c
}

// CallFor is a call about the task, which is stuck or has stopped.
func (t Task) CallFor() Call {
	c := Call{Reason: CallTaskStuck, Task: t.Name, Why: CleanAgentText(t.Report, maxAgentMessage)}
	if t.State == TaskStopped {
		c.Reason = CallTaskStopped
	}
	return c
}

// GoesOn reports whether anything is still to come of a job without its leader doing more.
// helped says of a task that is stuck or stopped whether someone has written to its agent since.
func (js *Jobs) GoesOn(j Job, helped func(Task) bool) bool {
	if j.AllDone() {
		return j.Checking() || !j.Known()
	}
	return slices.ContainsFunc(j.Tasks, func(t Task) bool { return js.moves(t, helped) })
}

func (js *Jobs) moves(t Task, helped func(Task) bool) bool {
	stands := func(o Task) bool { return !js.moves(o, helped) }
	switch t.State {
	case TaskWorking, TaskChecking:
		return true
	case TaskStuck, TaskStopped:
		return !t.Heard || helped(t)
	case TaskWaiting:
		return !slices.ContainsFunc(t.WaitsFor(js.tasks), stands) && !slices.ContainsFunc(js.leftBefore(t), stands)
	}
	return false
}

// Known reports whether the job's leader was told all there is to tell of it, now that
// its tasks are done.
func (j Job) Known() bool {
	if j.Name != "" {
		return j.Told
	}
	return !slices.ContainsFunc(j.Tasks, func(t Task) bool { return !t.Heard })
}

// Handed returns the task that the agent in pane was last given to work on.
func (js *Jobs) Handed(pane PaneID) (Task, bool) { return js.Task(js.handed[pane]) }

var (
	fenced   = regexp.MustCompile("(?ms)^[ \t]*(```|~~~).*?(^[ \t]*(```|~~~)[ \t]*$|\\z)")
	cited    = regexp.MustCompile(`(?m)^[ \t]*>.*$`)
	inCode   = regexp.MustCompile("``[^\n]+?``|`[^`\n]+`")
	mdLink   = regexp.MustCompile(`\[[^\]\n]*\]\([^)\n]*\)`)
	bareLink = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://\S*[^\s?]`)
	inQuotes = regexp.MustCompile(`"[^"\n]*"|“[^”\n]*”|„[^“”\n]*[“”]|«[^»\n]*»|「[^」\n]*」`)
	blank    = regexp.MustCompile(`\n[ \t]*\n`)
	option   = regexp.MustCompile(`^([ \t]+\S|[-*+•][ \t]|(\d+|[a-zA-Z])[.)][ \t])`)
	asking   = regexp.MustCompile(`\?[?!.…)\]*_~'’]*(\s|$)|[？؟]`)
)

// AsksAtEnd reports whether a message ends by asking something: whether a sentence in its
// last paragraph ends in a question mark, outside code, quotes and links. The answers to
// pick from that are listed below a question belong to it.
func AsksAtEnd(message string) bool {
	message = strings.ReplaceAll(message, "\r\n", "\n")
	message = fenced.ReplaceAllString(message, "\n")
	message = cited.ReplaceAllString(message, "")
	for _, aside := range []*regexp.Regexp{inCode, mdLink, bareLink, inQuotes} {
		message = aside.ReplaceAllString(message, "x")
	}
	for _, paragraph := range slices.Backward(blank.Split(message, -1)) {
		paragraph = strings.Trim(paragraph, "\n")
		if strings.TrimSpace(paragraph) == "" {
			continue
		}
		if asking.MatchString(paragraph) {
			return true
		}
		if slices.ContainsFunc(strings.Split(paragraph, "\n"), func(l string) bool { return !option.MatchString(l) }) {
			return false
		}
	}
	return false
}
