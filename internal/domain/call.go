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
	// CallJobDone is for a job of which all is done, or a task that the user gave by hand.
	CallJobDone
	// CallJobHalted is for a job whose leader rests though nothing in it goes on.
	CallJobHalted
	// CallCheckFailed is for the check of a job that no leader sees to.
	CallCheckFailed
	// CallTaskStuck and CallTaskStopped are for tasks that no leader sees to.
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

// ByHand reports whether the job only holds tasks that the user gave one by one, each of
// which stands by itself to them.
func (j Job) ByHand() bool { return j.Name == "" && j.Leader.IsUser() }

// CallFor is a call about the task, which is done, stuck or has stopped.
func (t Task) CallFor() Call {
	if t.State == TaskDone {
		return Call{Reason: CallJobDone, Tasks: 1, Task: t.Name}
	}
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
	fence    = regexp.MustCompile("^[ \t]*(`{3,}|~{3,})([^`]*)$")
	cited    = regexp.MustCompile(`(?m)^[ \t]*>.*$`)
	inCode   = regexp.MustCompile("``[^\n]+?``|`[^`\n]+`")
	mdLink   = regexp.MustCompile(`\[[^\]\n]*\]\([^)\n]*\)`)
	bareLink = regexp.MustCompile(`[a-zA-Z][a-zA-Z0-9+.-]*://\S*[^\s?]`)
	inQuotes = regexp.MustCompile(`(^|[^0-9])"[^"\n]*"|“[^”\n]*”|„[^“”\n]*[“”]|«[^»\n]*»|「[^」\n]*」`)
	blank    = regexp.MustCompile(`\n[ \t]*\n`)
	option   = regexp.MustCompile(`^([ \t]+\S|[-*+•][ \t]|(\d+|[a-zA-Z])[.)][ \t])`)
	asking   = regexp.MustCompile(`\?(</?\w+>|[^\s\p{L}\p{N}=])*(\s|$)|[？؟]`)
)

// askingParagraphs is how many at the end of a message are looked at, as a recommendation
// often follows the question.
const askingParagraphs = 3

// AsksAtEnd reports whether a message ends by asking something: whether a sentence in its
// last paragraphs ends in a question mark, outside code, quotes and links. Lists do not count
// as paragraphs, as they can hold the answers to pick from.
func AsksAtEnd(message string) bool {
	message = strings.ReplaceAll(message, "\r\n", "\n")
	message = withoutFences(message)
	message = cited.ReplaceAllString(message, "")
	for _, aside := range []*regexp.Regexp{inCode, mdLink, bareLink, inQuotes} {
		message = aside.ReplaceAllString(message, "${1}x")
	}
	left := askingParagraphs
	for _, paragraph := range slices.Backward(blank.Split(message, -1)) {
		paragraph = strings.Trim(paragraph, "\n")
		if strings.TrimSpace(paragraph) == "" {
			continue
		}
		if asking.MatchString(paragraph) {
			return true
		}
		if slices.ContainsFunc(strings.Split(paragraph, "\n"), func(l string) bool { return !option.MatchString(l) }) {
			if left--; left == 0 {
				return false
			}
		}
	}
	return false
}

// withoutFences leaves out fenced code. A fence ends at one of its kind that is as long.
func withoutFences(message string) string {
	var out []string
	open := ""
	for _, line := range strings.Split(message, "\n") {
		m := fence.FindStringSubmatch(line)
		switch {
		case open == "" && m != nil:
			open = m[1]
			out = append(out, "")
		case open == "":
			out = append(out, line)
		case m != nil && strings.HasPrefix(m[1], open) && strings.TrimSpace(m[2]) == "":
			open = ""
		}
	}
	return strings.Join(out, "\n")
}
