package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/socket"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// msgTimeout is how long floe msg waits for the server to answer.
const msgTimeout = 10 * time.Second

const msgUsage = `usage: floe msg <message> [arguments]

Tells floe to do something, for scripts. Run inside floe, a message acts on
the window it is run in; run outside, on the focused window of the most
recently used session.

Messages:
`

// sendMessage sends one message to the running server and waits for the
// result. It never starts a server: there would be nothing to act on.
func sendMessage(args []string) error {
	if len(args) == 1 && (args[0] == "help" || args[0] == "-h" || args[0] == "--help") {
		return listMessages(os.Stdout)
	}
	cmd, err := input.ParseMessage(args)
	if err != nil {
		return err
	}
	pane, err := currentPane()
	if err != nil {
		return err
	}
	build, err := buildID()
	if err != nil {
		return err
	}

	path := os.Getenv(insideEnv)
	if path == "" {
		path = socket.DefaultPath()
	}
	conn, err := socket.Dial(path)
	if err != nil {
		return socket.ErrNotRunning
	}
	client, err := remote.Dial(conn, build)
	var other *remote.OtherBuildError
	if errors.As(err, &other) {
		return otherBuild(other.Release)
	}
	if err != nil {
		return err
	}
	defer client.Close()

	select {
	case r := <-client.Request(domain.Scripted{Pane: pane, Command: cmd}):
		return r.Err
	case <-time.After(msgTimeout):
		return errors.New("the floe server did not answer")
	}
}

// currentPane is the pane floe msg runs in, or zero outside floe.
func currentPane() (domain.PaneID, error) {
	v := os.Getenv(paneEnv)
	if v == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%s=%q is not a pane; unset it to act on the focused window", paneEnv, v)
	}
	return domain.PaneID(n), nil
}

// listMessages prints every message with what it does.
func listMessages(w io.Writer) error {
	fmt.Fprint(w, msgUsage)
	tw := tabwriter.NewWriter(w, 0, 0, 3, ' ', 0)
	for _, m := range input.Messages() {
		usage := m.Name
		if m.Args != "" {
			usage += " " + m.Args
		}
		fmt.Fprintf(tw, "  %s\t%s\n", usage, m.Help)
	}
	return tw.Flush()
}
