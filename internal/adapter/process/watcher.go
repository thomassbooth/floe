package process

import (
	"sync"
	"time"

	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/queue"
)

// watchInterval is how often the watched processes are looked at.
const watchInterval = 500 * time.Millisecond

// Watcher tells when processes end, whoever started them. The system only tells
// a process's own parent, so it looks at them now and then.
type Watcher struct {
	mu      sync.Mutex
	watched map[lifecycle.Process]bool

	ended *queue.Unbounded[lifecycle.Process]
	wake  chan struct{}
	stop  chan struct{}
	once  sync.Once
}

// NewWatcher starts a watcher; Close stops it.
func NewWatcher() *Watcher {
	w := &Watcher{
		watched: make(map[lifecycle.Process]bool),
		ended:   queue.New[lifecycle.Process](),
		wake:    make(chan struct{}, 1),
		stop:    make(chan struct{}),
	}
	go w.run()
	return w
}

// Watch has the end of p told, once, even if it ended before. It never waits.
func (w *Watcher) Watch(p lifecycle.Process) {
	w.mu.Lock()
	w.watched[p] = true
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

// Ended receives a coalesced signal; TakeEnded says which processes ended.
func (w *Watcher) Ended() <-chan struct{} { return w.ended.Ready() }

// TakeEnded returns the processes that ended since it was last called.
func (w *Watcher) TakeEnded() []lifecycle.Process { return w.ended.Drain() }

// Close stops the watcher.
func (w *Watcher) Close() { w.once.Do(func() { close(w.stop) }) }

func (w *Watcher) run() {
	tick := time.NewTicker(watchInterval)
	defer tick.Stop()
	for {
		if !w.look() {
			// Nothing to look at, so sleep until there is.
			select {
			case <-w.stop:
				return
			case <-w.wake:
				continue
			}
		}
		select {
		case <-w.stop:
			return
		case <-tick.C:
		}
	}
}

// look reports whether any process is left to watch.
func (w *Watcher) look() bool {
	w.mu.Lock()
	watched := make([]lifecycle.Process, 0, len(w.watched))
	for p := range w.watched {
		watched = append(watched, p)
	}
	w.mu.Unlock()
	for _, p := range watched {
		if over(p) {
			w.mu.Lock()
			delete(w.watched, p)
			w.mu.Unlock()
			w.ended.Push(p)
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(w.watched) > 0
}
