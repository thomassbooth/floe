package domain

import (
	"slices"
	"time"
)

const (
	// QuestionGrace is how long floe has to read what an agent asks, before that is the
	// user's to answer in its window. A dialog takes a moment to show.
	QuestionGrace = 2 * time.Second
	// questionPatience is how long after it was asked a question can be with a leader, such
	// as one that is at work, before the user can see that something is asked.
	questionPatience = 10 * time.Minute
	// questionTells is how often a leader is told that never begins a turn on it.
	questionTells = 2
)

// AskedOf is who is to answer what an agent asks.
type AskedOf int

const (
	// AskedOfNobody is for a question that is not shown, or not on its own.
	AskedOfNobody AskedOf = iota
	AskedOfUser
	AskedOfLeader
	// AskedOfLeaderShown is still for the leader to answer, but shows as asking: the leader
	// may have asked the user, or may not come to it for long.
	AskedOfLeaderShown
)

// Standing is how it stands with a question. Whoever has it decided keeps that until the
// next time, and a new question has a zero one.
type Standing struct {
	Of AskedOf
	// Late is set if it took too long to read. It stays the user's then.
	Late bool
	// Called is set once the user was called for it, and Hushed if that was before it last
	// came to be the user's.
	Called, Hushed bool
}

// Shows says how the window of the agent that asks is marked, as Session.AskLeader takes it.
func (s Standing) Shows() (leader, hushed bool) {
	return s.Of == AskedOfLeader, s.Of == AskedOfLeaderShown || s.Of == AskedOfUser && s.Hushed
}

// AskView is what a job knows of a question that an agent asks, as it is at one moment.
type AskView struct {
	// Was is how it stood with it before.
	Was Standing
	// Unsure is set if it may be a permission, or is not known to be a question at all.
	Unsure bool
	// Since is when it was first asked, and UnreadSince since when floe has yet to read it,
	// or zero.
	Since, UnreadSince time.Time
	Leader             LeaderView
	Told               ToldView
}

// LeaderView is what is known of the agent that a question is for.
type LeaderView struct {
	// Closed is set if there is none, or its window is no more.
	Closed bool
	// State is AgentNone while no agent shows. AbsentSince is since when that has counted,
	// or zero if it has not yet.
	State       AgentState
	AbsentSince time.Time
	// Failed is set if its last turn failed.
	Failed bool
}

// ToldView is what is known of a leader being told of a question.
type ToldView struct {
	// Times is how often it was, or 0.
	Times int
	// Another is set if that was another agent, or in another conversation.
	Another bool
	// Began is set if it has begun a turn since, for which it has until StartBy, and Rested
	// if it came to rest after that.
	Began   bool
	StartBy time.Time
	Rested  bool
}

// AskRuling is what is decided about a question. It does nothing itself: whoever carries it
// out has it show in later views.
type AskRuling struct {
	Standing
	// Tell is set if its leader is to be told of it now.
	Tell bool
	// LookAt is when to look again, if nothing happens before, or zero.
	LookAt time.Time
	// Absent is set if the absence of its leader counts from now on, if it did not before.
	Absent bool
	// Untold is set if the leader is to count as never told, and Rested if it has come to
	// rest since it was.
	Untold, Rested bool
}

// Decide says whose a question is. It changes nothing.
func (v AskView) Decide(now time.Time) AskRuling {
	r := AskRuling{Standing: v.Was}
	if v.Unsure {
		r.Of = AskedOfNobody
		return r
	}
	if !v.UnreadSince.IsZero() {
		if until := v.UnreadSince.Add(QuestionGrace); now.Before(until) {
			r.look(until)
		} else {
			r.Late = true
		}
	}
	r.Of = AskedOfUser
	// One that was read only once the user was called stays the user's.
	if !r.Late && !v.Leader.Closed {
		v.askLeader(&r, now)
	}
	if r.Of == AskedOfUser && v.Was.Of != AskedOfUser {
		r.Hushed, r.Called = r.Called, true
	}
	return r
}

