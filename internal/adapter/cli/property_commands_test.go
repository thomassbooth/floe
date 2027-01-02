package cli

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

// paneServer has one window, whose lines are its history and then its screen. Like the
// real one it hands out a screenful at a time, from as near to a line as there is.
type paneServer struct {
	lines   []string
	dropped int
	size    domain.Size
	changed chan struct{}
}

var paneServerWindow = domain.WindowInfo{Session: 1, SessionName: "main", Window: 1, Pane: 1, Label: heard.Outside("sh")}

func (s *paneServer) Request(c domain.Command) <-chan domain.Result {
	r := make(chan domain.Result, 1)
	switch c.(type) {
	case domain.ListWindows:
		r <- domain.Result{Windows: []domain.WindowInfo{paneServerWindow}, Session: 1}
	default:
		r <- domain.Result{}
	}
	return r
}

func (s *paneServer) Events() <-chan domain.Event { return nil }
func (s *paneServer) Changed() <-chan struct{}    { return s.changed }
func (s *paneServer) Close()                      {}

func (s *paneServer) live() int { return s.dropped + len(s.lines) - s.size.H }

func (s *paneServer) Grid(_ domain.PaneID, top int) (domain.Grid, bool) {
	top = min(max(top, s.dropped), s.live())
	g := domain.Grid{Size: s.size, Top: top}
	for _, l := range s.lines[top-s.dropped:][:s.size.H] {
		row := make([]domain.Cell, 0, s.size.W)
		for _, r := range l {
			c := domain.Cell{Content: string(r), Width: 1}
			if r == '界' {
				c.Width = 2
			}
			row = append(row, c)
			if c.Width == 2 {
				row = append(row, domain.Cell{})
			}
		}
		for len(row) < s.size.W {
			row = append(row, domain.Cell{Content: " ", Width: 1})
		}
		g.Cells = append(g.Cells, row...)
	}
	return g, true
}

func (s *paneServer) State(domain.PaneID) (domain.PaneState, bool) {
	return domain.PaneState{Scrollback: s.live() - s.dropped, Dropped: s.dropped}, true
}

func appOn(s Server) *App {
	return New(Options{Dial: func() (Server, error) { return s, nil }, Keybinds: func() (Keybinds, error) { return Keybinds{}, nil }})
}

// Reading a window's history gives every line that is kept once, in order, whatever the
// size of the window and wherever its history begins.
func TestPropertyTheHistoryIsReadWholeAndOnce(t *testing.T) {
	words := []string{"", "", "a", "  b", "a", "界x", "-", "a b"}
	for seed := range uint64(2000) {
		r := rand.New(rand.NewPCG(seed, 5))
		s := &paneServer{size: domain.Size{W: 4 + r.IntN(4), H: 1 + r.IntN(5)}, dropped: r.IntN(3) * r.IntN(20)}
		for range s.size.H + r.IntN(20) {
			s.lines = append(s.lines, words[r.IntN(len(words))])
		}
		got, ok := screenText(s, 1, true)
		if want := trimLines(slices.Clone(s.lines)); !ok || !slices.Equal(got, want) {
			t.Fatalf("seed %d: %d lines a screen, %d dropped: read %q, want %q", seed, s.size.H, s.dropped, got, want)
		}
		got, ok = screenText(s, 1, false)
		if want := trimLines(slices.Clone(s.lines[len(s.lines)-s.size.H:])); !ok || !slices.Equal(got, want) {
			t.Fatalf("seed %d: the screen reads %q, want %q", seed, got, want)
		}
	}
}

// Flags mean the same wherever they are among the arguments, and all that follows "--" is
// an argument.
func TestPropertyFlagsMeanTheSameAnywhere(t *testing.T) {
	args := []string{"main:3", "fix it", "", "-", "é", "a=b", "--"}
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 6))
		var line, want []string
		wait, d, name := false, time.Duration(0), ""
		for range r.IntN(7) {
			switch r.IntN(5) {
			case 0:
				line, wait = append(line, "--wait"), true
			case 1:
				d = time.Duration(r.IntN(90)) * time.Second
				line = append(line, "--timeout", d.String())
			case 2:
				// A value that looks like a flag is still a value.
				name = []string{"x", "-x", "--wait", ""}[r.IntN(4)]
				if r.IntN(2) == 0 {
					line = append(line, "--name="+name)
				} else {
					line = append(line, "--name", name)
				}
			default:
				a := args[r.IntN(len(args)-1)]
				line, want = append(line, a), append(want, a)
			}
		}
		if r.IntN(2) == 0 {
			line = append(line, "--")
			for range r.IntN(3) {
				a := append(args, "--wait", "-t")[r.IntN(len(args)+2)]
				line, want = append(line, a), append(want, a)
			}
		}
		flags := newFlags("agent prompt")
		gotWait, gotTimeout, gotName := flags.Bool("wait", false, ""), flags.Duration("timeout", 0, ""), flags.String("name", "", "")
		got, err := parseArgs(flags, line)
		if err != nil || !slices.Equal(got, want) || *gotWait != wait || *gotTimeout != d || *gotName != name {
			t.Fatalf("seed %d: %q gave %q, wait %v, timeout %v, name %q, %v; want %q, %v, %v, %q", seed, line, got, *gotWait, *gotTimeout, *gotName, err, want, wait, d, name)
		}
	}
}

