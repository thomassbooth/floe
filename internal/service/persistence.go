package service

import (
	"cmp"
	"fmt"
	"log"
	"sync"
	"time"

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
	host     PaneHost
	server   *domain.Server
	sessions *sessionService
	layout   *layoutService
	// title is what restored windows are called until their shell says
	// otherwise.
	title string

	timer *time.Timer
	// pending hands the latest snapshot to the saver; an unsaved older one
	// is simply replaced.
	pending chan []domain.SavedSession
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

func newPersistenceService(store SessionStore, host PaneHost, server *domain.Server, sessions *sessionService, layout *layoutService, title string) *persistenceService {
	p := &persistenceService{
		store:    store,
		host:     host,
		server:   server,
		sessions: sessions,
		layout:   layout,
		title:    title,
		pending:  make(chan []domain.SavedSession, 1),
		saved:    make(chan struct{}),
		failing:  make(chan struct{}, 1),
	}
	if store == nil {
		close(p.saved)
		return p
	}
	go p.saver()
	return p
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
	for _, ss := range saved {
		sess, err := p.server.RestoreSession(ss, p.title)
		if err != nil {
			log.Print(err)
			rejected = cmp.Or(rejected, err)
			continue
		}
		dirs := make(map[domain.WindowID]string, len(ss.Windows))
		for _, sw := range ss.Windows {
			dirs[sw.ID] = sw.Dir
		}
		for _, w := range sess.Snapshot().Windows {
			p.host.Spawn(w.Pane, w.Content.Size(), dirs[w.ID], 0, domain.Program{})
			p.layout.track(w.Pane, w.Content.Size())
		}
		p.sessions.restored()
	}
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

func (p *persistenceService) save() {
	p.timer = nil
	select {
	case <-p.pending: // replace an older snapshot not yet saved
	default:
	}
	p.pending <- p.server.Save()
}

// final waits for any save in progress, then saves before the shells stop,
// so their directories can still be read.
func (p *persistenceService) final() {
	if p.store == nil {
		return
	}
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	close(p.pending)
	<-p.saved
	p.write(p.server.Save())
}

func (p *persistenceService) saver() {
	defer close(p.saved)
	for snapshot := range p.pending {
		p.write(snapshot)
	}
}

// write keeps an error for clients to be told of; it never stops the service.
func (p *persistenceService) write(snapshot []domain.SavedSession) {
	for i := range snapshot {
		for j := range snapshot[i].Windows {
			w := &snapshot[i].Windows[j]
			w.Dir, _ = p.host.WorkingDir(w.Pane)
		}
	}
	err := p.store.Save(snapshot)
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
