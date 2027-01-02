package service

import (
	"cmp"
	"errors"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/thomassbooth/floe/internal/agentscreen"
	"github.com/thomassbooth/floe/internal/domain"
)

// saveDelay is how long changes settle before sessions are saved, so a
// burst of changes, like a window drag, is written once.
const saveDelay = time.Second

// persistenceService restores sessions at startup and saves them as they
// change. Saving looks up each window's directory, which can be slow, so it
// runs on its own goroutine and never holds up the actor.
type persistenceService struct {
	store    SessionStore
	jobStore JobStore
	host     PaneHost
	server   *domain.Server
	sessions *sessionService
	layout   *layoutService
	// title is what restored windows are called until their shell says
	// otherwise.
	title string
	now   func() time.Time
	// conversation is agentService's.
	conversation func(domain.PaneID) (c domain.Conversation, spoken bool)
	// sandboxed says that the agent in a pane may be in a sandbox that floe did not start.
	// Its conversation is not brought back, as that would be outside.
	sandboxed func(domain.PaneID) bool
	// jobs is jobService's.
	jobs func() []domain.Job
	// boxed returns the names of the jobs that were ever in a sandbox, and wroteBoxed is
	// what was last saved of them.
	boxed      func() []string
	wroteBoxed []string
	// wrote are the jobs as last saved. Only whoever writes touches it.
	wrote []domain.Job
	// dirs are the last directories known of the windows last saved, as a shell that has
	// just ended has none. Only whoever writes touches it, once restore is over.
	dirs map[domain.PaneID]string
	// resumed are the conversations brought back in restored panes.
	resumed map[domain.PaneID]resumed

	timer *time.Timer
	// pending hands the latest snapshot to the saver; an unsaved older one
	// is simply replaced.
	pending chan snapshot
	saved   chan struct{} // closed when the saver has stopped

	// err is the first startup problem no one has seen yet: a later one must
	// not hide where unrestored sessions went.
	err error

	// unsaved is why the last save failed, or nil if it did not. The saver
	// sets it from its own goroutine, hence mu.
	mu      sync.Mutex
	unsaved error
	// failing signals that saving has begun to fail.
	failing chan struct{}
}

type snapshot struct {
	sessions []domain.SavedSession
	jobs     []domain.Job
	// boxed are the names of the jobs that were ever in a sandbox.
	boxed []string
}

// resumeGrace is how long an agent that is brought back has to say so, before
// its conversation is taken to be closed.
const resumeGrace = 30 * time.Second

type resumed struct {
	domain.Conversation
	at time.Time
}

func (p *persistenceService) fail(err error) {
	if p.err == nil {
		p.err = err
	}
}

// takeErr returns the error to show, once.
func (p *persistenceService) takeErr() error {
	err := p.err
	p.err = nil
	return err
}

func (p *persistenceService) saveErr() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.unsaved
}

func newPersistenceService(store SessionStore, jobStore JobStore, host PaneHost, server *domain.Server, sessions *sessionService, layout *layoutService, conversation func(domain.PaneID) (domain.Conversation, bool), jobs func() []domain.Job, title string, now func() time.Time) *persistenceService {
	p := &persistenceService{
		store:    store,
		jobStore: jobStore,
		jobs:     jobs,
		host:     host,
		server:   server,
		sessions: sessions,
		layout:   layout,
		title:    title,
		now:      now,
		dirs:     make(map[domain.PaneID]string),
		failing:  make(chan struct{}, 1),

		conversation: conversation,
		resumed:      make(map[domain.PaneID]resumed),
	}
	if store == nil {
		return p
	}
	p.goOn()
	return p
}

// goOn has a saver run, at first and again after hold.
func (p *persistenceService) goOn() {
	if p.store == nil {
		return
	}
	p.pending, p.saved = make(chan snapshot, 1), make(chan struct{})
	go p.saver(p.pending, p.saved)
}

// takeOver notes the directories of windows, and the conversations in those whose agents
// run on, so that they are not lost at the next restart if an agent does not speak of its
// own until then.
func (p *persistenceService) takeOver(saved []domain.SavedSession) {
	for _, ss := range saved {
		for _, sw := range ss.Windows {
			p.dirs[sw.Pane] = sw.Dir
			if sw.Conversation != (domain.Conversation{}) {
				p.resumed[sw.Pane] = resumed{Conversation: sw.Conversation, at: p.now()}
			}
		}
	}
}

// restore skips and reports whatever cannot be restored, after making sure
// the next save does not lose it; a shell that cannot start is reported when
// its exit is.
func (p *persistenceService) restore() {
	if p.store == nil {
		return
	}
	saved, err := p.store.Load()
	if err != nil {
		p.failRestore(err)
		return
	}
	var rejected error
	// Two windows cannot both go on with one conversation.
	taken := map[domain.Conversation]bool{{}: true}
	for _, ss := range saved {
		sess, err := p.server.RestoreSession(ss, p.title)
		if err != nil {
			log.Print(err)
			rejected = cmp.Or(rejected, err)
			continue
		}
		were := make(map[domain.WindowID]domain.SavedWindow, len(ss.Windows))
		for _, sw := range ss.Windows {
			were[sw.ID] = sw
		}
		for _, w := range sess.Snapshot().Windows {
			p.dirs[w.Pane] = were[w.ID].Dir
			// One that was in a sandbox starts in one again, or not at all.
			p.host.Spawn(w.Pane, w.Content.Size(), were[w.ID].Dir, 0, domain.Program{Sandbox: were[w.ID].Sandboxed})
			p.layout.track(w.Pane, w.Content.Size())
			if c := were[w.ID].Conversation; !taken[c] {
				taken[c] = true
				p.resumed[w.Pane] = resumed{Conversation: c, at: p.now()}
				p.host.Resume(w.Pane, c)
			}
		}
		p.sessions.restored()
	}
	p.server.RestoreLeaders(saved)
	if rejected == nil {
		return
	}
	kept, err := p.store.Backup()
	if err != nil {
		p.failRestore(fmt.Errorf("%w; %w", rejected, err))
		return
	}
	p.failRestore(fmt.Errorf("some sessions not restored, all kept in %s: %w", kept, rejected))
}