// ignoresArguments are the commands that take none and do not look: see
// TestFoundHelpOfACommandWithoutArguments.
var ignoresArguments = []string{"keys", "version"}

// Every command says what it takes when asked with --help, and refuses a flag that it does
// not have as a mistake in the command.
func TestPropertyEveryCommandHasHelpAndRefusesUnknownFlags(t *testing.T) {
	app := appOn(&paneServer{})
	app.opts.Machines = func() (Machines, error) { return &fakeMachines{}, nil }
	for _, c := range app.commands {
		if slices.Contains(ignoresArguments, c.name) {
			continue
		}
		var err error
		out := printed(t, func() { err = app.Run([]string{c.name, "--help"}) })
		if err != nil || !strings.HasPrefix(out, "usage: floe") {
			t.Errorf("floe %s --help: %v, and prints %.40q", c.name, err, out)
		}
		printed(t, func() { err = app.Run([]string{c.name, "--no-such-flag"}) })
		if err == nil || ExitCode(err) != exitUsage {
			t.Errorf("floe %s --no-such-flag: %v", c.name, err)
		}
	}
	for group, names := range map[string]string{
		"agent":   "list start prompt ask answer wait read events describe report observe install uninstall status",
		"task":    "give done stuck pass fail list show wait drop",
		"job":     "give done stuck apply list show proof output wait pause resume drop",
		"machine": "add list rename remove",
	} {
		for _, name := range strings.Fields(names) {
			var err error
			out := printed(t, func() { err = app.Run([]string{group, name, "--help"}) })
			if err != nil || !strings.HasPrefix(out, "usage: floe "+group) {
				t.Errorf("floe %s %s --help: %v, and prints %.40q", group, name, err, out)
			}
			printed(t, func() { err = app.Run([]string{group, name, "--no-such-flag"}) })
			if err == nil || ExitCode(err) != exitUsage {
				t.Errorf("floe %s %s --no-such-flag: %v", group, name, err)
			}
		}
	}
}

// A line that holds the text ends the wait and is what gets printed, the last such line
// first. Blanks at the end of the text are there too, as those after a line do not show.
func TestPropertyWaitOutputPrintsTheLastLineThatHoldsTheText(t *testing.T) {
	words := []string{"", "a", "ab", "b a", "ba", " b", "aa", "a ", "ab  "}
	conn := &serverConn{}
	for seed := range uint64(1000) {
		r := rand.New(rand.NewPCG(seed, 7))
		s := &paneServer{size: domain.Size{W: 5, H: 1 + r.IntN(5)}, changed: make(chan struct{})}
		for range s.size.H {
			s.lines = append(s.lines, words[r.IntN(len(words))])
		}
		text := words[1+r.IntN(len(words)-1)]
		want := ""
		for _, l := range s.lines {
			if strings.Contains(l+"  ", text) {
				want = strings.TrimRight(l, " ")
			}
		}
		if want == "" {
			continue
		}
		matches, says, err := lineMatcher(text, "")
		if err != nil {
			t.Fatal(err)
		}
		conn.client = s
		if got, err := conn.waitFor(paneServerWindow, matches, says, false, time.Minute); err != nil || got != want {
			t.Fatalf("seed %d: %q on %q gave %q, %v; want %q", seed, text, s.lines, got, err, want)
		}
	}
}

