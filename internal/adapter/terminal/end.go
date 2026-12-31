package terminal

import (
	"errors"
	"log"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

const (
	// hangupGrace is how long programs have to end by themselves once their windows close
	// for good, before they are told to.
	hangupGrace = time.Second
	// endPoll is how often to look whether they have.
	endPoll = 20 * time.Millisecond
)

// programs are those of all windows: each window's own, what is in its session, such as a
// shell's jobs in the background, and what descends from those. One that detached itself,
// as a daemon does, is not among them, and neither is one that floe may not signal, such as
// one run with sudo.
type programs struct {
	leaders []observed.Process
	left    []observed.Process
}

func programsOf(panes map[domain.PaneID]*pane) *programs {
	var ps programs
	for _, p := range panes {
		p.mu.Lock()
		pid := p.pid
		p.mu.Unlock()
		if pid == 0 {
			continue
		}
		if leader, ok := process.Of(pid); ok {
			ps.leaders = append(ps.leaders, leader)
		}
	}
	ps.look()
	return &ps
}

// end ends those that a hangup did not. Some take one for "read your settings again", and
// nohup is there to have it ignored.
func (ps *programs) end() {
	if ps.goneWithin(hangupGrace) {
		return
	}
	ps.signal(syscall.SIGTERM)
	if ps.goneWithin(killGrace) {
		return
	}
	// More than once, as one can start another in between.
	for deadline := time.Now().Add(hangupGrace); time.Now().Before(deadline); {
		ps.signal(syscall.SIGKILL)
		if ps.goneWithin(endPoll) {
			return
		}
	}
	log.Printf("%d programs would not end with their windows", len(ps.left))
}

// look finds those that run now. What it found before stays among them, as one whose
// window has closed can no longer be told from others.
func (ps *programs) look() {
	for _, leader := range ps.leaders {
		found, err := process.Family(leader, ps.left)
		if err != nil {
			log.Print("find the programs of a window: ", err)
			return
		}
		ps.left = found
	}
	ps.signal(0)
}

// signal forgets those that have ended or are not floe's to end. With 0 it does only that.
func (ps *programs) signal(sig syscall.Signal) {
	var left []observed.Process
	for _, p := range ps.left {
		// Its ID can have gone to another since.
		if now, ok := process.Of(p.PID); !ok || now != p {
			continue
		}
		if err := syscall.Kill(p.PID, sig); errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.EPERM) {
			continue
		}
		left = append(left, p)
	}
	ps.left = left
}

func (ps *programs) goneWithin(limit time.Duration) bool {
	for deadline := time.Now().Add(limit); ; time.Sleep(endPoll) {
		if ps.signal(0); len(ps.left) == 0 {
			// The last of them can have started another.
			if ps.look(); len(ps.left) == 0 {
				return true
			}
		}
		if !time.Now().Before(deadline) {
			ps.look()
			return len(ps.left) == 0
		}
	}
}
