package service

import (
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// activityService decides which panes are busy: their program keeps
// printing, rather than drawing a prompt once, echoing what was typed or
// redrawing after a resize.
type activityService struct {
	server *domain.Server
	layout *layoutService
	now    func() time.Time
	after  func(time.Duration) <-chan time.Time
	// input is when each pane was last sent a key, a paste or a mouse event.
	output map[domain.PaneID]run
	input  map[domain.PaneID]time.Time
	// keyed is when anyone last typed or pasted into each pane, leaving out
	// what floe types as an answer.
	keyed map[domain.PaneID]time.Time
	// drafted is when anyone last typed text into each pane, until it is sent.
	drafted map[domain.PaneID]time.Time
	// wrote is when anyone last typed text into each pane, or sent some.
	wrote map[domain.PaneID]time.Time
	// began is who last gave the agent in each pane something to do.
	began map[domain.PaneID]beginner
	// timer fires when the busy pane that printed longest ago may have gone quiet.
	timer <-chan time.Time
}

// beginner is who had an agent begin the turn that it is in, or that it last had.
type beginner int

const (
	// beganUnknown is for one that nobody was seen to type to.
	beganUnknown beginner = iota
	// byUser is anyone who typed in its window, if only to add to what it does.
	byUser
	// byCommand is a script, or an agent that it does not lead.
	byCommand
	// byTask is floe with what it has to say of the agent's own task.
	byTask
	// byNews is floe with news of the job that the agent leads, or an agent of that job.
	byNews
)

// run is a stretch of output with no gap as long as busyQuiet.
type run struct {
	first, last time.Time
	busy        bool
}

// busyAfter keeps a single burst, such as a prompt or a command's result, from
// counting as busy.
const busyAfter = 500 * time.Millisecond

// busyQuiet bridges the pauses between a working program's updates, such as a
// spinner's frames or a build's steps.
const busyQuiet = 1500 * time.Millisecond

// echoQuiet is how long after input an idle pane's output is taken as the
// echo of that input, rather than as its program starting to work.
const echoQuiet = 500 * time.Millisecond

func newActivityService(server *domain.Server, layout *layoutService, now func() time.Time, after func(time.Duration) <-chan time.Time) *activityService {
	return &activityService{
		server: server,
		layout: layout,
		now:    now,
		after:  after,
		output: make(map[domain.PaneID]run),
		input:  make(map[domain.PaneID]time.Time),
		keyed:  make(map[domain.PaneID]time.Time),

		drafted: make(map[domain.PaneID]time.Time),
		wrote:   make(map[domain.PaneID]time.Time),
		began:   make(map[domain.PaneID]beginner),
	}
}

func (a *activityService) typed(id domain.PaneID) {
	a.input[id] = a.now()
}

func (a *activityService) typedKeys(id domain.PaneID) {
	a.typed(id)
	a.keyed[id] = a.now()
}

// drafts notes keys that may write or send a draft. What answers a question that
// the agent asks is none.
func (a *activityService) drafts(id domain.PaneID, state domain.AgentState, keys ...domain.Key) {
	a.typedKeys(id)
	for _, k := range keys {
		_, drafted := a.drafted[id]
		enter := k.Matches(domain.Key{Code: domain.KeyEnter})
		if k.Text != "" && !enter || drafted && enter {
			a.wrote[id] = a.now()
		}
		// Enter alone can send what the arrow keys fetched.
		if enter && state != domain.AgentBlocked && (drafted || state != domain.AgentWorking) {
			a.began[id] = byUser
		}
		switch {
		case enter:
			delete(a.drafted, id)
		case k.Text != "" && state != domain.AgentBlocked:
			a.drafted[id] = a.now()
		}
	}
}

// sent notes that floe typed a line for by and sent it, with what was there before it: a
// draft makes that the user's. An agent at work, as state says, may take it into a turn that
// the user began.
func (a *activityService) sent(id domain.PaneID, state domain.AgentState, by beginner) {
	if _, drafted := a.drafted[id]; drafted {
		a.began[id] = byUser
	} else if state != domain.AgentWorking || a.began[id] != byUser {
		a.began[id] = by
	}
	a.typedKeys(id)
	a.wrote[id] = a.now()
	delete(a.drafted, id)
}

// printed reports whether the pane's window changed.
func (a *activityService) printed(sess *domain.Session, id domain.PaneID) bool {
	now := a.now()
	r, ok := a.output[id]
	if ok && now.Sub(r.last) >= busyQuiet {
		ok = false // an earlier run that never became busy
	}
	if !ok {
		if a.layout.redrawing(id) || now.Sub(a.input[id]) < echoQuiet {
			return false
		}
		r = run{first: now}
	}
	// A busy pane stays busy for as long as it prints anything.
	r.last = now
	changed := false
	if !r.busy && now.Sub(r.first) >= busyAfter {
		r.busy = true
		changed = sess.SetBusy(id, true)
		if a.timer == nil {
			a.timer = a.after(busyQuiet)
		}
	}
	a.output[id] = r
	return changed
}

func (a *activityService) due() <-chan time.Time {
	return a.timer
}

func (a *activityService) settle() []*domain.Session {
	a.timer = nil
	now := a.now()
	var changed []*domain.Session
	next := time.Duration(-1)
	for id, r := range a.output {
		if !r.busy {
			continue
		}
		if left := busyQuiet - now.Sub(r.last); left > 0 {
			if next < 0 || left < next {
				next = left
			}
			continue
		}
		delete(a.output, id)
		if sess, ok := a.server.SessionForPane(id); ok && sess.SetBusy(id, false) {
			changed = append(changed, sess)
		}
	}
	if next >= 0 {
		a.timer = a.after(next)
	}
	return changed
}

func (a *activityService) forget(id domain.PaneID) {
	delete(a.output, id)
	delete(a.input, id)
	delete(a.keyed, id)
	delete(a.wrote, id)
	delete(a.began, id)
	delete(a.drafted, id)
}
