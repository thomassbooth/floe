package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// defaultStartTimeout is how long prompt --wait gives an agent to start
// working on a prompt.
const defaultStartTimeout = 30 * time.Second

// errInterrupted ends a wait that was interrupted, as by ctrl+c.
var errInterrupted = &exitError{code: 130, err: errors.New("interrupted")}

// sighting is what a follow knows of the window it follows.
type sighting struct {
	agent domain.Agent
	// gone is set once the window has closed.
	gone bool
}

// limit is a time limit on a follow: when c fires, expired says whether
// the follow ends, and how.
type limit struct {
	c       <-chan time.Time
	expired func() error
}

// errTimedOut ends a follow that reached its time limit.
var errTimedOut = errors.New("timed out")

// timeLimit ends a follow once d has passed, unless d is 0.
func timeLimit(d time.Duration) limit {
	return limit{c: after(d), expired: func() error {
		return &exitError{code: exitTimeout, err: errTimedOut}
	}}
}

// follow calls seen with what is known of a window's agent, then again
// whenever the server says something that may have changed it, until seen
// says it is done or returns an error, or one of at most two limits ends
// it. It needs no polling: the server tells every client about every
// agent, and about every session's windows.
func (c *serverConn) follow(win domain.WindowInfo, windows []domain.WindowInfo, seen func(sighting) (bool, error), limits ...limit) error {
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(interrupted)
	limits = append(limits, limit{}, limit{})
	first, second := limits[0], limits[1]
	expire := func(l *limit) error {
		l.c = nil
		return l.expired()
	}

	now := sighting{agent: win.Agent}
	count := countIn(windows, win.Session)
	for {
		if done, err := seen(now); done || err != nil {
			return err
		}
		select {
		case <-first.c:
			if err := expire(&first); err != nil {
				return err
			}
		case <-second.c:
			if err := expire(&second); err != nil {
				return err
			}
		case <-interrupted:
			return errInterrupted
		case ev, ok := <-c.client.Events():
			if !ok {
				return errLostServer
			}
			switch ev := ev.(type) {
			case domain.AgentsChanged:
				now.agent = domain.Agent{}
				for _, w := range ev.Agents {
					if w.Pane == win.Pane {
						now.agent = w.Agent
					}
				}
			case domain.SessionsChanged:
				// A window closing changes its session's count of
				// windows; only then is the list worth asking for.
				n := -1
				for _, s := range ev.Sessions {
					if s.ID == win.Session {
						n = s.Windows
					}
				}
				if n == count {
					continue
				}
				count = n
				all, _, err := c.windows()
				if err != nil {
					return err
				}
				now.gone = !slices.ContainsFunc(all, func(w domain.WindowInfo) bool { return w.Pane == win.Pane })
			case domain.Detached:
				return errLostServer
			}
		}
	}
}

// countIn counts a session's windows.
func countIn(windows []domain.WindowInfo, session domain.SessionID) int {
	n := 0
	for _, w := range windows {
		if w.Session == session {
			n++
		}
	}
	return n
}

// after returns a channel that receives once d has passed, or nil, which
// never does, for no limit.
func after(d time.Duration) <-chan time.Time {
	if d <= 0 {
		return nil
	}
	return time.After(d)
}

// untilStates are the states floe agent wait can wait for.
var untilStates = []string{"idle", "working", "blocked", "done", "exit"}

// until says whether a sighting is what wait --until wants, and how the
// wait ends if so. seenAgent is whether an agent has been seen in the
// window during the wait, so that exit means one that has gone.
func until(want string, s sighting, seenAgent bool) (bool, error) {
	a := s.agent
	switch {
	case want == "exit":
		return s.gone || (seenAgent && !a.Active()), nil
	case s.gone:
		return true, &exitError{code: exitGone, err: errors.New("the window closed")}
	case want == "done":
		switch a.State {
		case domain.AgentIdle:
			return true, nil
		case domain.AgentBlocked:
			return true, blockedError(a)
		}
		return false, nil
	}
	return a.Active() && a.State.String() == want, nil
}

// blockedError says that an agent is waiting for an answer, and what it
// asked if it said.
func blockedError(a domain.Agent) error {
	msg := "the agent is blocked, waiting for an answer"
	if a.Message != "" {
		msg += ": " + a.Message
	}
	return &exitError{code: exitBlocked, err: errors.New(msg)}
}