// What answers a question is read as it is written, and nothing else is taken for one.
func TestPropertyAnswersAreReadAsWritten(t *testing.T) {
	alphabet := []string{"1", "2", "0", ",", "+", "-", " ", "text:", "é"}
	var try func(s string, left int)
	try = func(s string, left int) {
		a, err := parseAnswer(s)
		switch {
		case strings.HasPrefix(s, "text:"):
		case err == nil:
			again := make([]string, len(a.Picks))
			for i, n := range a.Picks {
				again[i] = strconv.Itoa(n)
			}
			// Zeros in front are the only other way to write a number.
			parts := strings.Split(s, ",")
			for i := range parts {
				parts[i] = strings.TrimLeft(parts[i], "0")
			}
			if !slices.Equal(parts, again) {
				t.Errorf("%q was read as %q", s, again)
			}
		case strings.Trim(s, "12") == "" && s != "":
			t.Errorf("%q was refused: %v", s, err)
		}
		if left == 0 {
			return
		}
		for _, c := range alphabet {
			try(s+c, left-1)
		}
	}
	try("", 4)
}

// agent events --json prints a line whenever something that it shows of an agent changes, but
// for failure and resets: see TestFoundAChangeOfFailureIsAnEvent.
func TestPropertyEveryChangeOfAnAgentIsAnEvent(t *testing.T) {
	changes := map[string]func(*domain.Agent, int){
		"kind":        func(a *domain.Agent, n int) { a.Kind = []string{"claude", "codex"}[n%2] },
		"state":       func(a *domain.Agent, n int) { a.State = domain.AgentIdle + domain.AgentState(n%3) },
		"failed":      func(a *domain.Agent, n int) { a.Failed = n%2 == 0 && a.State == domain.AgentIdle },
		"unseen":      func(a *domain.Agent, n int) { a.Unseen = n%2 == 0 },
		"message":     func(a *domain.Agent, n int) { a.Message = heard.Outside(strconv.Itoa(n % 2)) },
		"dir":         func(a *domain.Agent, n int) { a.Path = heard.Outside(strconv.Itoa(n % 2)) },
		"branch":      func(a *domain.Agent, n int) { a.Branch = heard.Outside(strconv.Itoa(n % 2)) },
		"description": func(a *domain.Agent, n int) { a.About = heard.Outside(strconv.Itoa(n % 2)) },
		"subagents": func(a *domain.Agent, n int) {
			a.Subagents = make([]domain.Subagent, n%3)
			for i := range a.Subagents {
				a.Subagents[i] = domain.Subagent{ID: strconv.Itoa(i), State: domain.AgentWorking, Message: heard.Outside(strconv.Itoa(n % 5))}
			}
		},
	}
	names := []string{"kind", "state", "failed", "unseen", "message", "dir", "branch", "description", "subagents"}
	for seed := range uint64(2000) {
		r := rand.New(rand.NewPCG(seed, 8))
		win := paneServerWindow
		for _, n := range names {
			changes[n](&win.Agent, r.IntN(30))
		}
		tracker := agentTracker{details: true}
		tracker.update([]domain.WindowInfo{win})
		was := asJSON(t, toJSON(win))
		what := names[r.IntN(len(names))]
		changes[what](&win.Agent, r.IntN(30))
		win.Agent.Failed = win.Agent.Failed && win.Agent.State == domain.AgentIdle
		told := len(tracker.update([]domain.WindowInfo{win})) == 1
		if now := asJSON(t, toJSON(win)); told != (now != was) {
			t.Fatalf("seed %d: a change of %s, told %v, from\n%s\nto\n%s", seed, what, told, was, now)
		}
	}
}

var errNoServerHere = errors.New("no server here")

// Every usage line of floe's help is one that the command takes: all it says is missing in
// the end is the server.
func TestPropertyCommandsTakeWhatTheirUsageSays(t *testing.T) {
	app := New(Options{Dial: func() (Server, error) { return nil, errNoServerHere }})
	values := map[string]string{
		"TARGET": "main:1", "SESSION": "main", "NAME": "logs", "DIR": ".", "N": "3", "D": "5s", "TEXT": "done", "RE": "d.ne",
		"KEYS": "enter", "WINDOW": "2", "CELLS": "4", "COMMAND": "true", "ARGS": "-x", "COMMAND...": "ls",
	}
	for _, c := range app.commands {
		if c.group == groupOther || c.group == groupAgents || slices.Contains([]string{"attach", "new", "machine", "kill-server"}, c.name) {
			continue
		}
		usage := strings.NewReplacer("(", " ", ")", " ", "[", " ", "]", " ", "...", "").Replace(c.args)
		for _, alternative := range alternatives(usage) {
			args := []string{c.name}
			for _, w := range strings.Fields(alternative) {
				if v, ok := values[w]; ok {
					w = v
				}
				args = append(args, w)
			}
			if c.name == "kill-session" {
				args = []string{c.name, "main"} // -t and a bare name are two ways to say one thing
			}
			if err := app.Run(args); !errors.Is(err, errNoServerHere) {
				t.Errorf("%q: %v", args, err)
			}
		}
	}
}

