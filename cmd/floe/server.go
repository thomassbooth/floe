package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/thomassbooth/floe/internal/adapter/check"
	"github.com/thomassbooth/floe/internal/adapter/cli"
	"github.com/thomassbooth/floe/internal/adapter/handover"
	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/sandbox"
	"github.com/thomassbooth/floe/internal/adapter/settings"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/adapter/store"
	"github.com/thomassbooth/floe/internal/adapter/terminal"
	"github.com/thomassbooth/floe/internal/adapter/worktree"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/service"
)

// insideEnv holds the server's socket in every pane, so floe can tell it
// runs inside itself.
const insideEnv = "FLOE"

// binEnv holds a path to the server's floe binary in every pane, so an agent's hooks
// reach the server with a floe of the same build, also after an upgrade.
const binEnv = "FLOE_BIN"

// gateEnv holds the path of a pane's gate, by which floe reaches the server from inside a
// sandbox. It counts only without insideEnv, which a sandbox must not pass on.
const gateEnv = "FLOE_GATE"

func runServer(args []string) error {
	flags := flag.NewFlagSet("server", flag.ContinueOnError)
	fd := flags.Int("ready-fd", -1, "descriptor to report readiness on")
	canTake := flags.Int(canTakeFlag, -1, "descriptor of a state to say of whether it can be taken over")
	handed := flags.Int(handedOverFlag, -1, "descriptor of the state to take over")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *canTake >= 0 {
		return sayCanTakeOver(*canTake)
	}
	ready := func(string) {}
	if *fd >= 0 {
		f := os.NewFile(uintptr(*fd), "ready")
		reported := false
		ready = func(line string) {
			if reported {
				return
			}
			reported = true
			_, _ = fmt.Fprintln(f, line)
			_ = f.Close()
		}
		defer ready("") // closing tells the client the server gave up
	}

	// Stderr is the server log, where the runtime also writes a crash.
	log.SetPrefix(fmt.Sprintf("floe server %d: ", os.Getpid()))
	logs := newServerLog(os.Stderr, maxLogHeld)
	log.SetOutput(logs)
	if err := serve(ready, logs, *handed); err != nil {
		ready(err.Error())
		log.Print(err)
		logs.flush()
		return toldError{err}
	}
	return nil
}

// toldError is known already: from the server log, where printing it as well
// could wait for a stuck disk forever, or at the other end of a bridge.
type toldError struct{ error }

func (e toldError) Unwrap() error { return e.error }

// serve takes over the state in the open file handed, unless that is negative.
func serve(ready func(string), logs *serverLog, handed int) error {
	// The server has no terminal; only SIGTERM, from kill-server, stops it.
	// Catch and drop the others rather than ignore them: programs started
	// in panes would inherit ignoring them, and Ctrl+C would not work.
	dropped := make(chan os.Signal, 1)
	signal.Notify(dropped, syscall.SIGHUP, syscall.SIGINT)
	defer signal.Stop(dropped)
	go func() {
		for range dropped {
		}
	}()

	var begun beginning
	var err error
	if handed >= 0 {
		begun, err = takeOver(handed)
	} else {
		begun, err = beginAnew()
	}
	if errors.Is(err, socket.ErrRunning) {
		ready(readyRunning)
		return nil
	}
	if err != nil {
		return err
	}
	path, lock, listener := begun.path, begun.lock, begun.listener
	defer lock.Release()
	// Before the lock goes, so that the log is whole once kill-server returns.
	defer logs.flush()
	defer os.Remove(path)

	build, err := buildID()
	if err != nil {
		return err
	}
	machine, err := store.Machine()
	if err != nil {
		log.Print(err)
	}
	shell, err := terminal.DefaultShell()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find floe binary: %w", err)
	}
	// Where a session's first window opens if nobody names another folder.
	startedIn, _ := os.Getwd()
	gates := openGates(path, begun.from)
	boxes := newSandboxes(gates, shell, exe)
	boxes.adopt(begun.from)
	host := terminal.NewHost(terminal.Options{
		Shell:   shell,
		Env:     []string{"TERM=xterm-256color", "COLORTERM=truecolor", insideEnv + "=" + path, binEnv + "=" + lastingPath(exe)},
		PaneEnv: cli.PaneEnv,

		PaneOpens:    gates.paneEnv,
		PaneOver:     boxes.over,
		Sandbox:      boxes.start,
		MakesSandbox: boxes.makes,
		HeldHead:     func(dir string) (string, bool) { return sandbox.HeadOf(sandboxProgram(), dir) },
		Unboxed:      func(why string) []string { return []string{exe, "unboxed", shell, why} },
	})
	defer host.Close()
	defer gates.shutdown()
	processes := process.NewWatcher()
	defer processes.Close()
	checks := newChecks()
	defer checks.Close()
	sessions, jobs := openStores()
	trees := newTrees()
	defer trees.Close()
	options := service.Options{
		Title:     filepath.Base(shell),
		Processes: processes,
		Checks:    checks,
		MaxChecks: maxChecks(),
		Worktrees: trees,
		Sandbox:   boxes.runs,
		Words:     cli.Words{},
		StartedIn: startedIn,
	}
	if sessions != nil {
		options.Store, options.Jobs = sessions, jobs
	}
	if from := begun.from; from != nil {
		options.From = &from.Handover
		if sessions != nil {
			sessions.Refuse(from.SessionsRefused)
			jobs.Refuse(from.JobsRefused)
		}
	}
	svc := service.New(host, options)
	boxes.begin(host, svc)
	gates.begin(func(pane domain.PaneID, peer int) remote.Confined { return boxes.confine(pane, peer) })
	defer followConfig(host, svc, boxes)()

	runCtx, stopRun := context.WithCancel(context.Background())
	defer stopRun()
	ends := listenForEnd(stopRun)
	defer ends.ignore()
	ran := make(chan error, 1)
	go func() {
		// Deferred for a panic, so that its trace follows what led to it.
		defer logs.flush()
		ran <- svc.Run(runCtx)
	}()

	serveCtx, stopServing := context.WithCancel(context.Background())
	defer stopServing()
	srv := remote.NewServer(func() remote.LocalClient { return svc.Connect() }, func() ([]string, bool) { return survey(svc, host) }, recordAs("server"), build, release(), machine)
	giving := giver{svc: svc, path: path, lock: lock, listener: listener, ends: ends, logs: logs, sessions: sessions, jobs: jobs, gates: gates}
	srv.OnHandOver(giving.handOver)
	served := make(chan error, 1)
	go func() { served <- srv.Serve(serveCtx, listener) }()

	log.Printf("%s listening on %s", release(), path)
	ready(readyListening)

	// The service stops when the last session ends or on SIGTERM; then
	// serving stops, once clients have heard. If serving fails first, stop
	// the service, which saves sessions on the way out.
	var runErr, serveErr error
	select {
	case runErr = <-ran:
		stopServing()
		serveErr = <-served
	case serveErr = <-served:
		stopRun()
		runErr = <-ran
	}
	log.Print("stopped")
	if runErr != nil && !errors.Is(runErr, context.Canceled) {
		return runErr
	}
	return serveErr
}

