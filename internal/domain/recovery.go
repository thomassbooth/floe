package domain

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/heard"
)

const (
	// maxRevivals is how often a task is brought back without getting further before it
	// stops.
	maxRevivals = 3
	// shellGrace is how long the shell of a window that was opened again has to read lines,
	// so that a command typed into it shows once.
	shellGrace = 3 * time.Second
)

const (
	notBack    = "floe was restarted, and its agent did not come back"
	notStarted = "floe was restarted and started its agent again, but no agent showed in its window"
	notItsOwn  = "floe was restarted, and another agent or conversation is in its agent's window"
)

// noFurther is why a task stopped that floe brought back too often.
var noFurther = fmt.Sprintf("floe brought it back %d times after a restart, and it got no further", maxRevivals)

// Return is what became after a restart of the conversation that the agent in a window had
// before it.
type Return int

const (
	// NotReturning is that none is to come back: there was none that floe can bring back,
	// or the agent that shows says that it is in another.
	NotReturning Return = iota
	// Returning is that floe is bringing it back, and no agent has said yet that it is in it.
	Returning
	// Returned is that the agent that shows is in it.
	Returned
)

// Recovery is how far floe is in bringing back a task that a restart cut off. An agent that
// exits while floe runs is none of its business, as someone may have quit it on purpose.
type Recovery int

const (
	NoRecovery Recovery = iota
	// CutOff is a task whose agent has yet to come back, or that nobody knows of.
	CutOff
	// AgentBack is one whose agent is back in its conversation and has yet to be told to go
	// on, and CarriedOn one whose agent was told.
	AgentBack
	CarriedOn
	// AgentAnew is one that a new agent has yet to be handed, whether floe started that or
	// found it there, and BegunAgain one that it was handed.
	AgentAnew
	BegunAgain
	// GivenUp is one that stopped, as no agent came back for it.
	GivenUp
)

// open reports whether an agent has yet to be told of the task.
func (r Recovery) open() bool { return r == CutOff || r == AgentBack || r == AgentAnew }

// quit reports whether an agent for the task showed since the restart and is gone again,
// which counts as at any other time.
func (t Task) quit(a AgentView) bool {
	return a.State == AgentNone && (t.Recovery == AgentBack || t.Recovery == CutOff && t.AgentSeen)
}

// cutOff marks a task that is as it was before the restart. What floe was about to say of
// it, or waited for, went with the server.
func (t *Task) cutOff() {
	t.Reminded, t.Untold, t.RetryAt = false, false, time.Time{}
	t.FailedTurns, t.TurnFailure = 0, heard.Text{}
	t.Recovery, t.AgentSeen, t.AgentStarted = CutOff, false, time.Time{}
}

// startLine is what starts the task's agent again when typed into a shell. It goes to the
// task's folder first, so that nothing starts elsewhere if that is gone.
func (t Task) startLine() string {
	args := t.CommandArgs
	if len(args) == 0 {
		args = t.Command
	}
	words := make([]string, len(args))
	for i, arg := range args {
		words[i] = shellQuote(arg)
	}
	line := strings.Join(words, " ")
	if t.Dir != "" {
		line = "cd " + shellQuote(t.Dir) + " && " + line
	}
	return line
}

// revive is an action that brings the task back, unless that was done too often.
func (t Task) revive(kind ActionKind) Action {
	if t.Revivals >= maxRevivals {
		return t.stopping(noFurther)
	}
	return Action{Kind: kind, Task: t.ID}
}

// noUse reports whether the task stopped as bringing it back got it no further, which goes by
// its report as that is saved.
func (t Task) noUse() bool {
	return t.State == TaskStopped && strings.HasPrefix(t.Report.Or(heard.Nowhere, ""), noFurther)
}

// recover brings back a task that its agent worked on when floe ended.
func (t Task) recover(a AgentView, restored, resumed, now time.Time) []Action {
	if a.State == AgentNone {
		return t.recoverAgent(a, restored, resumed, now)
	}
	if t.Recovery == AgentAnew {
		return t.say(ActHandAgain, a, now)
	}
	if a.Return == NotReturning {
		if len(t.Command) == 0 {
			return []Action{t.stopping(notItsOwn)}
		}
		return []Action{t.revive(ActTakeAnew)}
	}
	if t.Recovery == CutOff {
		return []Action{t.revive(ActAgentBack)}
	}
	if at := a.Since.Add(TaskGrace); a.Return == Returning && a.State == AgentIdle && now.Before(at) {
		// It has yet to say which conversation it is in, which not every agent does.
		return look(at)
	}
	return t.say(ActCarryOn, a, now)
}

