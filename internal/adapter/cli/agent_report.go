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
	return a.report(msgTimeout, domain.ReportAgent{
		Pane: pane, Kind: *kind, State: state, Message: *message, Seq: time.Now().UnixNano(),
	})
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

// reportFromHook returns its error only for tests; the hook ignores it.
func (a *App) reportFromHook(args []string, parseErr error, kind string) error {
	// Hooks may run side by side, so the order they started in orders
	// their reports.
	now := time.Now()
	seq := now.UnixNano()
	pane, err := currentPane()
	if err != nil || pane == 0 {
		return fmt.Errorf("not inside floe")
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
	observed := seenFrom(hooks.ClaudeObservations(in), pane, now, above)
	reports, reportsErr := hookReports(in, args)
	if reportsErr != nil && len(observed) == 0 {
		return reportsErr
	}
	for i := range reports {
		reports[i].Pane, reports[i].Kind, reports[i].Seq = pane, kind, seq
		reports[i].Conversation = in.SessionID
		// A subagent may work in a worktree of its own.
		if in.AgentID == "" {
			reports[i].Dir = in.Dir
		}
	}
	client, err := a.opts.Dial()
	if err != nil {
		return err
	}
	defer client.Close()
	err = reportsErr
	if err == nil {
		if err = send(client, hookTimeout, reports...); err == nil {
			err = addContext(os.Stdout, client, in, pane)
		}
	}
	if len(observed) == 0 {
		return err
	}
	return errors.Join(err, requestWithin(client, domain.ObserveAgent{Observations: observed}, hookTimeout).Err)
}

// observeCodex leaves out the reports for what floe shows today, which for Codex
// goes by its screen.
func (a *App) observeCodex(data []byte, pane domain.PaneID, at time.Time, above []lifecycle.Process) error {
	in, err := hooks.ParseCodexInput(data)
	if err != nil {
		return err
	}
	observed := seenFrom(hooks.CodexObservations(in), pane, at, above)
	if len(observed) == 0 {
		return nil
	}
	client, err := a.opts.Dial()
	if err != nil {
		return err
	}
	defer client.Close()
	return requestWithin(client, domain.ObserveAgent{Observations: observed}, hookTimeout).Err
}

// seenFrom adds where and when to what a hook run below the processes above says
// happened. The nearest is the shell that runs the hook's command, and the one
// that started it is the agent.
func seenFrom(out []lifecycle.Observation, pane domain.PaneID, at time.Time, above []lifecycle.Process) []lifecycle.Observation {
	for i := range out {
		out[i].At = at
		out[i].Who.Window = strconv.Itoa(int(pane))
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

// hookReports works out a hook's reports. Hooks installed by an older
// floe name the state in args, which then wins.
func hookReports(in hooks.ClaudeInput, args []string) ([]domain.ReportAgent, error) {
	if len(args) > 0 {
		state, err := domain.ParseAgentState(args[0])
		if err != nil {
			return nil, err
		}
		return []domain.ReportAgent{{State: state, Message: in.Message}}, nil
	}
	reports, ok := hooks.ClaudeReport(in)
	if !ok {
		return nil, fmt.Errorf("event %q says nothing about the agent", in.Event)
	}
	return reports, nil
}

// readHookInput finds no input when stdin is a terminal, as when someone
// tries the hook by hand.
func readHookInput(stdin *os.File) ([]byte, error) {
	if info, err := stdin.Stat(); err != nil || info.Mode()&os.ModeCharDevice != 0 {
		return []byte("{}"), nil
	}
	return io.ReadAll(io.LimitReader(stdin, maxHookInput))
}

func (a *App) report(d time.Duration, reports ...domain.ReportAgent) error {
	client, err := a.opts.Dial()
	if err != nil {
		return err
	}
	defer client.Close()
	return send(client, d, reports...)
}

func send(client Server, d time.Duration, reports ...domain.ReportAgent) error {
	for _, r := range reports {
		if err := requestWithin(client, r, d).Err; err != nil {
			return err
		}
	}
	return nil
}
