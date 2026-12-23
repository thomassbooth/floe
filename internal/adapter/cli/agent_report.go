package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/adapter/worktree"
	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// hookTimeout bounds how much a stuck server can slow an agent down.
const hookTimeout = 2 * time.Second

// maxHookInput is far more than any prompt, but a bound all the same.
const maxHookInput = 64 << 20

func (a *App) reportAgent(args []string) error {
	flags := newFlags("agent report")
	kind := flags.String("kind", "", "the agent's name, such as claude")
	message := flags.String("message", "", "what a blocked agent is asking")
	hook := flags.Bool("hook", false, "run as an agent's hook")
	rest, err := parseArgs(flags, args)
	if *hook {
		// A hook must never fail loudly: whatever goes wrong, the agent
		// carries on as if floe were not there.
		_ = a.reportFromHook(rest, err, *kind)
		return nil
	}
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 1, "a STATE: idle, working, blocked or none"); err != nil {
		return err
	}
	state, err := domain.ParseAgentState(rest[0])
	if err != nil {
		return usageErr(fmt.Errorf("agent report: %w", err))
	}
	pane, err := currentPane()
	if err != nil {
		return err
	}
	if pane == 0 {
		return fmt.Errorf("agent report only works inside a floe window (%s is not set)", PaneEnv)
	}
	now := time.Now()
	client, err := a.opts.Dial()
	if err != nil {
		return err
	}
	defer client.Close()
	said := []lifecycle.Observation{saidOf(stateClaim(state, *message), *kind, pane, now, process.Ancestors(os.Getpid()))}
	return requestWithin(client, domain.ObserveAgent{Pane: pane, Observations: said}, msgTimeout).Err
}

// saidOf puts a state that an agent reports in the words of its lifecycle. Any
// of the processes above may be the agent, as it can run the command itself, by
// a shell or by a script of its own, and so can someone at the window's prompt.
func saidOf(claim lifecycle.Claim, kind string, pane domain.PaneID, at time.Time, above []lifecycle.Process) lifecycle.Observation {
	return lifecycle.Observation{
		Who:  lifecycle.Origin{Harness: kind, Window: strconv.Itoa(int(pane)), Outer: above},
		At:   at,
		What: claim,
	}
}

func stateClaim(state domain.AgentState, message string) lifecycle.Claim {
	switch state {
	case domain.AgentWorking:
		return lifecycle.NowIs{Status: agent.StatusWorking}
	case domain.AgentBlocked:
		return lifecycle.NowIs{Status: agent.StatusNeedsInput, Text: message}
	case domain.AgentIdle:
		return lifecycle.NowIs{Status: agent.StatusIdle}
	}
	return lifecycle.Ended{Reason: agent.Finished}
}

func (a *App) describeAgent(args []string) error {
	flags := newFlags("agent describe")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 1, 1, "a TEXT: one sentence on what the agent is doing"); err != nil {
		return err
	}
	conn, err := a.connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	if conn.here == 0 {
		return fmt.Errorf("agent describe only works inside a floe window (%s is not set)", PaneEnv)
	}
	return requestWithin(conn.client, domain.DescribeAgent{Pane: conn.here, Text: rest[0]}, msgTimeout).Err
}

var errNotInside = errors.New("not inside floe")

// reportFromHook returns its error only for tests; the hook ignores it.
func (a *App) reportFromHook(args []string, parseErr error, kind string) error {
	// Hooks may run side by side, so what they say counts as of their start.
	now := time.Now()
	pane, err := currentPane()
	if err != nil || pane == 0 && kind != "codex" {
		return errNotInside
	}
	if parseErr != nil {
		return parseErr
	}
	// First, as the agent may be about to exit.
	above := process.Ancestors(os.Getpid())
	data, err := readHookInput(os.Stdin)
	if err != nil {
		return err
	}
	if kind == "codex" {
		return a.observeCodex(data, pane, now, above)
	}
	in, err := hooks.ParseClaudeInput(data)
	if err != nil {
		return err
	}
	seen := domain.ObserveAgent{Pane: pane, Observations: hookObservations(in, args, kind, pane, now, above), Call: hooks.ClaudeCall(in)}
	// A subagent may work in a worktree of its own.
	if in.AgentID == "" {
		seen.Dir = in.Dir
	}
	return a.observe(seen, func(client Server) error {
		return addContext(os.Stdout, client, in, pane)
	})
}