// recoverAgent is for a window that shows no agent for a task that a restart cut off, whether
// that is at work or its turn has come.
func (t Task) recoverAgent(a AgentView, restored, resumed, now time.Time) []Action {
	if t.Recovery == AgentAnew {
		if at := latest(t.AgentStarted, resumed).Add(InterruptedGrace); now.Before(at) {
			return look(at)
		}
		return []Action{t.stopping(notStarted)}
	}
	due := latest(restored, resumed).Add(InterruptedGrace)
	waits := now.Before(due)
	switch {
	case a.Return == Returning && waits:
		return look(due)
	case a.Exited && len(t.Command) > 0 && !a.Drafted:
		if at := restored.Add(shellGrace); now.Before(at) {
			return look(at)
		}
		return []Action{t.revive(ActStartAgent)}
	case (!a.Exited || a.Drafted && len(t.Command) > 0) && waits:
		// Something else runs there, or someone is typing.
		return look(earliest(due, now.Add(TaskGrace)))
	}
	if t.State == TaskWaiting && !a.Exited {
		return nil // whatever runs there may yet make way for its agent
	}
	return []Action{t.stopping(notBack)}
}

func earliest(times ...time.Time) time.Time { return slices.MinFunc(times, time.Time.Compare) }

// StartLine is what floe types into the shell in the window of a task to start its agent again.
func (js *Jobs) StartLine(t Task) string { return t.startLine() }

// AgentSeen says that an agent shows in a pane since the restart, also while the job of its
// task is paused. If it exits from now on, that is not the restart's doing.
func (js *Jobs) AgentSeen(pane PaneID) {
	for _, o := range js.ordered() {
		if t := o.task; t.Agent.Pane == pane && t.Recovery == CutOff {
			t.AgentSeen = true
		}
	}
}

// Revived says that floe has done what an action of kind says to bring a task back.
func (js *Jobs) Revived(id TaskID, kind ActionKind, now time.Time) {
	t := js.at(id)
	if t == nil || t.Over() {
		return
	}
	switch t.Revivals++; kind {
	case ActAgentBack:
		t.Recovery = AgentBack
	case ActStartAgent, ActTakeAnew:
		t.Recovery, t.AgentStarted = AgentAnew, now
	}
}

// told says that the agent of a task that a restart cut off was typed to go on, or the task.
func (js *Jobs) told(m Message) {
	t := js.at(m.task.ID)
	if t == nil {
		return
	}
	if t.Recovery = CarriedOn; m.Kind == ActHandAgain {
		t.Recovery = BegunAgain
	}
}

// LostLeaders returns the panes of the leaders that have yet to show since a restart.
func (js *Jobs) LostLeaders() []Matter {
	var out []Matter
	for _, j := range js.jobs {
		if m := (Matter{Role: LostLeader, Pane: j.Leader.Pane}); j.LeaderCut && !j.Paused() && m.Pane != 0 && !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	return out
}

func (js *Jobs) seekLeader(pane PaneID, a AgentView, now time.Time) []Action {
	if a.State != AgentNone {
		return []Action{{Kind: ActLeaderBack, Pane: pane}}
	}
	since := js.restored
	for _, j := range js.jobs {
		if j.LeaderCut && j.Leader.Pane == pane {
			since = latest(since, j.Since)
		}
	}
	if at := since.Add(InterruptedGrace); now.Before(at) {
		return look(at)
	}
	return []Action{{Kind: ActLoseLeader, Pane: pane}}
}

// LeaderSought says whether the agent that led jobs from a pane before a restart is there
// again. Without it they go on as if its window had closed.
func (js *Jobs) LeaderSought(pane PaneID, back bool) {
	for _, j := range js.jobs {
		if !j.LeaderCut || j.Leader.Pane != pane || j.Paused() {
			continue
		}
		j.LeaderCut = false
		if !back {
			j.Leader.Pane = 0
		}
	}
}

// recovered returns the tasks of the job that its leader has yet to be told what floe did
// with after a restart, once that is known of each.
func (j *Job) recovered() []Task {
	if !j.Recovering || slices.ContainsFunc(j.Tasks, func(t Task) bool { return t.State == TaskWorking && t.Recovery == CutOff }) {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(j.Tasks), func(t Task) bool {
		return t.State == TaskWaiting || t.Recovery == NoRecovery || t.Recovery == CutOff
	})
}

// newsOf reports whether the leader has yet to be told of a task. One that a restart ended
// is told of with the others that it cut off.
func (j *Job) newsOf(t Task) bool {
	return !t.Heard && t.Ended() && !(j.Recovering && t.Recovery == GivenUp)
}

// Recovered returns the jobs whose leader in pane is to be told what floe did after a restart.
func (js *Jobs) Recovered(pane PaneID) []Job {
	var out []Job
	for _, j := range js.jobs {
		if j.Leader.Pane == pane && !j.Paused() && len(j.recovered()) > 0 {
			out = append(out, j.copy())
		}
	}
	return out
}

// HeardOfRestart says that the leader of these jobs was told what floe did after the restart.
func (js *Jobs) HeardOfRestart(jobs []Job) {
	for _, told := range jobs {
		j := js.job(told.ID)
		if j == nil {
			continue
		}
		j.Recovering = false
		for _, t := range told.recovered() {
			if t.Recovery == GivenUp {
				js.Hear(t.ID, t.Since)
			}
		}
	}
}
