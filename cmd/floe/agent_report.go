package main

import (
	"fmt"
	"io"
	"os"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/domain"
)

// hookTimeout bounds how long a hook waits for the server, so a stuck
// server slows an agent down by no more than this.
const hookTimeout = 2 * time.Second

// maxHookInput is the most of a hook's input read: far more than any
// prompt, but a bound all the same.
const maxHookInput = 64 << 20

// reportAgent tells the server what the agent in this pane is doing.
func reportAgent(args []string) error {
	flags := newFlags("report")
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
		return fmt.Errorf("agent report: %w", err)
	}
	pane, err := currentPane()
	if err != nil {
		return err
	}
	if pane == 0 {
		return fmt.Errorf("agent report only works inside a floe window (%s is not set)", paneEnv)
	}
	return report(pane, *kind, state, *message, msgTimeout)
}

// reportFromHook reports what a hook's input says. It returns why it did
// not, for tests; the hook itself ignores it.
func reportFromHook(args []string, parseErr error, kind string) error {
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
	state, ok := hooks.ClaudeState(in)
	if len(args) > 0 {
		state, err = domain.ParseAgentState(args[0])
		ok = err == nil
	}
	if !ok {
		return fmt.Errorf("event %q says nothing about the state", in.Event)
	}
	return report(pane, kind, state, in.Message, hookTimeout)
}

// readHookInput reads the JSON a hook is given on stdin. When stdin is a
// terminal, as when someone tries the hook by hand, there is none.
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

// report sends one report to the server, waiting up to d for it.
func report(pane domain.PaneID, kind string, state domain.AgentState, message string, d time.Duration) error {
	client, err := dialInside()
	if err != nil {
		return err
	}
	defer client.Close()
	return requestWithin(client, domain.ReportAgent{
		Pane:    pane,
		Kind:    kind,
		State:   state,
		Message: message,
		// Hooks may run side by side; the latest report wins.
		Seq: time.Now().UnixNano(),
	}, d).Err
}