// waitAgent waits for an agent to reach a state.
func waitAgent(args []string) error {
	flags := newFlags("agent wait")
	want := flags.String("until", "done", "the state to wait for")
	timeout := flags.Duration("timeout", 0, "how long to wait at most")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 1, "a TARGET"); err != nil {
		return err
	}
	if !slices.Contains(untilStates, *want) {
		return usageErr(fmt.Errorf("agent wait: --until takes %s, not %q", strings.Join(untilStates, ", "), *want))
	}
	conn, err := connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	win, windows, err := conn.resolve(first(rest))
	if err != nil {
		return err
	}
	seenAgent := false
	err = conn.follow(win, windows, func(s sighting) (bool, error) {
		seenAgent = seenAgent || s.agent.Active()
		return until(*want, s, seenAgent)
	}, timeLimit(*timeout))
	return describe(err, win, "to be "+*want)
}

// describe adds which window a wait was for, and what for, to how it
// ended.
func describe(err error, win domain.WindowInfo, what string) error {
	var e *exitError
	switch {
	case !errors.As(err, &e) || e == errInterrupted || e == errLostServer:
		return err
	case errors.Is(err, errTimedOut):
		return &exitError{code: exitTimeout, err: fmt.Errorf("timed out waiting for %s %s", win.Target(), what)}
	}
	return &exitError{code: e.code, err: fmt.Errorf("%s: %w", win.Target(), e.err)}
}

func first(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// promptAgent types a prompt into an agent, and with --wait waits for it
// to work on it.
func promptAgent(args []string) error {
	flags := newFlags("agent prompt")
	wait := flags.Bool("wait", false, "wait for the agent to work on the prompt")
	timeout := flags.Duration("timeout", 0, "how long --wait waits at most")
	startTimeout := flags.Duration("start-timeout", defaultStartTimeout, "how long --wait waits for the agent to start working")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 2, 2, "a TARGET and the TEXT of the prompt"); err != nil {
		return err
	}
	conn, err := connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	win, windows, err := conn.resolve(rest[0])
	if err != nil {
		return err
	}
	return conn.prompt(win, windows, rest[1], *wait, *startTimeout, *timeout)
}

// prompt types text into an agent's window and presses enter. With wait
// it then waits for the agent to take the prompt and finish with it: to
// start working, within startTimeout, and then to stop, within timeout
// of the prompt. win holds the agent as it was just before.
//
// An agent that takes a prompt quickly may already have finished before
// floe hears of it, so starting is not only being seen working but any
// change of state after the prompt.
func (c *serverConn) prompt(win domain.WindowInfo, windows []domain.WindowInfo, text string, wait bool, startTimeout, timeout time.Duration) error {
	if strings.TrimSpace(text) == "" {
		return usageErr(errors.New("agent prompt: the prompt is empty"))
	}
	if err := request(c.client, domain.PromptAgent{Pane: win.Pane, Text: text}).Err; err != nil {
		if err.Error() == domain.ErrAgentBlocked.Error() {
			return describe(blockedError(win.Agent), win, "")
		}
		return err
	}
	if !wait {
		return nil
	}
	before := win.Agent
	started := false
	toStart := limit{c: after(startTimeout), expired: func() error {
		if started {
			return nil
		}
		return &exitError{code: exitTimeout, err: errors.New("the agent did not start working on the prompt; does it report its state? (floe agent install claude)")}
	}}
	err := c.follow(win, windows, func(s sighting) (bool, error) {
		a := s.agent
		if !started {
			started = a.State == domain.AgentWorking ||
				(before.Active() && a.Active() && a.Since.After(before.Since))
		}
		switch {
		case s.gone:
			return true, &exitError{code: exitGone, err: errors.New("the window closed")}
		case !started:
			return false, nil
		case !a.Active():
			return true, &exitError{code: exitGone, err: errors.New("the agent exited")}
		case a.State == domain.AgentBlocked:
			return true, blockedError(a)
		}
		return a.State == domain.AgentIdle, nil
	}, toStart, timeLimit(timeout))
	return describe(err, win, "to finish with the prompt")
}
