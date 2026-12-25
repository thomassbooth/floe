package cli

import (
	"cmp"
	"encoding/json"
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
		return lifecycle.NowIs{Status: agent.StatusNeedsSomeone, Text: message}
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

var (
	errNotInside  = errors.New("not inside floe")
	errNotItsHook = errors.New("another agent ran the hook as its own")
)

// reportFromHook returns its error only for tests; the hook ignores it.
func (a *App) reportFromHook(args []string, parseErr error, kind string) error {
	// Hooks may run side by side, so what they say counts as of their start.
	now := time.Now()
	harness, known := hooks.HarnessNamed(cmp.Or(kind, hooks.DefaultHarness))
	pane, err := currentPane()
	if err != nil || pane == 0 && harness.Shared == nil {
		return errNotInside
	}
	if parseErr != nil {
		return parseErr
	}
	// First, as the agent may be about to exit.
	above := process.Ancestors(os.Getpid())
	from := harness.AgentOf(above, process.Args)
	if known && hooks.RunByAnother(harness.Name, argsOf(from), os.Getenv(agentEnv)) {
		return errNotItsHook
	}
	data, err := readHookInput(os.Stdin)
	if err != nil {
		return err
	}
	if !known || harness.Read == nil {
		return a.observe(unknownHook(data, args, kind, pane, now, above), nil)
	}
	return a.observeHook(harness, data, args, pane, now, from)
}

// agentEnv is how a wrapper says which agent it runs.
const agentEnv = "FLOE_AGENT"

// argsOf returns what the first of some processes was started with, if any.
func argsOf(from []lifecycle.Process) []string {
	if len(from) == 0 {
		return nil
	}
	return process.Args(from[0].PID)
}

// observeHook passes on what a hook says that was run by the first of from, whose
// others are above that.
func (a *App) observeHook(h hooks.Harness, data []byte, args []string, pane domain.PaneID, at time.Time, from []lifecycle.Process) error {
	in, err := h.Read(data)
	if err != nil {
		return err
	}
	out := hookObservations(in, args)
	if h.Shared != nil && len(from) > 0 && h.Shared(argsOf(from)) {
		return a.observe(domain.ObserveAgent{Observations: seenFrom(out, 0, at, nil), Call: in.Call}, nil)
	}
	if pane == 0 {
		return errNotInside
	}
	seen := domain.ObserveAgent{Pane: pane, Observations: seenFrom(out, pane, at, from), Dir: in.Dir, Call: in.Call}
	return a.observe(seen, func(client Server) error {
		return addContext(os.Stdout, client, in, pane)
	})
}

// hookObservations goes by the event. Where a hook installed by an older floe
// names the state and the event says nothing, that state counts.
func hookObservations(in hooks.Report, args []string) []lifecycle.Observation {
	if len(in.Observations) > 0 {
		return in.Observations
	}
	if named, ok := namedState(args, in.Message); ok {
		return []lifecycle.Observation{{Who: in.Who, What: named}}
	}
	return nil
}

// unknownHook goes by the state that the hook's command names, if any. The
// events of a harness that floe does not know could mean anything, so of the
// input it takes only what floe agent help asks for, and the directory.
func unknownHook(data []byte, args []string, kind string, pane domain.PaneID, at time.Time, above []lifecycle.Process) domain.ObserveAgent {
	var in struct {
		Message string `json:"message"`
		Dir     string `json:"cwd"`
	}
	_ = json.Unmarshal(data, &in) // the state counts whatever the input is
	named, ok := namedState(args, in.Message)
	if !ok {
		return domain.ObserveAgent{}
	}
	return domain.ObserveAgent{Pane: pane, Observations: []lifecycle.Observation{saidOf(named, kind, pane, at, above)}, Dir: in.Dir}
}

func namedState(args []string, message string) (lifecycle.Claim, bool) {
	if len(args) == 0 {
		return nil, false
	}
	state, err := domain.ParseAgentState(args[0])
	return stateClaim(state, message), err == nil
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

// seenFrom adds where and when to what a hook says happened that was run by the
// first of from, whose others are above that. From is empty if the agent is gone,
// and pane is 0 if the hook does not know its window.
func seenFrom(out []lifecycle.Observation, pane domain.PaneID, at time.Time, from []lifecycle.Process) []lifecycle.Observation {
	for i := range out {
		out[i].At = at
		if pane != 0 {
			out[i].Who.Window = strconv.Itoa(int(pane))
		}
		if len(from) > 0 {
			out[i].Who.Process, out[i].Who.Outer = from[0], from[1:]
		}
	}
	return out
}

// addContext prints what the hook adds to the agent's context, if anything.
func addContext(stdout io.Writer, client Server, in hooks.Report, pane domain.PaneID) error {
	if in.Context == nil {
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
	_, err := fmt.Fprintf(stdout, "%s\n", in.Context(r.Windows[i], neighbours(r.Windows, pane, in.Dir)))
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
