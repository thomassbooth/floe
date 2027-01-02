package cli

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/script"
)

const defaultStartTimeout = 30 * time.Second

// promptTimeout outlasts the server's own wait for an agent that is starting.
const promptTimeout = 20 * time.Second

var errAgentExited = &exitError{code: exitGone, err: errors.New("the agent exited")}

var errInterrupted = &exitError{code: 130, err: errors.New("interrupted")}

type sighting struct {
	agent domain.Agent
	gone  bool
	// prompt is what the server last said of a prompt that it follows.
	prompt domain.PromptFollowed
}

// limit is a time limit on a follow: when c fires, expired says whether
// the follow ends, and how.
type limit struct {
	c       <-chan time.Time
	expired func() error
}

var errTimedOut = errors.New("timed out")

// timeLimit is no limit when d is 0.
func timeLimit(d time.Duration) limit {
	return limit{c: after(d), expired: func() error {
		return &exitError{code: exitTimeout, err: errTimedOut}
	}}
}

// follow calls seen with a window's agent, and again whenever the server
// says something that may have changed it, until seen is done or fails or a
// limit ends it. It needs no polling, as the server tells of every change.
func (c *serverConn) follow(win domain.WindowInfo, seen func(sighting) (bool, error), limits ...limit) error {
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
	// failed is why the windows could not be listed. What the server told before that is
	// still to come, and may say why it ended.
	var failed error
	var giveUp <-chan time.Time
	for {
		if c.guard {
			now.agent, now.prompt.Agent = guarded(now.agent), guarded(now.prompt.Agent)
		}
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
		case <-giveUp:
			return failed
		case ev, ok := <-c.events():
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
			case domain.PromptFollowed:
				now.prompt = ev
			case domain.SessionsChanged:
				if len(ev.Sessions) == 0 {
					// The server ends with its last window, and lists none any more.
					now.gone = true
					continue
				}
				// It does not say which windows there are, and a list that
				// a newer one replaced is never sent, so a count that is the
				// same may hide one that closed as another opened.
				all, _, err := c.windows()
				if err != nil {
					failed, giveUp = err, after(msgTimeout)
					continue
				}
				giveUp = nil
				now.gone = !slices.ContainsFunc(all, func(w domain.WindowInfo) bool { return w.Pane == win.Pane })
			case domain.Detached:
				return errLostServer
			}
		}
	}
}

// after returns nil, which never receives, for no limit.
func after(d time.Duration) <-chan time.Time {
	if d <= 0 {
		return nil
	}
	return time.After(d)
}

var untilStates = []string{"idle", "working", "blocked", "quiet", "done", "exit"}

// until says whether s is what wait --until wants, and how the wait ends
// if so. seenAgent tells an agent that has gone from one yet to start.
func until(want string, s sighting, seenAgent bool) (bool, error) {
	a := s.agent
	switch {
	case want == "exit":
		return s.gone || (seenAgent && !a.Active()), nil
	case s.gone:
		return true, &exitError{code: exitGone, err: errors.New("the window closed")}
	case seenAgent && !a.Active():
		return true, errAgentExited
	case a.Failed && (want == "done" || want == "idle"):
		return true, failedError(a)
	case want == "done":
		switch a.State {
		case domain.AgentIdle:
			return true, nil
		case domain.AgentBlocked:
			return true, blockedError(a)
		case domain.AgentQuiet:
			return true, errQuiet
		}
		return false, nil
	}
	return a.Active() && a.State.String() == want, nil
}

// errQuiet leaves it to whoever waits to look, as floe cannot tell.
var errQuiet = &exitError{code: exitQuiet, err: errors.New("the agent has gone quiet: it is done, or waiting for an answer; floe agent read shows its screen")}

// errUnsure keeps an answer to someone else from being taken for one's own.
var errUnsure = &exitError{code: 1, err: errors.New("the agent has worked on more than your question, and floe cannot tell which answer is yours; floe agent read shows its screen")}

func blockedError(a domain.Agent) error {
	return &exitError{code: exitBlocked, err: errors.New(blockedText(a))}
}

func blockedText(a domain.Agent) string {
	msg := "the agent is blocked, waiting for an answer"
	if a.Message.Any() {
		msg += ": " + a.Message.ForUser()
	}
	return msg
}

func failedError(a domain.Agent) error {
	msg := "the agent's turn failed"
	if a.Message.Any() {
		msg += ": " + a.Message.ForUser()
	}
	return &exitError{code: exitFailed, err: errors.New(msg)}
}

