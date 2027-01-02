package terminal

import (
	"errors"
	"fmt"
	"log"
	"runtime"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/thomassbooth/floe/internal/domain"
)

// settleLimit is how long programs that are just starting, or are being ended as floe
// failed them, may take before HandOver gives up. The latter have killGrace.
const settleLimit = killGrace + time.Second

var (
	errUnsettled = errors.New("the programs in some windows are still starting or ending")
	errNoProcess = errors.New("a saved pane has no process")
)

// heldPane is a pane that was let go of, to be passed on or taken back.
type heldPane struct {
	domain.HeldPane
	was *pane
	// spoiled is set once it was tried to save the pane.
	spoiled bool
}

// HandOver implements service.PaneHost. From here until TakeBack nothing looks at a
// pane, as saving one spoils it, and no program that ends is taken note of.
func (h *Host) HandOver() ([]domain.HeldPane, error) {
	if err := h.hold(); err != nil {
		return nil, err
	}
	h.reaper.forget()
	h.mu.Lock()
	h.held = make([]heldPane, 0, len(h.panes))
	for id, p := range h.panes {
		h.held = append(h.held, heldPane{HeldPane: domain.HeldPane{ID: id}, was: p})
	}
	h.mu.Unlock()

	errs := make([]error, len(h.held))
	atOnce(len(h.held), func(i int) {
		held := &h.held[i]
		if errs[i] = held.was.letGo(); errs[i] == nil {
			errs[i] = held.save()
		}
	})
	if err := errors.Join(errs...); err != nil {
		h.TakeBack()
		return nil, err
	}
	out := make([]domain.HeldPane, len(h.held))
	for i, held := range h.held {
		out[i] = held.HeldPane
	}
	return out, nil
}

func (held *heldPane) save() (err error) {
	held.spoiled = true
	if held.State, err = held.was.save(); err != nil {
		return err
	}
	held.Terminal, err = descriptor(held.was.pty)
	return err
}

// hold takes h.using once every pane has a program that runs and can be let go of.
func (h *Host) hold() error {
	for deadline := time.Now().Add(settleLimit); ; time.Sleep(5 * time.Millisecond) {
		h.using.Lock()
		if h.settled() {
			return nil
		}
		h.using.Unlock()
		if time.Now().After(deadline) {
			return errUnsettled
		}
	}
}

func (h *Host) settled() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, p := range h.panes {
		select {
		case <-p.exited:
			return false // it is about to be told
		default:
		}
		if p.broken.Load() || p.resuming.Load() || !p.up.Load() {
			return false
		}
	}
	return true
}

// TakeBack implements service.PaneHost. The panes are made anew from what was saved
// of them. If that fails, a program still goes on, with a blank screen to draw on.
func (h *Host) TakeBack() {
	held := h.held
	h.held = nil
	atOnce(len(held), func(i int) {
		was := held[i].was
		was.passing.Wait() // letGo can have given up on it
		if !held[i].spoiled {
			if err := held[i].save(); err != nil {
				log.Print(err)
			}
		}
		id := held[i].ID
		p, _, err := restorePane(held[i].State, h.notifier(id), h.watcher.wake)
		if err != nil {
			log.Print(err)
			p = was.emptied(h.notifier(id), h.watcher.wake)
			defer redraw(was.pty)
		}
		was.pty.GoOn()
		h.takeUp(id, p, was.pid, was.pty)
	})
	h.using.Unlock()
	for _, p := range held {
		h.markChanged(p.ID)
	}
	h.watcher.wake()
}

// Adopt implements service.PaneHost.
func (h *Host) Adopt(held domain.HeldPane) domain.Size {
	defer h.use()()
	lost := func(err error) domain.Size {
		go h.over(held.ID, fmt.Errorf("a window was lost as floe was upgraded: %w", err))
		return domain.Size{}
	}
	terminal, err := openTTY(held.Terminal)
	if err != nil {
		return lost(err)
	}
	p, pid, err := restorePane(held.State, h.notifier(held.ID), h.watcher.wake)
	if err == nil && pid <= 0 {
		err = errNoProcess
	}
	if err != nil {
		_ = terminal.Close() // which hangs up on its program
		return lost(err)
	}
	size := p.sizeNow()
	h.takeUp(held.ID, p, pid, terminal)
	h.watcher.wake()
	return size
}

// takeUp goes on with a pane that was made from one that was let go of.
func (h *Host) takeUp(id domain.PaneID, p *pane, pid int, terminal *tty) {
	p.pid, p.pty, p.adopted = pid, terminal, true
	p.copies, p.makesSandbox, p.held = &h.copies, h.opts.MakesSandbox, h.opts.HeldHead
	h.add(id, p)
	h.reaper.watch(pid, p.exited)
	if p.ending {
		// The timer that would have killed it is gone.
		p.kill()
	}
	go func() {
		if p.follow(func() { h.markChanged(id) }) {
			p.shutdown()
			h.over(id, p.failedWith())
		}
	}()
}

// emptied is a pane for the program of one that could not be saved.
func (p *pane) emptied(notify func(domain.NoticeKind, string), retitled func()) *pane {
	p.mu.Lock()
	defer p.mu.Unlock()
	b := newPane(p.sizeNow(), p.name, p.startDir, domain.Program{Args: p.args, Sandbox: p.boxed}, notify, retitled)
	b.token, b.resume, b.agentDir, b.kind, b.ending = p.token, p.resume, p.agentDir, p.kind, p.ending
	b.oscTitle, b.titledBy, b.oscDir, b.typedInto = p.oscTitle, p.titledBy, p.oscDir, true
	b.inner, b.root = p.inner, p.root
	b.waiting.Store(p.waiting.Load())
	return b
}

// redraw has the program in front draw its screen again, if it is one that does so
// as its window changes size.
func redraw(terminal *tty) {
	if group, ok := foreground(terminal); ok {
		_ = unix.Kill(-group, unix.SIGWINCH)
	}
}

// CanAdopt reports why a pane could not be made from what HandOver saved of one.
func CanAdopt(state []byte) error {
	p, pid, err := restorePane(state, func(domain.NoticeKind, string) {}, func() {})
	if err != nil {
		return err
	}
	p.closeInput()
	if pid <= 0 {
		return errNoProcess
	}
	return nil
}

// atOnce does something for each number below n, as many at a time as there are
// processors, since a long history takes a while to write down.
func atOnce(n int, do func(int)) {
	var all sync.WaitGroup
	next := make(chan int)
	for range min(n, runtime.GOMAXPROCS(0)) {
		all.Go(func() {
			for i := range next {
				do(i)
			}
		})
	}
	for i := range n {
		next <- i
	}
	close(next)
	all.Wait()
}

func descriptor(f syscall.Conn) (int, error) {
	conn, err := f.SyscallConn()
	if err != nil {
		return 0, err
	}
	fd := 0
	err = conn.Control(func(open uintptr) { fd = int(open) })
	return fd, err
}