// beginning is what a server holds before it serves.
type beginning struct {
	path     string
	lock     *socket.Lock
	listener net.Listener
	// from is what the server before it handed over, or nil.
	from *handover.State
}

func beginAnew() (beginning, error) {
	at := defaultPlace()
	lock, err := at.Acquire()
	if err != nil {
		return beginning{}, err
	}
	if lock.Unshared != nil {
		log.Print("a floe started with another TMPDIR or FLOE_RUNTIME_DIR may not find this server: ", lock.Unshared)
	}
	listener, err := socket.Listen(at.Path, lock)
	if err != nil {
		lock.Release()
		return beginning{}, err
	}
	return beginning{path: at.Path, lock: lock, listener: listener}, nil
}

// maxChecks is how many checks may run at once by what floe.conf says as the server starts,
// or 0 if it does not. The service has to know before it takes up those of saved jobs.
func maxChecks() int {
	path, err := settings.ConfigPath()
	if err != nil {
		return 0
	}
	// With a mistake in it this is empty.
	conf, _ := settings.ReadConfig(path)
	return checksOf(conf)
}

func checksOf(conf settings.Config) int {
	if conf.Checks == nil {
		return 0
	}
	return *conf.Checks
}

// followConfig keeps the server to what floe.conf says of it, until the function
// it returns is called. Clients tell the user of mistakes, which change nothing.
func followConfig(host *terminal.Host, svc *service.Service, boxes *sandboxes) (stop func()) {
	path, err := settings.ConfigPath()
	if err != nil {
		return func() {}
	}
	read := func() {
		if conf, errs := settings.ReadConfig(path); len(errs) == 0 {
			host.NameAgents(conf.Agents, conf.NotAgents)
			svc.LimitChecks(checksOf(conf))
			boxes.follow(conf)
		}
	}
	files := settings.Watch(settings.WatchInterval, path)
	read()
	stopped := make(chan struct{})
	go func() {
		for {
			select {
			case <-stopped:
				return
			case <-files.Changed():
				read()
			}
		}
	}()
	return func() {
		files.Close()
		close(stopped)
	}
}

// openStores returns nil without a place for the files: sessions and jobs are
// then not kept between runs.
func openStores() (*store.File, *store.Jobs) {
	path, err := store.DefaultPath()
	if err != nil {
		log.Print("sessions will not be saved: ", err)
		return nil, nil
	}
	return store.New(path), store.NewJobs(path)
}

func serverLogPath() (string, error) {
	path, err := store.DefaultPath()
	if err != nil {
		return "", fmt.Errorf("find the server log: %w", err)
	}
	return filepath.Join(filepath.Dir(path), "server.log"), nil
}

// maxServerLog is the size past which a server that starts puts the log aside
// and begins a new one.
const maxServerLog = 1 << 20

// openServerLog adds to the log there is, which says how the last server
// ended: after a crash that is first read once floe runs again. A log grown
// large is kept beside it as server.log.old, in place of the one before.
func openServerLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("open the server log: %w", err)
	}
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() > maxServerLog {
		// If it cannot be moved it only grows on.
		_ = os.Rename(path, path+".old")
	}
	// Appending also keeps lines whole when two clients start a server at once:
	// both servers then write here, until the one that came second ends.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open the server log: %w", err)
	}
	return f, nil
}

// newTrees returns what asks git about the worktrees of tasks. Without a place for
// them it makes no checkouts for reviewers, and tasks go unreviewed.
func newTrees() *worktree.Git {
	path, err := store.DefaultPath()
	if err != nil {
		return worktree.NewGit("", repositoryOf)
	}
	return worktree.NewGit(store.ScratchDir(path), repositoryOf)
}

// newChecks returns what runs the checks of tasks and jobs.
func newChecks() *check.Runner {
	opts := check.Options{
		// They are in no window, whose agent they could pass for.
		// Nor does a check in a sandbox get options for it that are not the user's own file.
		Unset: append(terminal.PaneOnly(), insideEnv, binEnv, gateEnv, cli.PaneEnv, sandbox.OptionsEnv),
		Limit: domain.MaxCheckTime,
	}
	// Without a place for it, what checks print is not kept, and they run all the same.
	if path, err := store.DefaultPath(); err == nil {
		opts.Dir = store.OutputsDir(path)
	}
	return check.NewRunner(opts)
}
