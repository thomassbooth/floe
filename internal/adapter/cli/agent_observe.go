package cli

import (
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
	"github.com/thomassbooth/floe/internal/observe"
	"github.com/thomassbooth/floe/internal/observed"
)

// maxObservedKind is what a window shows of a kind.
const maxObservedKind = 32

func (a *App) observeAgent(args []string) error {
	quiet := saysQuiet(args)
	stderr := io.Writer(os.Stderr)
	if quiet {
		stderr = io.Discard
	}
	stdin, waits := breakable(os.Stdin)
	defer waits(true)
	o, err := a.newObserver(args, os.Stdout, stderr)
	if err == nil {
		defer o.hangUp()
		o.makeWay = func(c carried) error {
			waits(true)
			defer waits(false)
			return a.carryOn(c)
		}
		c, given := takeCarried()
		o.goOn(stdin, c, given)
		err = o.follow(stdin)
	}
	if !quiet {
		return err
	}
	// Whoever writes the events could fail if nobody read them.
	_, _ = io.Copy(io.Discard, stdin)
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
	app    *App
	stderr io.Writer
	// answers are for whoever writes the lines, on stdout.
	answers *answerWriter
	now     func() time.Time

	// who is all that the lines do not say of the agent, and own whether its
	// process is known and runs no other.
	who          observed.Origin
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

	in *lineReader
	// line is the one that is being dealt with, or nil.
	line  []byte
	tally tally
	// asked are the requests that may be open and that floe can answer.
	asked []askedLine
	// makeWay has the floe that the server is go on with this. taken is set in one that
	// did, until it has reached the server.
	makeWay func(carried) error
	taken   bool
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
		app: a, answers: newAnswerWriter(stdout), stderr: stderr, now: time.Now,
		who: observed.Origin{Harness: *kind, Shared: *shared}, conversation: *conversation,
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

// goOn has the observer go on for another floe in the same process, if there was one.
func (o *observer) goOn(stdin io.Reader, c carried, given bool) {
	o.in = newLineReader(stdin, c.Unread)
	o.asked, o.tally, o.taken = c.Asked, c.Tally, given
	if len(o.asked) > 0 {
		o.reconnect()
	}
}

// follow says what is wrong with a line at once, and goes on with the next: a
// plugin that writes them can run for as long as its agent.
func (o *observer) follow(stdin io.Reader) error {
	if !o.inside {
		fmt.Fprintf(o.stderr, "floe: agent observe: not in a floe window (%s is not set), so events are only checked\n", PaneEnv)
	}
	if o.in == nil {
		o.in = newLineReader(stdin, nil)
	}
	n := &o.tally
	for {
		data, long, err := o.in.next()
		if errors.Is(err, os.ErrDeadlineExceeded) {
			_ = stdin.(deadliner).SetReadDeadline(time.Time{})
			o.reconnect()
			continue
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("agent observe: %w", err)
		}
		n.Lines++
		if !long && blank(data) {
			continue
		}
		o.line = data
		seen, err := o.read(data, long)
		if err != nil {
			n.Bad++
			fmt.Fprintf(o.stderr, "floe: agent observe: line %d: %v\n", n.Lines, err)
			continue
		}
		if err := o.send(seen); err != nil {
			n.Unsent++
			if err.Error() != o.failing {
				o.failing = err.Error()
				fmt.Fprintf(o.stderr, "floe: agent observe: line %d: %v\n", n.Lines, err)
			}
			continue
		}
		o.failing = ""
		o.noteAsked(data, seen)
	}
	switch {
	case n.Bad > 0:
		return usageErr(fmt.Errorf("agent observe: %d of %d lines made no sense", n.Bad, n.Lines))
	case n.Unsent > 0:
		return fmt.Errorf("agent observe: %d of %d lines did not reach floe", n.Unsent, n.Lines)
	}
	return nil
}

// noteAsked keeps the requests that floe can answer for as long as they may be open.
func (o *observer) noteAsked(line []byte, said domain.Command) {
	c, ok := said.(domain.ObserveAgent)
	if !ok {
		return
	}
	for _, now := range c.Observations {
		o.asked = slices.DeleteFunc(o.asked, func(a askedLine) bool {
			was, err := o.readAt(a.Line, a.At)
			return err != nil || settles(now, was.(domain.ObserveAgent))
		})
	}
	if c.Question != nil {
		o.asked = append(o.asked, askedLine{Line: slices.Clone(line), At: c.Observations[0].At})
	}
}

// settles reports whether what an agent asked is over once this happened.
func settles(now observed.Observation, was domain.ObserveAgent) bool {
	return slices.ContainsFunc(was.Observations, func(o observed.Observation) bool {
		asked, ok := o.What.(observed.Asked)
		if !ok || now.Who.Conversation != o.Who.Conversation {
			return false
		}
		if _, ended := now.What.(observed.Ended); ended && now.Who.Child == "" {
			return true
		}
		if now.Who.Child != o.Who.Child {
			return false
		}
		switch what := now.What.(type) {
		case observed.Asked:
			return what.Request == asked.Request
		case observed.Settled:
			return what.Request == asked.Request
		case observed.ToolEnded:
			return what.Call != "" && what.Call == asked.Call
		case observed.NobodyWaits, observed.PromptTaken, observed.TurnEnded, observed.Ended:
			return true
		}
		return false
	})
}

func (o *observer) read(data []byte, long bool) (domain.Command, error) {
	if long {
		return nil, fmt.Errorf("longer than %d KiB", observe.MaxLine>>10)
	}
	return o.readAt(data, time.Time{})
}

// readAt reads a line that was read before and then counted as of a time, or with zero one
// that is new.
func (o *observer) readAt(data []byte, before time.Time) (domain.Command, error) {
	read := o.now()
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
	at := before
	if at.IsZero() {
		at = o.when(ev.At, read)
	}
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

func (o *observer) origin(said observed.Origin, what observed.Claim, pane domain.PaneID) observed.Origin {
	who := o.who
	who.Window = strconv.Itoa(int(pane))
	who.Conversation, who.Child, who.Parent = said.Conversation, said.Child, said.Parent
	if _, ends := what.(observed.Ended); ends && said.Child == "" && o.own {
		// Its process still runs, and can go on to another conversation. floe
		// sees for itself when that ends.
		who.Outer = append([]observed.Process{who.Process}, who.Outer...)
		who.Process = observed.Process{}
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

// send says it once more if the server went away meanwhile, as one does that a newer floe
// takes the place of. What came through all the same is known by its time.
func (o *observer) send(said domain.Command) error {
	if !o.inside {
		return nil
	}
	err := o.sendOnce(said)
	if o.app.went(err) {
		o.hangUp()
		err = o.sendOnce(said)
	}
	return err
}

func (o *observer) sendOnce(said domain.Command) error {
	if err := o.connect(); err != nil {
		return err
	}
	return requestWithin(o.server, said, hookTimeout).Err
}

// connect makes sure of a connection to the server, whatever build that is by now. A
// server that did not hear what is still asked is told of that first.
func (o *observer) connect() error {
	if o.server != nil {
		select {
		case <-o.lost:
			o.hangUp()
		default:
			return nil
		}
	}
	server, err := o.app.opts.Dial()
	if o.app.went(err) {
		server, err = o.app.opts.Dial()
	}
	if o.app.otherBuild(err) && !o.taken && o.makeWay != nil {
		c := carried{Unread: slices.Concat(o.line, o.in.read), Asked: o.asked, Tally: o.tally}
		if len(o.line) > 0 {
			c.Tally.Lines-- // which the next one counts again
		}
		_ = o.makeWay(c)
	}
	if err != nil {
		return err
	}
	o.server, o.lost, o.taken = server, make(chan struct{}), false
	go func(lost chan struct{}, in io.Reader) {
		// Read, so that those it does not want never wait in the way.
		for ev := range server.Events() {
			if p, ok := ev.(domain.PassAnswer); ok {
				o.answers.write(p)
			}
		}
		close(lost)
		if in, ok := in.(deadliner); ok {
			_ = in.SetReadDeadline(time.Now())
		}
	}(o.lost, o.stdin())
	for _, a := range o.asked {
		if again, err := o.readAt(a.Line, a.At); err == nil {
			if err := requestWithin(server, again, hookTimeout).Err; err != nil {
				return err
			}
		}
	}
	return nil
}

func (o *observer) stdin() io.Reader {
	if o.in == nil {
		return nil
	}
	return o.in.from
}

// reconnect is for when nothing is said for a while: what is asked can be answered only
// through this connection.
func (o *observer) reconnect() {
	if o.line = nil; len(o.asked) > 0 {
		_ = o.connect() // else the next line tries again
	}
}

// deadliner is an input whose reads can be broken off.
type deadliner interface{ SetReadDeadline(time.Time) error }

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
