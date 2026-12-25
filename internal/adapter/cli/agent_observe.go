package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/adapter/process"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/observe"
)

// maxObservedKind is what a window shows of a kind.
const maxObservedKind = 32

func (a *App) observeAgent(args []string) error {
	quiet := saysQuiet(args)
	stderr := io.Writer(os.Stderr)
	if quiet {
		stderr = io.Discard
	}
	o, err := a.newObserver(args, os.Stdout, stderr)
	if err == nil {
		defer o.hangUp()
		err = o.follow(os.Stdin)
	}
	if !quiet {
		return err
	}
	// Whoever writes the events could fail if nobody read them.
	_, _ = io.Copy(io.Discard, os.Stdin)
	return nil
}

// saysQuiet looks for --quiet by itself, as it also counts if the other flags make
// no sense.
func saysQuiet(args []string) bool {
	quiet := false
	for _, arg := range args {
		name, value, given := strings.Cut(arg, "=")
		if name == "--quiet" || name == "-quiet" {
			on, err := strconv.ParseBool(value)
			quiet = !given || err == nil && on
		}
	}
	return quiet
}

// observer passes on what an agent's hook or plugin says happened, line by line
// as it comes.
type observer struct {
	dial   func() (Server, error)
	stderr io.Writer
	// answers are for whoever writes the lines, on stdout.
	answers *answerWriter
	now     func() time.Time

	// who is all that the lines do not say of the agent, and own whether its
	// process is known and runs no other.
	who          lifecycle.Origin
	own          bool
	conversation string
	// pane is the window's unless a line names another, or 0.
	pane domain.PaneID
	// inside is set in a window of floe's. Elsewhere lines are only checked.
	inside bool

	server Server
	// lost is closed once the connection to server broke.
	lost chan struct{}
	last time.Time
	// failing is the last trouble with the server, until something gets through.
	failing string
}

func (a *App) newObserver(args []string, stdout, stderr io.Writer) (*observer, error) {
	flags := newFlags("agent observe")
	kind := flags.String("kind", "", "the agent's name, such as opencode")
	conversation := flags.String("conversation", "", "the conversation that events are about unless they name one")
	pid := flags.Int("pid", 0, "the agent's process")
	shared := flags.Bool("shared", false, "the process runs the agents of several windows")
	flags.Bool("quiet", false, "never fail and print nothing")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return nil, err
	}
	if err := wantArgs(flags, rest, 0, 0, "no arguments but flags, and events on stdin"); err != nil {
		return nil, err
	}
	bad := func(format string, args ...any) (*observer, error) {
		return nil, usageErr(fmt.Errorf("agent observe: "+format, args...))
	}
	switch h, known := hooks.HarnessNamed(*kind); {
	case *kind == "":
		return bad("say what the agent is with --kind NAME")
	case len(*kind) > maxObservedKind || strings.ContainsFunc(*kind, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }):
		return bad("--kind must be one word of at most %d bytes, not %q", maxObservedKind, *kind)
	case known && h.Read != nil:
		return bad("floe follows %s by hooks of its own, which floe agent install %[1]s adds", *kind)
	case *shared && *pid == 0:
		return bad("--shared needs the --pid of the process that is shared")
	}
	pane, err := currentPane()
	if err != nil {
		return nil, usageErr(err)
	}
	o := &observer{
		dial: a.opts.Dial, answers: newAnswerWriter(stdout), stderr: stderr, now: time.Now,
		who: lifecycle.Origin{Harness: *kind, Shared: *shared}, conversation: *conversation,
		pane: pane, inside: pane != 0 || *shared,
	}
	if *shared {
		// It has the environment of the window that happened to start it.
		o.pane = 0
	}
	if *pid == 0 {
		o.who.Outer = process.Ancestors(os.Getpid())
		return o, nil
	}
	p, running := process.Of(*pid)
	if *pid < 2 || !running {
		return bad("--pid %d is no process that runs", *pid)
	}
	o.who.Process, o.who.Outer, o.own = p, process.Ancestors(*pid), !*shared
	return o, nil
}

// follow says what is wrong with a line at once, and goes on with the next: a
// plugin that writes them can run for as long as its agent.
func (o *observer) follow(stdin io.Reader) error {
	if !o.inside {
		fmt.Fprintf(o.stderr, "floe: agent observe: not in a floe window (%s is not set), so events are only checked\n", PaneEnv)
	}
	var lines, bad, unsent int
	in := bufio.NewReaderSize(stdin, observe.MaxLine)
	for {
		data, long, err := nextLine(in)
		if err != nil && len(data) == 0 {
			if err != io.EOF {
				return fmt.Errorf("agent observe: %w", err)
			}
			break
		}
		lines++
		if !long && len(strings.TrimSpace(string(data))) == 0 {
			continue
		}
		seen, err := o.read(data, long)
		if err != nil {
			bad++
			fmt.Fprintf(o.stderr, "floe: agent observe: line %d: %v\n", lines, err)
			continue
		}
		if err := o.send(seen); err != nil {
			unsent++
			if err.Error() != o.failing {
				o.failing = err.Error()
				fmt.Fprintf(o.stderr, "floe: agent observe: line %d: %v\n", lines, err)
			}
			continue
		}
		o.failing = ""
	}
	switch {
	case bad > 0:
		return usageErr(fmt.Errorf("agent observe: %d of %d lines made no sense", bad, lines))
	case unsent > 0:
		return fmt.Errorf("agent observe: %d of %d lines did not reach floe", unsent, lines)
	}
	return nil
}

