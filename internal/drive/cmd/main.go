// Command cmd builds floe from the checkout, starts it apart from the user's own,
// does what its arguments say and prints the screen after each step.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/drive"
)

const usage = `usage: go run ./internal/drive/cmd [flags] STEP...

Builds floe from this checkout, starts it with settings, sessions and a server of
its own, does each step and prints the screen after it. Exits 1 if a step fails.

Steps:
  ctrl+b, enter, %%    a key, by the names that floe send-keys takes
  any other text      typed as it is
  text:enter          typed as it is, also if it names a key
  click:10,5          a left click on a column and row, counted from 0
  resize:60x20        another size of the terminal
  wait:some text      waits until the screen shows it, for up to 10 seconds

Flags:
`

// waitLimit is for what a step waits for, and for floe to start.
const waitLimit = 10 * time.Second

func main() {
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), usage)
		flag.PrintDefaults()
	}
	o := options{size: size{80, 24}}
	flag.Var(&o.size, "size", "`COLUMNSxROWS` of the terminal")
	flag.Func("set", "a `line` of floe.conf, such as \"sidebar off\"; can be repeated", func(line string) error {
		o.settings = append(o.settings, line)
		return nil
	})
	flag.BoolVar(&o.last, "last", false, "print only the last screen")
	flag.Parse()
	steps, err := parseSteps(flag.Args())
	if err == nil {
		err = run(o, steps, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "drive:", err)
		os.Exit(1)
	}
}

type options struct {
	size     size
	settings []string
	last     bool
}

func run(o options, steps []step, out io.Writer) (err error) {
	// The runtime directory too, so the name is short: see drive.Place.
	dir, err := os.MkdirTemp("", "fd")
	if err != nil {
		return err
	}
	sweep, err := drive.StartSweeper(dir)
	if err != nil {
		return errors.Join(err, os.RemoveAll(dir))
	}
	defer sweep()

	binary := filepath.Join(dir, "bin", "floe")
	build := exec.Command("go", "build", "-o", binary, "github.com/thomassbooth/floe/cmd/floe")
	build.Stdout, build.Stderr = os.Stderr, os.Stderr
	if err := build.Run(); err != nil {
		return fmt.Errorf("build floe: %w", err)
	}
	place := drive.Place{
		Home: filepath.Join(dir, "home"), Shell: "/bin/sh", Profile: filepath.Join(dir, "profile.sh"),
		Config: filepath.Join(dir, "config"), State: filepath.Join(dir, "state"), Runtime: dir,
	}
	// Without animations a screen is never one of windows on their way. A setting
	// given later wins.
	conf := "animations off\n" + strings.Join(o.settings, "\n") + "\n"
	err = errors.Join(
		os.MkdirAll(place.Home, 0o755), os.MkdirAll(place.State, 0o755), os.MkdirAll(filepath.Join(place.Config, "floe"), 0o755),
		os.WriteFile(place.Profile, []byte("PS1='$ '\n"), 0o644),
		os.WriteFile(filepath.Join(place.Config, "floe", "floe.conf"), []byte(conf), 0o644),
	)
	if err != nil {
		return err
	}
	env := place.Env()
	t, err := drive.Start(drive.Options{Binary: binary, Env: env, Width: o.size.w, Height: o.size.h})
	if err != nil {
		return err
	}
	defer func() {
		t.Close()
		err = errors.Join(err, drive.StopServer(binary, env, place.Runtime, place.State))
	}()

	p := printer{out: out, last: o.last}
	defer func() { p.end() }()
	screen, came := t.WaitUntil(waitLimit, func(s string) bool { return strings.Contains(s, "$ ") })
	if !came {
		p.show("start", screen)
		return errors.New("floe showed no shell within 10 seconds")
	}
	settle(t)
	p.show("start", t.Screen())
	for _, s := range steps {
		select {
		case <-t.Done():
			return fmt.Errorf("floe had ended before %q", s.name)
		default:
		}
		err := s.do(t)
		settle(t)
		p.show(s.name, t.Screen())
		if err != nil {
			return fmt.Errorf("%s: %w", s.name, err)
		}
	}
	return nil
}

func settle(t *drive.Terminal) { t.Settle(200*time.Millisecond, 3*time.Second) }

// printer prints each screen, or with last only the one shown before the end.
type printer struct {
	out  io.Writer
	last bool
	kept string
}

func (p *printer) show(step, screen string) {
	var b strings.Builder
	fmt.Fprintf(&b, "== %s\n", step)
	for line := range strings.Lines(screen) {
		b.WriteString(strings.TrimRight(line, " \n") + "\n")
	}
	if p.kept = b.String(); !p.last {
		p.end()
	}
}

func (p *printer) end() {
	io.WriteString(p.out, p.kept)
	p.kept = ""
}
