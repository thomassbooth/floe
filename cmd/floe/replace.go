package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

	releases "github.com/thomassbooth/floe/internal/adapter/release"
	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/socket"
)

var errServerKept = errors.New("the running server was left as it is")

// dialToAttach connects like dialServer, for someone at a terminal. If the
// server is an older release, it is to hand over to this one, which ends nothing. If it
// cannot, it is replaced: at once if that ends nothing, else if they agree.
func dialToAttach(at socket.Place) (*remote.Client, error) {
	client, err := dialServer(at, startOne)
	other, older := isOlder(err)
	if !older {
		return client, err
	}
	// Whatever comes of it, someone else may have been first. Why it failed is in the
	// server's log.
	_ = askToHandOver(at)
	client, err = dialServer(at, startOne)
	if other, older = isOlder(err); !older {
		return client, err
	}
	found, err := surveyServer(at)
	if err != nil {
		return nil, other
	}
	if !found.Known || len(found.Running) > 0 {
		if !atTerminal() {
			return nil, other
		}
		if !agrees(other, found.Running) {
			return nil, errServerKept
		}
		// Someone else may have replaced it by now, and begun to use the new one.
		client, err := dialServer(at, startOne)
		if _, older := isOlder(err); !older {
			return client, err
		}
	}
	if err := killServer(); err != nil && !errors.Is(err, socket.ErrNotRunning) {
		return nil, err
	}
	return dialServer(at, startOne)
}

// isOlder reports whether a server could not be used as it is an older release than this
// floe. A build that is not a release says nothing of which is newer, and one being tried
// out must not take over the server in use.
func isOlder(err error) (other otherBuildError, older bool) {
	return other, errors.As(err, &other) && releases.Newer(release(), other.Release)
}

// handOverPatience is longer than the server takes at most. It answers sooner if it
// gives up.
const handOverPatience = 40 * time.Second

// askToHandOver has the running server run this floe in its place.
func askToHandOver(at socket.Place) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	conn, err := at.Dial()
	if err != nil {
		return err
	}
	_ = conn.SetDeadline(time.Now().Add(handOverPatience))
	return remote.HandOver(conn, exe, release())
}

func surveyServer(at socket.Place) (remote.Surveyed, error) {
	conn, err := at.Dial()
	if err != nil {
		return remote.Surveyed{}, err
	}
	_ = conn.SetDeadline(time.Now().Add(2 * surveyTimeout))
	return remote.Survey(conn)
}

// agrees asks whether to replace a server that runs something. running is empty
// if the server could not say what.
func agrees(other otherBuildError, running []string) bool {
	fmt.Fprintf(os.Stderr, "The running floe server %s.\n", other.what())
	if len(running) == 0 {
		fmt.Fprintln(os.Stderr, "Restarting it keeps windows and layouts, but stops the programs in them.")
	} else {
		fmt.Fprintln(os.Stderr, "Restarting it keeps windows and layouts, but stops:")
		for _, r := range running {
			fmt.Fprintln(os.Stderr, "  "+printable(r))
		}
	}
	return confirm("Restart it now?")
}

// confirm asks on the terminal. Anything but a yes is a no.
func confirm(question string) bool {
	fmt.Fprint(os.Stderr, question+" [y/N] ")
	answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	switch strings.ToLower(strings.TrimSpace(answer)) {
	case "y", "yes":
		return true
	}
	return false
}

// printable keeps a program's name from controlling the terminal.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if !strconv.IsPrint(r) {
			return '?'
		}
		return r
	}, s)
}

// atTerminal reports whether someone can be asked. /dev/null is a device too, so
// that says nothing.
func atTerminal() bool {
	return term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stderr.Fd())
}
