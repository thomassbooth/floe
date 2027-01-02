package main

import (
	"log"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/thomassbooth/floe/internal/adapter/cli"
	"github.com/thomassbooth/floe/internal/adapter/handover"
	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/adapter/sandbox"
	"github.com/thomassbooth/floe/internal/adapter/settings"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/adapter/terminal"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/service"
)

// guestPass are the variables that a sandbox which the user starts by hand in a window gets,
// if fsb's options file allows them. It gets no path of floe: the one in a window is a link,
// which a sandbox is not let read, so that an agent's hooks go by where floe is installed.
var guestPass = []string{gateEnv, cli.PaneEnv}

// sandboxes starts the programs of windows in sandboxes. It is made before the host and the
// service that it needs, which begin fills in.
type sandboxes struct {
	runs  *sandbox.Runs
	gates *windowGates
	// began is closed once host and svc are set.
	began chan struct{}
	host  *terminal.Host
	svc   *service.Service
	// program is the path of fsb that floe.conf names, and offer whether windows offer their
	// gate to a sandbox started by hand.
	program atomic.Pointer[string]
	offer   atomic.Bool
}

func newSandboxes(gates *windowGates, shell, exe string) *sandboxes {
	s := &sandboxes{gates: gates, began: make(chan struct{})}
	s.offer.Store(true)
	// Before anything starts: a window that is restored is not to find another fsb than
	// the one that the user names.
	if path, err := settings.ConfigPath(); err == nil {
		conf, _ := settings.ReadConfig(path)
		s.program.Store(&conf.SandboxProgram)
		s.offer.Store(conf.SandboxGate == nil || *conf.SandboxGate)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		log.Print("floe cannot start sandboxes: ", err)
	}
	// A sandbox is let read the file itself, which a link does not stand for.
	self, err := filepath.EvalSymlinks(exe)
	if err != nil {
		log.Print("floe cannot start sandboxes: ", err)
		self = ""
	}
	s.runs = sandbox.New(sandbox.Options{
		Program: func() string {
			if named := s.program.Load(); named != nil {
				return *named
			}
			return ""
		},
		Self: self, Shell: shell, Home: home, Fit: cli.InsideSandbox,
		Gate: gates.pathFor,
		Drop: gates.close,
		Dir: func(pane domain.PaneID) (string, bool) {
			<-s.began
			return s.host.ProcessDir(pane)
		},
		Told: func(pane, group, gate domain.PaneID, run string) {
			<-s.began
			s.svc.Sandboxed(pane, group, gate, run)
		},
		GateEnv: gateEnv, BinEnv: binEnv,
		Pass:  append([]string{cli.PaneEnv}, terminal.PaneOnly()...),
		Unset: []string{insideEnv},
	})
	gates.guests = func(gate string) []string {
		if !s.offer.Load() || home == "" {
			return nil
		}
		options := sandbox.Guests{Home: home, Gates: gates.dir, Pass: guestPass}.Options(gate)
		if options == "" {
			return nil
		}
		// After what the user has there already.
		if own := os.Getenv(sandbox.OptionsEnv); own != "" {
			options = own + "\n" + options
		}
		return []string{sandbox.OptionsEnv + "=" + options}
	}
	return s
}

// start is terminal.Options.Sandbox.
func (s *sandboxes) start(pane domain.PaneID, dir string, prog domain.Program, env []string) (terminal.Sandboxed, error) {
	start, err := s.runs.Start(pane, dir, prog, env)
	return terminal.Sandboxed{Args: start.Args, Env: start.Env, Dir: start.Dir, Root: start.Root}, err
}

// makes is terminal.Options.MakesSandbox.
func (s *sandboxes) makes(args []string) bool {
	var program string
	if named := s.program.Load(); named != nil {
		program = *named
	}
	return sandbox.Makes(args, program)
}

// over is terminal.Options.PaneOver. The gate of a window in a run is the run's, and ends
// with that.
func (s *sandboxes) over(pane domain.PaneID) {
	if !s.runs.Over(pane) {
		s.gates.close(pane)
	}
}

// adopt goes on with the runs that the server before this one had up.
func (s *sandboxes) adopt(from *handover.State) {
	if from == nil {
		return
	}
	open, born := make(map[domain.PaneID]bool), make(map[domain.PaneID]bool)
	for _, sess := range from.Sessions {
		for _, w := range sess.Windows {
			open[w.Pane] = true
		}
	}
	var held []sandbox.Held
	for _, c := range from.Confined {
		if c.Born {
			born[c.Pane] = true
			held = append(held, sandbox.Held{Pane: c.Pane, Group: c.Group, Gate: c.Gate, Run: c.Run})
		}
	}
	s.runs.Adopt(held, s.gates.path, func(pane domain.PaneID) bool { return open[pane] && !born[pane] })
}

// begin lets the sandboxes ask the host and tell the service.
func (s *sandboxes) begin(host *terminal.Host, svc *service.Service) {
	s.host, s.svc = host, svc
	close(s.began)
	go s.runs.Learn()
}

// follow takes what floe.conf says of sandboxes.
func (s *sandboxes) follow(conf settings.Config) {
	s.program.Store(&conf.SandboxProgram)
	s.offer.Store(conf.SandboxGate == nil || *conf.SandboxGate)
	clipboard := conf.SandboxClipboard != nil && *conf.SandboxClipboard
	s.host.AllowClipboard(clipboard)
	s.svc.SetSandboxing(sandboxingOf(conf), clipboard)
}

func sandboxingOf(conf settings.Config) domain.Sandboxing {
	switch conf.Sandbox {
	case settings.SandboxAgents:
		return domain.SandboxingAgents
	case settings.SandboxAll:
		return domain.SandboxingAll
	}
	return domain.SandboxingOff
}

// confine returns the connection of somebody who connected to the gate of a pane. The
// system says which process that is, and through those above it which window of the
// sandbox it is in, where it can see them.
func (s *sandboxes) confine(gate domain.PaneID, peer int) *service.Confined {
	<-s.began
	above := []int{peer}
	for _, p := range process.Ancestors(peer) {
		above = append(above, p.PID)
	}
	seen := s.host.PaneOf(above)
	return s.svc.Confine(gate, seen, cli.SpeakerOf(peer, os.Getpid()))
}

// guestGates is what fsb's options file has to allow for the server at a socket's path.
func guestGates(path string) (sandbox.Guests, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return sandbox.Guests{}, err
	}
	// The folder is made with the server, and fsb goes by where it really is.
	dir := socket.GateDir(path)
	for at, rest := dir, ""; ; {
		real, err := filepath.EvalSymlinks(at)
		if err == nil {
			dir = filepath.Join(real, rest)
			break
		}
		parent := filepath.Dir(at)
		if parent == at {
			break
		}
		at, rest = parent, filepath.Join(filepath.Base(at), rest)
	}
	return sandbox.Guests{Home: home, Gates: dir, Pass: guestPass}, nil
}
