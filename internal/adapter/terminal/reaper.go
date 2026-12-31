package terminal

import (
	"errors"
	"os"
	"os/signal"
	"sync"

	"golang.org/x/sys/unix"
)

// reaper finds out when the programs of panes end. It never waits for one, as
// exec.Cmd does: that could not be called off, and would take the end of a program
// that a next server has to hear of. While the host hands over, one that ends stays
// as it is, for whoever takes the pane up.
type reaper struct {
	using *sync.RWMutex // the host's
	// woken gets a signal whenever any child of floe's has ended.
	woken chan os.Signal

	mu      sync.Mutex
	watched map[int]chan<- struct{}
	// closing is set once no more programs start.
	closing bool
}

func newReaper(using *sync.RWMutex) *reaper {
	r := &reaper{using: using, woken: make(chan os.Signal, 1), watched: make(map[int]chan<- struct{})}
	signal.Notify(r.woken, unix.SIGCHLD)
	return r
}

// watch has exited closed once a child has ended, which it can have already.
func (r *reaper) watch(pid int, exited chan<- struct{}) {
	r.mu.Lock()
	r.watched[pid] = exited
	r.mu.Unlock()
	r.wake()
}

// forget leaves it to others to find out what becomes of any child.
func (r *reaper) forget() {
	r.mu.Lock()
	defer r.mu.Unlock()
	clear(r.watched)
}

func (r *reaper) wake() {
	select {
	case r.woken <- unix.SIGCHLD:
	default:
	}
}

// close ends run once those that are watched have ended.
func (r *reaper) close() {
	r.mu.Lock()
	r.closing = true
	r.mu.Unlock()
	r.wake()
}

func (r *reaper) run() {
	defer signal.Stop(r.woken)
	for range r.woken {
		if r.reap() {
			return
		}
	}
}

// reap reports whether there is nothing left to do for good.
func (r *reaper) reap() (done bool) {
	r.using.RLock()
	defer r.using.RUnlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	for pid, exited := range r.watched {
		if ended(pid) {
			delete(r.watched, pid)
			close(exited)
		}
	}
	return r.closing && len(r.watched) == 0
}

// ended reports whether a child has ended, and takes that from the system.
func ended(pid int) bool {
	for {
		got, err := unix.Wait4(pid, nil, unix.WNOHANG, nil)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		// An error is that it is no child, and so none that could still end.
		return err != nil || got == pid
	}
}
