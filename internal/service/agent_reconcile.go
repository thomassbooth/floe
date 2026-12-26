package service

import (
	"cmp"
	"log"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// reconcileService holds what lifeService makes of an agent against what its
// screen shows, and puts right what stays apart. No harness reports everything,
// and what goes unheard once would otherwise be wrong for good. Of an agent
// that nothing reports on, the screen tells all there is to know.
//
// It goes by how things are, not by how they change, so nothing depends on
// which of the two is heard of first.
type reconcileService struct {
	life *lifeService
	// lost reports whether reports on a pane's agent no longer reach it.
	lost  func(domain.PaneID) bool
	now   func() time.Time
	after func(time.Duration) <-chan time.Time
	// screens hold what each pane's screen shows.
	screens map[domain.PaneID]screenSight
	// reported has the panes whose agent, or the last one if there is none,
	// something reports on.
	reported map[domain.PaneID]bool
	// apart says since when the two disagree, and in what.
	apart map[domain.PaneID]dispute
	// changed is set when a screen did, and news is lifeService's at the last
	// check.
	changed bool
	news    int
	timer   <-chan time.Time
	timerAt time.Time
}

// screenSight is zero for a screen with no agent on it.
type screenSight struct {
	harness string
	process observed.Process
	state   domain.AgentState
	sure    bool
	// since is when it came to show its state, and was the one it showed before,
	// if of the same harness.
	since time.Time
	was   domain.AgentState
	// dialog is what it last asked in this state, if that could be read, and asked
	// when it came to ask that.
	dialog *domain.Dialog
	asked  time.Time
}

// mayBlink is false for one that is known to work by how long it has been
// changing.
func (s screenSight) mayBlink() bool {
	return s.was == domain.AgentIdle || s.was == domain.AgentQuiet && s.sure
}

// finding is what must have happened to the window's agent on harness for its
// screen to be as it is. It is zero if that is no surprise.
type finding struct {
	harness string
	claim   observed.Claim
}

type dispute struct {
	finding
	since time.Time
}

// screenGrace is how long the screen may disagree with what is reported. A hook
// can be slow, a screen is only looked at now and then, and a dialog takes a
// moment to show.
const screenGrace = 2 * time.Second

// blinkGrace is how long a screen at rest must show work before it counts where
// nothing else tells. A title can say so for an instant as an agent starts, and
// one that worked is done after.
const blinkGrace = 300 * time.Millisecond

func newReconcileService(life *lifeService, lost func(domain.PaneID) bool, now func() time.Time, after func(time.Duration) <-chan time.Time) *reconcileService {
	return &reconcileService{
		life: life, lost: lost, now: now, after: after,
		screens: make(map[domain.PaneID]screenSight), reported: make(map[domain.PaneID]bool),
		apart: make(map[domain.PaneID]dispute),
	}
}

func (r *reconcileService) sighted(n domain.PaneNotice) {
	r.changed = true
	if n.AtPrompt {
		r.left(n.Pane)
	}
	before, now := r.screens[n.Pane], screenSight{}
	if n.Agent != domain.AgentNone {
		at := r.now()
		now = screenSight{harness: n.Text, process: n.Process, state: n.Agent, sure: n.Sure, since: at, dialog: n.Dialog, asked: at}
		switch {
		case before.harness != now.harness:
		case before.state == now.state:
			now.was, now.since = before.was, before.since
			if before.dialog == nil || now.dialog == nil || now.dialog.AsksSame(before.dialog) {
				now.dialog, now.asked = cmp.Or(now.dialog, before.dialog), before.asked
			}
		default:
			now.was = before.state
		}
	}
	r.screens[n.Pane] = now
	if before.state == domain.AgentBlocked && now.state == domain.AgentWorking {
		r.answered(n.Pane, before.asked)
	}
}

// answered needs no grace: the dialog that came to the screen at the given time
// has made way for work. What was asked since may have one yet to show.
func (r *reconcileService) answered(pane domain.PaneID, shown time.Time) {
	if f := r.amiss(pane); f.claim == (observed.NobodyWaits{}) {
		r.correct(pane, f, shown)
	}
}

// left ends the agents of a pane that is back at its shell, or gone, but for
// those whose own process tells. Which process the others are is anyone's guess:
// a report can come from a shell that ends at once.
//
// It goes by the moment the shell is back, as someone can also report from its
// prompt.
func (r *reconcileService) left(pane domain.PaneID) {
	life := r.life.life
	for _, lead := range life.In(paneWindow(pane)) {
		if !life.HasProcess(lead) {
			r.life.take(observed.Observation{
				Who: observed.Origin{Window: paneWindow(pane), Harness: life.Harness(lead)}, At: r.now(),
				What: observed.Ended{Reason: agent.ExitUnknown},
			})
		}
	}
}

func (r *reconcileService) forget(pane domain.PaneID) {
	r.left(pane)
	delete(r.screens, pane)
	delete(r.reported, pane)
	delete(r.apart, pane)
}

// quiet reports whether the pane's agent has gone quiet for all that is known:
// nothing on its screen tells what it waits for, and it has never been known to
// say itself when it rests. What it was at stays open, as that may not be over.
func (r *reconcileService) quiet(pane domain.PaneID, lead agent.ID) bool {
	life, screen := r.life.life, r.screens[pane]
	if front, ok := r.inFront(pane); screen.state != domain.AgentQuiet || !ok || front != lead {
		return false
	}
	if life.TeamStatus(lead).State == agent.TeamWaiting || len(life.Children(lead)) > 0 {
		return false
	}
	says := life.Reports(lead)
	return !life.Reported(lead) || r.lost(pane) || !says.Events && !says.Rest && screen.was != domain.AgentNone
}

// inFront returns the agent of those in a pane that its screen shows, if there is
// telling which. That need not be the one of the harness that the screen is read
// as: what reports on an agent can call it something else.
func (r *reconcileService) inFront(pane domain.PaneID) (lead agent.ID, ok bool) {
	life, screen := r.life.life, r.screens[pane]
	leads := life.In(paneWindow(pane))
	// The strongest evidence decides.
	for _, fits := range []func(agent.ID) bool{
		func(id agent.ID) bool { p := life.Origin(id).Process; return p.PID != 0 && p == screen.process },
		func(id agent.ID) bool { h := life.Harness(id); return h == screen.harness || h == "" },
		// One without a process is over once its pane is back at the shell, so it
		// is not in the background.
		func(id agent.ID) bool {
			return life.Reported(id) && !life.HasProcess(id) || r.life.runsWithin(id, screen.process)
		},
	} {
		var found []agent.ID
		for _, id := range leads {
			if fits(id) {
				found = append(found, id)
			}
		}
		if len(found) > 0 {
			return found[0], len(found) == 1
		}
	}
	return "", false
}

func (r *reconcileService) amiss(pane domain.PaneID) finding {
	screen, looked := r.screens[pane]
	if !looked {
		return finding{}
	}
	life := r.life.life
	leads := life.In(paneWindow(pane))
	lead, known := r.inFront(pane)
	for _, other := range leads {
		// One that was only ever seen is gone once another is, or was that one.
		if h := life.Harness(other); h != "" && other != lead && (known || h != screen.harness) && !life.Reported(other) {
			return finding{h, observed.Ended{Reason: agent.ExitUnknown}}
		}
	}
	switch {
	case screen.state == domain.AgentNone:
		return finding{}
	case len(leads) == 0:
		return finding{screen.harness, observed.Began{}}
	case !known:
		return finding{} // there is no telling whose screen it is
	}
	team := life.TeamStatus(lead).State
	var claim observed.Claim
	switch {
	case screen.state == domain.AgentBlocked && team != agent.TeamWaiting:
		claim = observed.Asked{Kind: agent.KindUnknown}
	case screen.state != domain.AgentBlocked && team == agent.TeamWaiting:
		claim = observed.NobodyWaits{}
	case screen.state == domain.AgentIdle && life.Status(lead) == agent.StatusWorking:
		// Its children may well go on.
		claim = observed.TurnEnded{How: agent.EndUnknown}
	case screen.state == domain.AgentWorking && team == agent.TeamAtRest:
		claim = observed.PromptTaken{}
	default:
		return finding{}
	}
	if !screen.sure && !r.lost(pane) && !r.guessCounts(lead, screen, claim) {
		return finding{}
	}
	return finding{cmp.Or(life.Harness(lead), screen.harness), claim}
}

// guessCounts reports whether claim counts though the screen is not sure of it:
// only where the agent has never been known to say such a thing itself.
func (r *reconcileService) guessCounts(lead agent.ID, screen screenSight, claim observed.Claim) bool {
	life := r.life.life
	says := life.Reports(lead)
	// The dialog that the screen showed went, and nothing was asked since.
	answered := screen.was == domain.AgentBlocked && !life.LastAsked(lead).After(screen.since)
	switch {
	case !life.Reported(lead):
		return true
	case claim == (observed.NobodyWaits{}) && screen.was == domain.AgentBlocked && life.OnlySeenToAsk(lead):
		// The agent never tells of the end of what only its screen showed.
		return true
	case claim == (observed.Asked{Kind: agent.KindUnknown}):
		// Unlike rest, a question is never what the lack of a sign stands for. So
		// it counts, unless the agent says itself when it asks. While a request of
		// its own is open, there is no such claim.
		return !says.Requests
	case claim == (observed.NobodyWaits{}) && says.AnswersUnsaid:
		return answered
	case says.Events && !says.EndsUnsaid:
		return false
	case screen.was == domain.AgentNone:
		// A guess is what no rule matched, which says something only of a
		// screen that rules are known to match.
		return false
	}
	switch claim.(type) {
	case observed.PromptTaken:
		return !says.Work && !says.Events
	case observed.TurnEnded:
		return !says.Rest
	case observed.NobodyWaits:
		// What it asked may be more than the rules can read, unless they did.
		return !says.Requests && !says.Events || answered
	}
	return false
}

// grace is how long f must hold, to wait for reports if there are any to be had.
func (r *reconcileService) grace(pane domain.PaneID, f finding) time.Duration {
	switch {
	case r.reported[pane]:
		return screenGrace
	case f.claim == (observed.PromptTaken{}) && r.screens[pane].mayBlink():
		return blinkGrace
	}
	return 0
}

// patience is how long f stays amiss before the timer has it put right. Without
// any grace that was tried at once, so what is left was refused, as older than
// what is known, and only time can change that.
func (r *reconcileService) patience(pane domain.PaneID, f finding) time.Duration {
	if grace := r.grace(pane, f); grace > 0 {
		return grace
	}
	return screenGrace
}

// noteReported keeps what was so of the last agent until the screen shows it is
// gone, so that one that said goodbye is not taken for another.
func (r *reconcileService) noteReported(pane domain.PaneID) {
	leads := r.life.life.In(paneWindow(pane))
	if len(leads) > 0 || r.screens[pane].state == domain.AgentNone {
		r.reported[pane] = slices.ContainsFunc(leads, r.life.life.Reported) && !r.lost(pane)
	}
}

// check notes who disagrees, if that may have changed.
func (r *reconcileService) check() {
	if !r.changed && r.news == r.life.news {
		return
	}
	for pane := range r.screens {
		r.noteReported(pane)
		r.settle(pane, 0)
		switch amiss := r.amiss(pane); {
		case amiss == finding{}:
			delete(r.apart, pane)
		case r.apart[pane].finding != amiss:
			r.apart[pane] = dispute{finding: amiss, since: r.now()}
		}
	}
	r.changed, r.news = false, r.life.news
	r.schedule()
}

func (r *reconcileService) due() <-chan time.Time { return r.timer }

func (r *reconcileService) schedule() {
	for pane, d := range r.apart {
		at := d.since.Add(r.patience(pane, d.finding))
		if r.timer == nil || at.Before(r.timerAt) {
			r.timer, r.timerAt = r.after(at.Sub(r.now())), at
		}
	}
}

// tick corrects what has been amiss for long enough. What still is after that is
// about something newer, and the next check gives it its time as well, so the
// timer never fires twice for the same moment.
func (r *reconcileService) tick() {
	r.timer = nil
	now := r.now()
	for pane, d := range r.apart {
		if held := now.Sub(d.since); held >= r.patience(pane, d.finding) {
			r.changed = true
			delete(r.apart, pane)
			r.settle(pane, held)
		}
	}
	r.schedule()
}

// maxCorrections is more than one look at a screen has ever needed. Without
// an end, two corrections that each undid the other would hold the actor,
// and with it every window, for good.
const maxCorrections = 8

// settle corrects all that needs no more than the time held, as one thing can
// show another: a turn cut short while it asked.
func (r *reconcileService) settle(pane domain.PaneID, held time.Duration) {
	for range maxCorrections {
		f := r.amiss(pane)
		grace := r.grace(pane, f)
		if f == (finding{}) || grace > held || !r.correct(pane, f, r.now().Add(-grace)) {
			return
		}
	}
	log.Printf("agent in pane %d: its screen still says otherwise after %d corrections, so left it", pane, maxCorrections)
}

// correct reports whether it changed anything. What it says counts as of a time
// after which the screen may not show yet what was reported.
func (r *reconcileService) correct(pane domain.PaneID, f finding, asOf time.Time) bool {
	if !r.life.take(observed.Observation{
		Who: observed.Origin{Window: paneWindow(pane), Harness: f.harness}, At: asOf, What: f.claim,
	}) {
		return false
	}
	if r.reported[pane] {
		log.Printf("agent in pane %d: its screen says %v, so took in a %T that no one reported", pane, r.screens[pane].state, f.claim)
	}
	return true
}