func (r *AskRuling) look(at time.Time) {
	if r.LookAt.IsZero() || at.Before(r.LookAt) {
		r.LookAt = at
	}
}

// askLeader has a question be the leader's, unless that cannot answer it. One that asks
// something itself can still come to it: the user is called for that.
func (v AskView) askLeader(r *AskRuling, now time.Time) {
	told := v.Told
	if v.Leader.State == AgentNone {
		// A new conversation can take an agent away for a moment.
		since := v.Leader.AbsentSince
		if since.IsZero() {
			since = now
		}
		until := since.Add(TaskGrace)
		if !now.Before(until) {
			return
		}
		r.look(until)
		r.Absent, r.Of = true, v.Was.Of
		if r.Of == AskedOfNobody {
			r.Of = AskedOfLeader
		}
		return
	}
	if told.Another {
		told, r.Untold = ToldView{}, true
	}
	if v.Leader.Failed {
		if !told.Rested {
			r.Untold = true // it may not have taken it in
		}
		return
	}
	switch {
	case told.Times == 0 && v.Leader.State == AgentQuiet:
		// Floe types nothing into it, as it may be asking something.
	case told.Times == 0:
		r.Tell = true
		v.patiently(r, now)
	case v.Leader.State == AgentWorking || v.Leader.State == AgentBlocked:
		v.patiently(r, now)
	case told.Began:
		r.Rested, r.Of = true, AskedOfLeaderShown
	case now.Before(told.StartBy):
		r.look(told.StartBy)
		v.patiently(r, now)
	case told.Times < questionTells:
		r.Tell = true
		v.patiently(r, now)
	default:
		// It never worked, so no rest of its own has called the user.
	}
}

// patiently leaves a question with the leader, and has it show once that takes long.
func (v AskView) patiently(r *AskRuling, now time.Time) {
	until := v.Since.Add(questionPatience)
	if !now.Before(until) {
		r.Of = AskedOfLeaderShown
		return
	}
	r.look(until)
	r.Of = AskedOfLeader
}

// AskAbout returns the task that each agent's questions are about, if any: the one it works
// on, or else the one that it has said is over in the turn that it is still in, which ended
// has.
func (js *Jobs) AskAbout(ended map[PaneID]TaskID) map[PaneID]Task {
	out := make(map[PaneID]Task)
	for _, t := range js.inHand() {
		if t.State != TaskStuck {
			out[t.Agent.Pane] = t
		}
	}
	for pane, id := range ended {
		t, ok := js.Task(id)
		if _, busy := out[pane]; ok && !busy && (t.State == TaskDone || t.State == TaskStuck) {
			out[pane] = t
		}
	}
	return out
}

// Hushes reports whether an agent that comes to rest after it said that a task is over is to
// call nobody: it is done with it, and its leader hears of that. One that is stuck still
// calls. runs says whether an agent runs in a pane.
func (js *Jobs) Hushes(id TaskID, runs func(PaneID) bool) bool {
	t, ok := js.Task(id)
	return ok && (t.State == TaskDone || t.Awaiting()) && runs(js.AsksWhom(t).Pane)
}

// AskedFor returns the task that an answer to the agent in a pane counts for, or 0. about
// is the one that its question is about, or 0 if that is not worked out yet. A question
// of an agent whose task is stuck is about none, and still counts for that.
func (js *Jobs) AskedFor(pane PaneID, about TaskID) TaskID {
	if about != 0 {
		return about
	}
	for _, t := range js.inHand() {
		if t.Agent.Pane == pane {
			return t.ID
		}
	}
	return 0
}

// EndsWait returns the questions with which the wait of a leader for a task, or for a job
// if that is not 0, is to end. untold are those that it is to be told of now, whatever they
// are about, and all are those that are with it. One that it knows of ends only a wait for
// what it is about, as nothing comes of that until it is answered.
func EndsWait(untold, all []Asked, task TaskID, job JobID) []Asked {
	if len(untold) > 0 {
		return untold
	}
	return slices.DeleteFunc(slices.Clone(all), func(a Asked) bool {
		return a.Task.ID != task && a.Task.Job != job
	})
}