// failRestore also logs, since the notice is gone at the next key press.
func (p *persistenceService) failRestore(err error) {
	log.Print(err)
	p.fail(err)
}

// loadJobs comes after restore, which it leaves the first problem to. It returns the names
// of the jobs that were ever in a sandbox as well.
func (p *persistenceService) loadJobs() (jobs []domain.Job, boxed []string) {
	if p.store == nil || p.jobStore == nil {
		return nil, nil
	}
	jobs, err := p.jobStore.Load()
	if err != nil {
		p.failRestore(err)
	}
	p.wroteBoxed = p.jobStore.Sandboxed()
	return jobs, p.wroteBoxed
}

func (p *persistenceService) changed() {
	if p.store == nil || p.timer != nil {
		return
	}
	p.timer = time.NewTimer(saveDelay)
}

func (p *persistenceService) due() <-chan time.Time {
	if p.timer == nil {
		return nil
	}
	return p.timer.C
}

// save hands what there is now to the saver, without waiting for it.
func (p *persistenceService) save() {
	if p.store == nil {
		return
	}
	p.timer = nil
	select {
	case <-p.pending: // replace an older snapshot not yet saved
	default:
	}
	p.pending <- p.snapshot()
}

// snapshot is of all but the windows' directories, which are slow to look up.
func (p *persistenceService) snapshot() snapshot {
	sessions := p.server.Save()
	for _, sess := range sessions {
		for i := range sess.Windows {
			w := &sess.Windows[i]
			w.Conversation = p.resumable(w.Pane)
		}
	}
	now := snapshot{sessions: sessions, jobs: p.jobs()}
	if p.boxed != nil {
		now.boxed = p.boxed()
	}
	return now
}

// resumable is the conversation to bring back in a pane after a restart. One
// that was brought back before need not have had a turn since.
func (p *persistenceService) resumable(pane domain.PaneID) domain.Conversation {
	if p.sandboxed != nil && p.sandboxed(pane) {
		return domain.Conversation{}
	}
	c, spoken := p.conversation(pane)
	before, was := p.resumed[pane]
	switch {
	case spoken, was && c == before.Conversation:
		return c
	case was && c == (domain.Conversation{}) && p.now().Sub(before.at) < resumeGrace:
		return before.Conversation
	}
	return domain.Conversation{}
}

// returned is what became of the conversation that floe set out to bring back in a pane.
func (p *persistenceService) returned(pane domain.PaneID) domain.Return {
	before, was := p.resumed[pane]
	if _, can := agentscreen.ResumeCommand(before.Conversation); !was || !can {
		return domain.NotReturning
	}
	switch c, _ := p.conversation(pane); c {
	case before.Conversation:
		return domain.Returned
	case domain.Conversation{}:
		return domain.Returning
	}
	return domain.NotReturning
}

// final waits for any save in progress, then saves before the shells stop,
// so their directories can still be read.
func (p *persistenceService) final() { p.hold() }

// hold is final for a service that may go on, and returns what it saved.
func (p *persistenceService) hold() snapshot {
	if p.store == nil {
		return p.snapshot()
	}
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	close(p.pending)
	<-p.saved
	now := p.snapshot()
	p.write(now)
	return now
}

func (p *persistenceService) saver(pending <-chan snapshot, saved chan<- struct{}) {
	defer close(saved)
	for snapshot := range pending {
		p.write(snapshot)
	}
}

// write keeps an error for clients to be told of; it never stops the service.
func (p *persistenceService) write(now snapshot) {
	dirs := make(map[domain.PaneID]string)
	for i := range now.sessions {
		for j := range now.sessions[i].Windows {
			w := &now.sessions[i].Windows[j]
			var ok bool
			if w.Dir, ok = p.host.WorkingDir(w.Pane); !ok {
				w.Dir = p.dirs[w.Pane]
			}
			dirs[w.Pane] = w.Dir
		}
	}
	p.dirs = dirs
	err := errors.Join(p.store.Save(now.sessions), p.writeJobs(now.jobs, now.boxed))
	p.mu.Lock()
	begun := err != nil && p.unsaved == nil
	p.unsaved = err
	p.mu.Unlock()
	if !begun {
		return
	}
	log.Print(err)
	select {
	case p.failing <- struct{}{}:
	default:
	}
}

func (p *persistenceService) writeJobs(jobs []domain.Job, boxed []string) error {
	if p.jobStore == nil || slices.EqualFunc(jobs, p.wrote, domain.Job.Equal) && slices.Equal(boxed, p.wroteBoxed) {
		return nil
	}
	p.jobStore.KeepSandboxed(boxed)
	if err := p.jobStore.Save(jobs); err != nil {
		return err
	}
	p.wrote, p.wroteBoxed = jobs, boxed
	return nil
}