// nextLine returns the beginning of a line that is too long, and passes over the
// rest. The last one needs no newline.
func nextLine(in *bufio.Reader) (data []byte, long bool, err error) {
	data, err = in.ReadSlice('\n')
	if !errors.Is(err, bufio.ErrBufferFull) {
		return data, false, err
	}
	data = slices.Clone(data[:1])
	for errors.Is(err, bufio.ErrBufferFull) {
		_, err = in.ReadSlice('\n')
	}
	return data, true, err
}

func (o *observer) read(data []byte, long bool) (domain.Command, error) {
	at := o.now()
	if long {
		return nil, fmt.Errorf("longer than %d KiB", observe.MaxLine>>10)
	}
	ev, err := observe.Read(data, o.conversation)
	if err != nil {
		return nil, err
	}
	if ev.Passed != nil {
		return *ev.Passed, nil
	}
	pane := o.pane
	if ev.Pane != 0 {
		pane = domain.PaneID(ev.Pane)
	}
	if pane == 0 && o.inside {
		return nil, errors.New(`with --shared it takes a "pane", the FLOE_PANE of the agent's window`)
	}
	at = o.when(ev.At, at)
	out := domain.ObserveAgent{Pane: pane, Observations: ev.Observations, Dir: ev.Dir, Question: ev.Question}
	for i := range out.Observations {
		said := &out.Observations[i]
		said.At, said.Who = at, o.origin(said.Who, said.What, pane)
		if said.Who.Conversation == "" && !o.own {
			return nil, errors.New(`there is no telling whose it is without a "conversation", or --pid for an agent with a process of its own`)
		}
	}
	return out, nil
}

func (o *observer) origin(said lifecycle.Origin, what lifecycle.Claim, pane domain.PaneID) lifecycle.Origin {
	who := o.who
	who.Window = strconv.Itoa(int(pane))
	who.Conversation, who.Child, who.Parent = said.Conversation, said.Child, said.Parent
	if _, ends := what.(lifecycle.Ended); ends && said.Child == "" && o.own {
		// Its process still runs, and can go on to another conversation. floe
		// sees for itself when that ends.
		who.Outer = append([]lifecycle.Process{who.Process}, who.Outer...)
		who.Process = lifecycle.Process{}
	}
	return who
}

// when is the time of an event that was read at a time and says another, or
// zero. Events of the same millisecond, which is as fine as many clocks tell,
// happened in the order they came.
func (o *observer) when(said, read time.Time) time.Time {
	at := read
	if !said.IsZero() && said.Before(read) {
		at = said
	}
	if !at.After(o.last) && o.last.Sub(at) < time.Millisecond {
		at = o.last.Add(1)
	}
	o.last = at
	return at
}

func (o *observer) send(said domain.Command) error {
	if !o.inside {
		return nil
	}
	if o.server != nil {
		select {
		case <-o.lost:
			o.hangUp()
		default:
		}
	}
	if o.server == nil {
		server, err := o.dial()
		if err != nil {
			return err
		}
		o.server, o.lost = server, make(chan struct{})
		go func(lost chan struct{}) {
			// Read, so that those it does not want never wait in the way.
			for ev := range server.Events() {
				if p, ok := ev.(domain.PassAnswer); ok {
					o.answers.write(p)
				}
			}
			close(lost)
		}(o.lost)
	}
	return requestWithin(o.server, said, hookTimeout).Err
}

func (o *observer) hangUp() {
	if o.server != nil {
		o.server.Close()
		o.server = nil
	}
}

// answerWriter writes answers without ever holding up what the server says, as a
// plugin may not read them. The server gives up on those that come to nothing.
type answerWriter struct{ lines chan []byte }

// maxUnreadAnswers is more than the requests anyone answers at once.
const maxUnreadAnswers = 16

func newAnswerWriter(to io.Writer) *answerWriter {
	w := &answerWriter{lines: make(chan []byte, maxUnreadAnswers)}
	go func() {
		// It runs for as long as this process does.
		for line := range w.lines {
			_, _ = to.Write(line)
		}
	}()
	return w
}

func (w *answerWriter) write(p domain.PassAnswer) {
	select {
	case w.lines <- observe.AnswerLine(p):
	default:
	}
}