// alternatives has a usage with either side of its "A | B".
func alternatives(usage string) []string {
	words := strings.Fields(usage)
	i := slices.Index(words, "|")
	if i < 0 {
		return []string{usage}
	}
	left := slices.Concat(words[:i], words[i+3:])
	right := slices.Concat(words[:i-2], words[i+1:])
	return []string{strings.Join(left, " "), strings.Join(right, " ")}
}

// A block of code is closed by its last line alone, whatever the text in it.
func TestPropertyNothingClosesABlockOfCodeEarly(t *testing.T) {
	for seed := range uint64(2000) {
		r := rand.New(rand.NewPCG(seed, 9))
		var b strings.Builder
		for range r.IntN(12) {
			b.WriteString([]string{"`", "``", "```", "\n", " ", "text", "~~~"}[r.IntN(7)])
		}
		text := b.String() + "\n"
		out := fenced(text)
		fence := out[:len(out)-len(strings.TrimLeft(out, "`"))]
		body, ok := strings.CutPrefix(out, fence+"text\n")
		if !ok || body != text+fence+"\n" {
			t.Fatalf("%q became %q", text, out)
		}
		for l := range strings.Lines(text) {
			// CommonMark: up to three spaces, then at least as many as began it.
			if l = strings.TrimSpace(l); len(l) >= len(fence) && strings.Trim(l, "`") == "" {
				t.Fatalf("%q ends the block of %q early", l, out)
			}
		}
	}
}

func asJSON(t *testing.T, v agentJSON) string {
	t.Helper()
	v.Since = nil // it is told of with the change that it is the time of
	return fmt.Sprintf("%+v %+v", v, v.Subagents)
}

// Lines come out as they went in, and one that is too long counts as one line, wherever
// the reads happen to end.
func TestPropertyALongLineDoesNotShiftTheOthers(t *testing.T) {
	const most = 16
	for seed := range uint64(3000) {
		r := rand.New(rand.NewPCG(seed, 10))
		var in, want []string
		for range r.IntN(6) {
			l := strings.Repeat("x", r.IntN(3*most)) + strconv.Itoa(r.IntN(9))
			if in = append(in, l); len(l) >= most { // see TestFoundALineOfTheLongestLength
				l = "long"
			}
			want = append(want, l)
		}
		text := strings.Join(in, "\n")
		if r.IntN(2) == 0 && text != "" {
			text += "\n"
		}
		reader := newLineReader(iotest.OneByteReader(strings.NewReader(text)), nil)
		reader.most = most
		var got []string
		for {
			data, long, err := reader.next()
			if err != nil {
				break
			}
			if long {
				got = append(got, "long")
			} else {
				got = append(got, strings.TrimSuffix(string(data), "\n"))
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("seed %d: %q was read as %q", seed, in, got)
		}
	}
}

// job output --finding N is the finding that the receipt has as number N.
func TestPropertyAFindingHasTheNumberOfItsReceipt(t *testing.T) {
	for counted := range 9 {
		for kept := range counted + 1 {
			task := domain.Task{ID: 1, Name: "api", Prompt: "p", Review: []string{"claude"}, State: domain.TaskDone}
			task.Reviews.Rounds, task.Reviews.Counted = counted, counted
			for i := range kept {
				n := counted - kept + i + 1
				task.Reviews.Findings = append(task.Reviews.Findings, domain.Finding{
					Problem: "problem", Command: "false", Commit: fmt.Sprintf("commit%d", n), Run: domain.CheckRun{Ended: time.Unix(1, 0), Exited: true, Code: n},
				})
			}
			job := domain.Job{ID: 1, Name: "export", Tasks: []domain.Task{task}}
			receipt := receiptText(job.Receipt(time.UTC))
			for n := 1; n <= counted+1; n++ {
				_, run, err := pickRun(domain.Result{Jobs: []domain.Job{job}}, "", "api", false, n)
				listed := strings.Contains(receipt, fmt.Sprintf("finding %d, at commit commit%d:", n, n))
				if listed != (err == nil) || err == nil && run.Code != n {
					t.Fatalf("finding %d of %d, %d kept: code %d, %v, and the receipt is\n%s", n, counted, kept, run.Code, err, receipt)
				}
			}
		}
	}
}