func (a *App) waitAgent(args []string) error {
	flags := newFlags("agent wait")
	want := flags.String("until", "done", "the state to wait for")
	timeout := flags.Duration("timeout", 0, "how long to wait at most")
	sandboxText := flags.Bool(sandboxTextFlag, false, sandboxTextHelp)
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
	conn, err := a.connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	target := "."
	if len(rest) == 1 {
		target = rest[0]
	}
	win, windows, err := conn.resolve(target)
	if *want == "exit" && errors.Is(err, script.ErrNoTarget) && byNumber(target) {
		return nil // closed before the wait began
	}
	if err != nil {
		return err
	}
	conn.guard = !*sandboxText && a.forAgentOutside(conn, windows, startedByAgent)
	seenAgent := false
	err = conn.follow(win, func(s sighting) (bool, error) {
		seenAgent = seenAgent || s.agent.Active()
		return until(*want, s, seenAgent)
	}, timeLimit(*timeout))
	return describe(err, win, "to be "+*want)
}

// byNumber reports whether target gives its window's number, as agent start
// prints it. A name that fits no window may be a slip.
func byNumber(target string) bool {
	_, err := strconv.Atoi(target[strings.LastIndex(target, ":")+1:])
	return err == nil
}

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

func (a *App) promptAgent(args []string) error {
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
	conn, err := a.connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	win, windows, err := conn.resolve(rest[0])
	if err != nil {
		return err
	}
	conn.guard = a.forAgentOutside(conn, windows, startedByAgent)
	_, err = conn.prompt(win, domain.PromptAgent{Text: rest[1], Follow: *wait}, *startTimeout, *timeout)
	return err
}

// prompt has p typed into an agent's window. To follow it is to wait for the agent
// to start within startTimeout, then to stop within timeout of the prompt, and
// returns the last thing it said, if that is known. win is the agent as it was
// just before.
//
// The server follows the turn that the prompt started, for an agent that reports
// its turns. Of any other only the state is known. A quick one may finish before
// floe hears it working, so any change of state after the prompt counts as
// starting.
func (c *serverConn) prompt(win domain.WindowInfo, p domain.PromptAgent, startTimeout, timeout time.Duration) (said string, err error) {
	if strings.TrimSpace(p.Text) == "" {
		return "", usageErr(errors.New("agent prompt: the prompt is empty"))
	}
	p.Pane = win.Pane
	if c.guard {
		win.Agent = guarded(win.Agent)
	}
	typed := requestWithin(c.client, p, promptTimeout)
	if err := typed.Err; err != nil {
		switch {
		case errors.Is(err, domain.ErrAgentBlocked):
			return "", describe(blockedError(win.Agent), win, "")
		case errors.Is(err, domain.ErrAgentQuiet):
			return "", describe(&exitError{code: exitQuiet, err: errors.New(err.Error() + ", so nothing was typed; floe agent read shows its screen, and floe send-keys types anyway")}, win, "")
		}
		return "", err
	}
	if typed.PromptKept {
		kept := blockedText(win.Agent) + "\nIt gets the prompt once that is answered in its window."
		if p.Follow {
			return "", describe(&exitError{code: exitBlocked, err: errors.New(kept)}, win, "")
		}
		fmt.Fprintf(os.Stderr, "floe: %s: %s\n", win.Target(), kept)
	}
	if !p.Follow {
		return "", nil
	}
	before := win.Agent
	kind := before.Kind
	started := false
	toStart := limit{c: after(startTimeout), expired: func() error {
		if started {
			return nil
		}
		return &exitError{code: exitTimeout, err: errors.New("the agent did not start working on the prompt; " + reportHint(kind))}
	}}
	err = c.follow(win, func(s sighting) (bool, error) {
		a := s.agent
		kind = cmp.Or(a.Kind, kind)
		if typed.PromptFollowed {
			started = s.prompt.Started || s.prompt.Over
			if !s.gone && !s.prompt.Over {
				return false, nil
			}
			a, said = s.prompt.Agent, s.prompt.Said.ForUser()
			if p.Ask && s.prompt.Unsure && a.State == domain.AgentIdle {
				return true, errUnsure
			}
		}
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
			return true, errAgentExited
		case a.State == domain.AgentBlocked:
			return true, blockedError(a)
		case a.State == domain.AgentQuiet:
			return true, errQuiet
		case a.Failed:
			return true, failedError(a)
		}
		return a.State == domain.AgentIdle, nil
	}, toStart, timeLimit(timeout))
	return said, describe(err, win, "to finish with the prompt")
}
