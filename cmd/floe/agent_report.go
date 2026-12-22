package main

import (
	"fmt"
	"io"
	"os"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/domain"
)

// hookTimeout bounds how much a stuck server can slow an agent down.
const hookTimeout = 2 * time.Second

// maxHookInput is far more than any prompt, but a bound all the same.
const maxHookInput = 64 << 20

func reportAgent(args []string) error {
	flags := newFlags("agent report")
	kind := flags.String("kind", "", "the agent's name, such as claude")
	message := flags.String("message", "", "what a blocked agent is asking")
	hook := flags.Bool("hook", false, "run as an agent's hook")
	rest, err := parseArgs(flags, args)
	if *hook {
		// A hook must never fail loudly: whatever goes wrong, the agent
		// carries on as if floe were not there.
		_ = reportFromHook(rest, err, *kind)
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
		return fmt.Errorf("agent report only works inside a floe window (%s is not set)", paneEnv)
	}
	return report(msgTimeout, domain.ReportAgent{
		Pane: pane, Kind: *kind, State: state, Message: *message, Seq: time.Now().UnixNano(),
	})
}

// reportFromHook returns its error only for tests; the hook ignores it.
func reportFromHook(args []string, parseErr error, kind string) error {
	// Hooks may run side by side, so the order they started in orders
	// their reports.
	seq := time.Now().UnixNano()
	pane, err := currentPane()
	if err != nil || pane == 0 {
		return fmt.Errorf("not inside floe")
	}
	if parseErr != nil {
		return parseErr
	}
	in, err := readHookInput(os.Stdin)
	if err != nil {
		return err
	}
	reports, err := hookReports(in, args)
	if err != nil {
		return err
	}
	for i := range reports {
		reports[i].Pane, reports[i].Kind, reports[i].Seq = pane, kind, seq
	}
	client, err := dialInside()
	if err != nil {
		return err
	}
	defer client.Close()
	if err := send(client, hookTimeout, reports...); err != nil {
		return err
	}
	return addContext(os.Stdout, client, in, pane)
}

// addContext prints what the hook adds to the agent's context, if anything.
func addContext(stdout io.Writer, client *remote.Client, in hooks.ClaudeInput, pane domain.PaneID) error {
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
	_, err := fmt.Fprintf(stdout, "%s\n", hooks.ClaudeContext(r.Windows[i]))
	return err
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
func readHookInput(stdin *os.File) (hooks.ClaudeInput, error) {
	if info, err := stdin.Stat(); err != nil || info.Mode()&os.ModeCharDevice != 0 {
		return hooks.ClaudeInput{}, nil
	}
	data, err := io.ReadAll(io.LimitReader(stdin, maxHookInput))
	if err != nil {
		return hooks.ClaudeInput{}, err
	}
	return hooks.ParseClaudeInput(data)
}

func report(d time.Duration, reports ...domain.ReportAgent) error {
	client, err := dialInside()
	if err != nil {
		return err
	}
	defer client.Close()
	return send(client, d, reports...)
}

func send(client *remote.Client, d time.Duration, reports ...domain.ReportAgent) error {
	for _, r := range reports {
		if err := requestWithin(client, r, d).Err; err != nil {
			return err
		}
	}
	return nil
}
