package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/socket"
)

var errServerKept = errors.New("the running server was left as it is")

// dialToAttach connects like dialServer, for someone at a terminal. If the
// server is an older release, it is replaced: at once if that ends nothing, else
// if they agree.
func dialToAttach(path string) (*remote.Client, error) {
	client, err := dialServer(path, startOne)
	var other otherBuildError
	// A build that is not a release says nothing of which is newer, and one being
	// tried out must not take over the server in use.
	if !errors.As(err, &other) || !newerRelease(release(), other.Release) {
		return client, err
	}
	running, known, err := surveyServer(path)
	if err != nil {
		return nil, other
	}
	if !known || len(running) > 0 {
		if !atTerminal() {
			return nil, other
		}
		if !agrees(other, running) {
			return nil, errServerKept
		}
		// Someone else may have replaced it by now, and begun to use the new one.
		if client, err := dialServer(path, startOne); err == nil {
			return client, nil
		}
	}
	if err := killServer(); err != nil && !errors.Is(err, socket.ErrNotRunning) {
		return nil, err
	}
	return dialServer(path, startOne)
}

func surveyServer(path string) (running []string, known bool, err error) {
	conn, err := socket.Dial(path)
	if err != nil {
		return nil, false, err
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
	fmt.Fprint(os.Stderr, "Restart it now? [y/N] ")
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

func atTerminal() bool {
	for _, f := range []*os.File{os.Stdin, os.Stderr} {
		info, err := f.Stat()
		if err != nil || info.Mode()&os.ModeCharDevice == 0 {
			return false
		}
	}
	return true
}

var releaseForm = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// newerRelease reports whether both are releases, and a is the later one.
func newerRelease(a, b string) bool {
	numbers := func(s string) []int {
		var out []int
		for _, part := range releaseForm.FindStringSubmatch(s) {
			if n, err := strconv.Atoi(part); err == nil {
				out = append(out, n)
			}
		}
		return out
	}
	x, y := numbers(a), numbers(b)
	return len(x) == 3 && len(y) == 3 && slices.Compare(x, y) > 0
}
