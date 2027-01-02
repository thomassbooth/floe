package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/handover"
	releases "github.com/thomassbooth/floe/internal/adapter/release"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/adapter/store"
	"github.com/thomassbooth/floe/internal/adapter/terminal"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/service"
)

// The flags by which a server runs the floe that is to take its place. Older releases
// pass them, so they keep their names and what they mean.
const (
	canTakeFlag    = "can-take"
	handedOverFlag = "handed-over"
)

const (
	// busyLimit is how long to wait until the service can be stopped. An agent that starts
	// can take 15 seconds to read the prompt that it is to be typed.
	busyLimit = 20 * time.Second
	// checkLimit is far longer than reading the state takes. Nothing moves in any window
	// meanwhile.
	checkLimit = 10 * time.Second
)

// giver hands the running server over to a newer floe.
type giver struct {
	svc      *service.Service
	path     string
	lock     *socket.Lock
	listener net.Listener
	ends     *endSignal
	logs     *serverLog
	// sessions and jobs are nil if nothing is kept between runs.
	sessions *store.File
	jobs     *store.Jobs
	gates    *windowGates
}

// handOver returns only if the server goes on.
func (g giver) handOver(exe, to string, hold func() (goOn func())) error {
	// Of two that asked at once, the later one may ask what has become of the first.
	if !releases.Newer(to, release()) {
		return fmt.Errorf("floe %s is not newer than %s", to, release())
	}
	log.Printf("handing over to floe %s, %s", to, exe)
	ctx, cancel := context.WithTimeout(context.Background(), busyLimit)
	defer cancel()
	err := g.svc.HandOver(ctx, func(h domain.Handover, endWork func()) error {
		defer hold()()
		return g.pass(exe, h, endWork)
	})
	log.Print("not handed over: ", err)
	return err
}

func (g giver) pass(exe string, h domain.Handover, endWork func()) error {
	lock, stateLock := g.lock.Files()
	listener, err := socket.ListenerFile(g.listener)
	if err != nil {
		return err
	}
	state := handover.State{Release: release(), Socket: g.path, Lock: lock, StateLock: stateLock, Listener: listener, Handover: h}
	if g.sessions != nil {
		// Nothing is being saved meanwhile.
		state.SessionsRefused, state.JobsRefused = g.sessions.Refused(), g.jobs.Refused()
	}
	gates, goOn, err := g.gates.hold()
	if err != nil {
		return err
	}
	defer goOn()
	state.Gates = gates
	f, err := handover.Write(handoverDir(), state)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := handover.Check(exe, []string{"server", fmt.Sprintf("--%s=%d", canTakeFlag, handover.CheckFile)}, f, checkLimit); err != nil {
		return err
	}
	endWork()
	if g.ends.ignore() {
		return errors.New("the server was told to end")
	}
	defer g.ends.listen()
	g.logs.flush()
	fd := int(f.Fd())
	return handover.Replace(exe, []string{"server", "--" + handedOverFlag + "=" + strconv.Itoa(fd)}, append(state.Files(), fd))
}

// handoverDir is where the state is written, which has no name there.
func handoverDir() string {
	path, err := store.DefaultPath()
	if err != nil || os.MkdirAll(filepath.Dir(path), 0o700) != nil {
		return ""
	}
	return filepath.Dir(path)
}

// sayCanTakeOver tells an older server whether this floe could go on from its state. It
// touches nothing else, as that server may go on.
func sayCanTakeOver(fd int) error {
	state, err := handover.Read(os.NewFile(uintptr(fd), "state"))
	if err != nil {
		return err
	}
	if err := service.CanTakeOver(state.Handover); err != nil {
		return err
	}
	for _, p := range state.Panes {
		if err := terminal.CanAdopt(p.State); err != nil {
			return fmt.Errorf("pane %d: %w", p.ID, err)
		}
	}
	fmt.Println(handover.Ready)
	return nil
}

// takeOver begins with what the server before this one, in the same process, passed on.
func takeOver(fd int) (beginning, error) {
	if err := handover.KeepToSelf(); err != nil {
		return beginning{}, err
	}
	f := os.NewFile(uintptr(fd), "state")
	defer f.Close()
	state, err := handover.Read(f)
	if err != nil {
		return beginning{}, err
	}
	lock, listener, err := socket.Adopt(state.Lock, state.StateLock, state.Listener)
	if err != nil {
		return beginning{}, err
	}
	log.Printf("taking over from floe %s, with %d programs", state.Release, len(state.Panes))
	return beginning{path: state.Socket, lock: lock, listener: listener, from: &state}, nil
}

// endSignal has SIGTERM, from kill-server, end the server.
type endSignal struct {
	end func()
	// acted is read to end the server, and seen only by ignore.
	acted, seen chan os.Signal
}

func listenForEnd(end func()) *endSignal {
	s := &endSignal{end: end, acted: make(chan os.Signal, 1), seen: make(chan os.Signal, 1)}
	s.listen()
	go func() {
		for range s.acted {
			s.end()
		}
	}()
	return s
}

func (s *endSignal) listen() {
	signal.Notify(s.seen, syscall.SIGTERM)
	signal.Notify(s.acted, syscall.SIGTERM)
}

// ignore stops listening and reports whether the signal has come before, in which case the
// server ends. From here on the signal ends the process at once, so that none is lost
// between one server and the next. All is saved by then.
func (s *endSignal) ignore() (came bool) {
	signal.Stop(s.acted)
	signal.Stop(s.seen)
	if len(s.seen) == 0 {
		return false
	}
	s.end()
	return true
}
