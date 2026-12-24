package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"text/tabwriter"
	"time"

	"github.com/thomassbooth/floe/internal/stage"
)

const (
	defaultProfile = 10 * time.Second
	// maxProfile keeps traces small enough to open.
	maxProfile = time.Minute
)

func (a *App) profileCommand() command {
	return command{
		name: "profile", group: groupOther,
		args:    "[DURATION] [--out DIR]",
		summary: "record what floe spends its time on, if it is slow",
		help: `  DURATION     how long to record, such as 5s; 10s if not given, 1m at most
  --out DIR    where to put the files; else a new temporary directory

It records the server and every terminal attached to it at once, while they
run: start it, then do what is slow. The table it prints times each step
from a program printing to the screen showing it, by the clock:
  parse     the server reads a program's output into its window's screen
  handle    the server carries out a command, such as a key or a resize
  publish   the server tells clients about new layouts and agents
  copy      the server copies a window's screen for a client
  send      a message is written to the other side
  fetch     the client waits for a window's screen
  paint     the client draws the windows onto its canvas
  render    the client turns the canvas into text for the terminal

The files are for Go's own tools: "go tool pprof FILE.cpu.pprof" shows where
the CPU time goes, and "go tool trace FILE.trace" what happened when.`,
		run: a.profile,
	}
}

func (a *App) profile(args []string) error {
	flags := newFlags("profile")
	out := flags.String("out", "", "where to put the files")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if err := wantArgs(flags, rest, 0, 1, "one DURATION at most"); err != nil {
		return err
	}
	d := defaultProfile
	if len(rest) == 1 {
		if d, err = time.ParseDuration(rest[0]); err != nil || d <= 0 || d > maxProfile {
			return usageErr(fmt.Errorf("profile: %q is not a duration up to 1m, such as 5s", rest[0]))
		}
	}
	dir, err := profileDir(*out)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "recording for %s...\n", d)
	all, err := a.opts.Profile(dir, d)
	if err != nil {
		_ = os.Remove(dir) // only if nothing is in it
		return err
	}
	return printProfile(os.Stdout, all)
}

// profileDir returns an absolute path, as the server runs somewhere else.
func profileDir(out string) (string, error) {
	if out == "" {
		dir, err := os.MkdirTemp("", "floe-profile-")
		if err != nil {
			return "", fmt.Errorf("profile: %w", err)
		}
		return dir, nil
	}
	dir, err := filepath.Abs(out)
	if err == nil {
		err = os.MkdirAll(dir, 0o700)
	}
	if err != nil {
		return "", fmt.Errorf("profile: %w", err)
	}
	return dir, nil
}

func printProfile(w io.Writer, all []stage.Recording) error {
	var failed []error
	for _, r := range all {
		if r.Err != "" {
			failed = append(failed, fmt.Errorf("%s: %s", r.Process, r.Err))
			continue
		}
		fmt.Fprintf(w, "%s: %.1f%% CPU over %s\n", r.Process, 100*r.CPU.Seconds()/r.Took.Seconds(), r.Took.Round(100*time.Millisecond))
		tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', tabwriter.AlignRight)
		fmt.Fprintln(tw, "step\ttimes/s\tmean\tlongest\ttotal\t")
		for _, s := range r.Timings {
			fmt.Fprintf(tw, "%s\t%.0f\t%s\t%s\t%s\t\n", s.Name, float64(s.Count)/r.Took.Seconds(),
				short(s.Total/time.Duration(s.Count)), short(s.Max), short(s.Total))
		}
		_ = tw.Flush()
		for _, f := range r.Files {
			fmt.Fprintf(w, "  %s\n", f)
		}
		fmt.Fprintln(w)
	}
	return errors.Join(failed...)
}

func short(d time.Duration) string {
	switch {
	case d >= time.Second:
		return d.Round(10 * time.Millisecond).String()
	case d >= time.Millisecond:
		return d.Round(10 * time.Microsecond).String()
	}
	return d.Round(100 * time.Nanosecond).String()
}
