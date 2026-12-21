package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/domain"
)

const agentUsage = `usage: floe agent <command> [arguments]

Works with the coding agents running in floe's windows.

Commands:
  report STATE [--kind NAME] [--message TEXT]
                say what the agent in this window is doing: idle, working,
                blocked, or none once it has exited. For an agent's hooks
`

// runAgent runs one of the floe agent commands.
func runAgent(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(agentUsage)
		return nil
	}
	switch args[0] {
	case "report":
		return reportAgent(args[1:])
	}
	fmt.Fprint(os.Stderr, agentUsage)
	return fmt.Errorf("unknown agent command %q", args[0])
}

// reportAgent tells the server what the agent in this pane is doing.
func reportAgent(args []string) error {
	flags := flag.NewFlagSet("agent report", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	kind := flags.String("kind", "", "the agent's name, such as claude")
	message := flags.String("message", "", "what a blocked agent is asking")
	state, rest := "", args
	if len(rest) > 0 && rest[0] != "" && rest[0][0] != '-' {
		state, rest = rest[0], rest[1:]
	}
	if err := flags.Parse(rest); err != nil {
		return fmt.Errorf("agent report: %w", err)
	}
	if state == "" && flags.NArg() == 1 {
		state = flags.Arg(0)
	} else if flags.NArg() > 0 {
		return fmt.Errorf("agent report: unexpected %q", flags.Arg(0))
	}
	st, err := domain.ParseAgentState(state)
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
	client, err := dialInside()
	if err != nil {
		return err
	}
	defer client.Close()
	return request(client, domain.ReportAgent{
		Pane:    pane,
		Kind:    *kind,
		State:   st,
		Message: *message,
		// Hooks may run side by side; the latest report wins.
		Seq: time.Now().UnixNano(),
	}).Err
}

// dialInside connects to the server this pane belongs to, or outside floe
// to the default one. It never starts a server.
func dialInside() (*remote.Client, error) {
	path := os.Getenv(insideEnv)
	if path == "" {
		path = socket.DefaultPath()
	}
	return dialServer(path, giveUp)
}

// request sends a command and waits for its result.
func request(client *remote.Client, cmd domain.Command) domain.Result {
	select {
	case r := <-client.Request(cmd):
		return r
	case <-time.After(msgTimeout):
		return domain.Result{Err: errors.New("the floe server did not answer")}
	}
}