// hookObservations goes by the event. Where a hook installed by an older floe
// names the state and the event says nothing, that state counts, as it does for
// an agent whose events floe does not know.
func hookObservations(in hooks.ClaudeInput, args []string, kind string, pane domain.PaneID, at time.Time, above []lifecycle.Process) []lifecycle.Observation {
	var named lifecycle.Claim
	if len(args) > 0 {
		if state, err := domain.ParseAgentState(args[0]); err == nil {
			named = stateClaim(state, in.Message)
		}
	}
	if named != nil && kind != "" && kind != "claude" {
		return []lifecycle.Observation{saidOf(named, kind, pane, at, above)}
	}
	out := hooks.ClaudeObservations(in)
	if named != nil && len(out) == 0 {
		out = []lifecycle.Observation{{
			Who:  lifecycle.Origin{Harness: "claude", Conversation: in.SessionID, Child: in.AgentID},
			What: named,
		}}
	}
	return seenFrom(out, pane, at, above)
}

func (a *App) observeCodex(data []byte, pane domain.PaneID, at time.Time, above []lifecycle.Process) error {
	in, err := hooks.ParseCodexInput(data)
	if err != nil {
		return err
	}
	if len(above) > 1 && hooks.CodexShared(process.Args(above[1].PID)) {
		return a.observe(domain.ObserveAgent{Observations: seenFrom(hooks.CodexObservations(in), 0, at, nil)}, nil)
	}
	if pane == 0 {
		return errNotInside
	}
	return a.observe(domain.ObserveAgent{Pane: pane, Observations: seenFrom(hooks.CodexObservations(in), pane, at, above)}, nil)
}

// observe sends what a hook says happened, if anything, and then does what is
// only for the agent that the window belongs to.
func (a *App) observe(seen domain.ObserveAgent, then func(Server) error) error {
	if len(seen.Observations) == 0 {
		return nil
	}
	client, err := a.opts.Dial()
	if err != nil {
		return err
	}
	defer client.Close()
	r := requestWithin(client, seen, hookTimeout)
	if r.Err != nil || r.RunByAnother || then == nil {
		return r.Err
	}
	return then(client)
}

// seenFrom adds where and when to what a hook run below the processes above says
// happened. The nearest is the shell that runs the hook's command, and the one
// that started it is the agent. Pane is 0 if the hook does not know its window.
func seenFrom(out []lifecycle.Observation, pane domain.PaneID, at time.Time, above []lifecycle.Process) []lifecycle.Observation {
	for i := range out {
		out[i].At = at
		if pane != 0 {
			out[i].Who.Window = strconv.Itoa(int(pane))
		}
		if len(above) > 1 {
			out[i].Who.Process, out[i].Who.Outer = above[1], above[2:]
		}
	}
	return out
}

// addContext prints what the hook adds to the agent's context, if anything.
func addContext(stdout io.Writer, client Server, in hooks.ClaudeInput, pane domain.PaneID) error {
	if !hooks.ClaudeAddsContext(in) {
		return nil
	}
	r := requestWithin(client, domain.ListWindows{}, hookTimeout)
	if r.Err != nil {
		return r.Err
	}
	i := slices.IndexFunc(r.Windows, func(w domain.WindowInfo) bool { return w.Pane == pane })
	if i < 0 {
		return fmt.Errorf("no window has pane %d", pane)
	}
	_, err := fmt.Fprintf(stdout, "%s\n", hooks.ClaudeContext(r.Windows[i], neighbours(r.Windows, pane, in.Dir)))
	return err
}

// neighbours are the other agents at work in the repository holding dir, or
// the hook's own directory if dir is empty.
func neighbours(windows []domain.WindowInfo, pane domain.PaneID, dir string) []hooks.Neighbour {
	if dir == "" {
		dir, _ = os.Getwd()
	}
	here, ok := worktree.Find(dir)
	if !ok {
		return nil
	}
	var out []hooks.Neighbour
	for _, w := range activeOnly(windows) {
		if w.Pane == pane {
			continue
		}
		if there, ok := worktree.Find(w.Agent.Path); ok && there.SameRepo(here) {
			out = append(out, hooks.Neighbour{Window: w, SameCheckout: there.SameRoot(here)})
		}
	}
	return out
}

// readHookInput finds no input when stdin is a terminal, as when someone
// tries the hook by hand.
func readHookInput(stdin *os.File) ([]byte, error) {
	if info, err := stdin.Stat(); err != nil || info.Mode()&os.ModeCharDevice != 0 {
		return []byte("{}"), nil
	}
	return io.ReadAll(io.LimitReader(stdin, maxHookInput))
}
