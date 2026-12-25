package cli

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/lifecycle"
	"github.com/thomassbooth/floe/internal/observe"
)

// streamServer keeps all that it is told, until its connection breaks.
type streamServer struct {
	Server
	heard  chan domain.ObserveAgent
	passed chan domain.AnswerPassed
	events chan domain.Event
}

func newStreamServer() *streamServer {
	return &streamServer{heard: make(chan domain.ObserveAgent, 100), passed: make(chan domain.AnswerPassed, 1), events: make(chan domain.Event)}
}

func (s *streamServer) Request(c domain.Command) <-chan domain.Result {
	if passed, ok := c.(domain.AnswerPassed); ok {
		s.passed <- passed
	} else {
		s.heard <- c.(domain.ObserveAgent)
	}
	r := make(chan domain.Result, 1)
	r <- domain.Result{}
	return r
}

func (s *streamServer) Events() <-chan domain.Event { return s.events }
func (s *streamServer) Close()                      {}

// observing returns an observer in pane 7 whose clock stands still.
func observing(t *testing.T, dial func() (Server, error), args ...string) (*observer, *bytes.Buffer) {
	t.Helper()
	t.Setenv(PaneEnv, "7")
	var stderr bytes.Buffer
	o, err := (&App{opts: Options{Dial: dial}}).newObserver(append([]string{"--kind", "robot"}, args...), io.Discard, &stderr)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	o.now = func() time.Time { return now }
	return o, &stderr
}

func told(t *testing.T, args []string, lines ...string) []domain.ObserveAgent {
	t.Helper()
	server := newStreamServer()
	o, stderr := observing(t, func() (Server, error) { return server, nil }, args...)
	if err := o.follow(strings.NewReader(strings.Join(lines, "\n"))); err != nil || stderr.Len() > 0 {
		t.Fatalf("%v: %s", err, stderr)
	}
	close(server.heard)
	var out []domain.ObserveAgent
	for c := range server.heard {
		out = append(out, c)
	}
	return out
}

func TestWhoseAnObservedEventIs(t *testing.T) {
	me := fmt.Sprint(os.Getpid())
	const c1 = `{"event":"started","conversation":"c1"}`

	got := told(t, nil, c1)[0]
	who := got.Observations[0].Who
	if got.Pane != 7 || who.Window != "7" || who.Harness != "robot" || who.Process != (lifecycle.Process{}) || len(who.Outer) == 0 {
		t.Errorf("without a process any of those above may be it: %+v", got)
	}

	seen := told(t, []string{"--pid", me}, `{"event":"started"}`, `{"event":"ended"}`)
	if who := seen[0].Observations[0].Who; who.Process.PID != os.Getpid() || slices.Contains(who.Outer, who.Process) {
		t.Errorf("with its process: %+v", who)
	}
	// Else the process would count as gone, and nothing more be heard of it.
	if who := seen[1].Observations[0].Who; who.Process != (lifecycle.Process{}) || who.Outer[0].PID != os.Getpid() {
		t.Errorf("its end is not that of its process: %+v", who)
	}

	shared := told(t, []string{"--pid", me, "--shared", "--conversation", "c1"}, `{"event":"started","pane":3}`, `{"event":"ended","pane":3}`)
	for _, got := range shared {
		if who := got.Observations[0].Who; got.Pane != 3 || who.Window != "3" || !who.Shared || who.Process.PID != os.Getpid() || who.Conversation != "c1" {
			t.Errorf("in a shared process: %+v", got)
		}
	}
}

func TestEventsWithoutAnAgentAreRefused(t *testing.T) {
	for _, tc := range []struct {
		args       []string
		line, want string
	}{
		{nil, `{"event":"started"}`, `without a "conversation"`},
		{[]string{"--pid", fmt.Sprint(os.Getpid()), "--shared"}, `{"event":"started","pane":3}`, `without a "conversation"`},
		{[]string{"--pid", fmt.Sprint(os.Getpid()), "--shared"}, `{"event":"started","conversation":"c1"}`, `takes a "pane"`},
	} {
		o, stderr := observing(t, nil, tc.args...)
		if err := o.follow(strings.NewReader(tc.line)); ExitCode(err) != exitUsage || !strings.Contains(stderr.String(), "line 1: ") || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%q %s: %v, %s", tc.args, tc.line, err, stderr)
		}
	}
	t.Setenv(PaneEnv, "7")
	for _, args := range [][]string{
		{}, {"--kind", "claude"}, {"--kind", "codex"}, {"--kind", "two words"}, {"--kind", strings.Repeat("x", 33)},
		{"--kind", "robot", "--shared"}, {"--kind", "robot", "--pid", "-1"}, {"--kind", "robot", "started"},
	} {
		if _, err := (&App{}).newObserver(args, io.Discard, io.Discard); err == nil || ExitCode(err) != exitUsage {
			t.Errorf("%q: %v", args, err)
		}
	}
}

func TestTheDocumentationListsTheKindsThatAreRefused(t *testing.T) {
	doc, err := os.ReadFile("../../../docs/observe.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, _ := strings.Cut(string(doc), "floe refuses these names for `--kind`")
	list, _, _ := strings.Cut(after, ".")
	var listed []string
	for i, word := range strings.Split(list, "`") {
		if i%2 == 1 {
			listed = append(listed, word)
		}
	}
	t.Setenv(PaneEnv, "7")
	var refused []string
	for _, h := range harness.All() {
		if _, err := (&App{}).newObserver([]string{"--kind", h.Name}, io.Discard, io.Discard); err != nil {
			refused = append(refused, h.Name)
		}
	}
	slices.Sort(listed)
	slices.Sort(refused)
	if !slices.Equal(listed, refused) {
		t.Errorf("it lists\n%q\nfloe refuses\n%q", listed, refused)
	}
}

func TestQuietIsWhatItSays(t *testing.T) {
	for args, want := range map[string]bool{
		"": false, "--quiet": true, "-quiet": true, "--quiet=true": true, "--quiet=1": true, "--quiet=false": false, "-quiet=0": false,
		"--quiet --quiet=false": false, "--quiet=maybe": false, "--kind x --bogus --quiet": true,
	} {
		if got := saysQuiet(strings.Fields(args)); got != want {
			t.Errorf("%q: %v", args, got)
		}
	}
}

// What happens at the very moment something ended counts as before it.
func TestEventsKeepTheirOrder(t *testing.T) {
	const ms = `,"conversation":"c","at":"2026-01-31T09:30:00.123Z"}`
	got := told(t, nil,
		`{"event":"started"`+ms, `{"event":"turn_started"`+ms, `{"event":"turn_ended"`+ms,
		`{"event":"turn_ended","conversation":"c","at":"2026-01-31T09:29:00Z"}`,
		`{"event":"turn_started","conversation":"c"}`, `{"event":"turn_ended","conversation":"c"}`,
		`{"event":"turn_started","conversation":"c","at":"2999-01-01T00:00:00Z"}`)
	at := func(i int) time.Time { return got[i].Observations[0].At }
	for i := 1; i < len(got); i++ {
		if i == 3 {
			if !at(3).Equal(time.Date(2026, 1, 31, 9, 29, 0, 0, time.UTC)) {
				t.Errorf("late news is as of %v", at(3))
			}
			continue
		}
		if !at(i).After(at(i - 1)) {
			t.Errorf("line %d is as of %v, not after %v", i+1, at(i), at(i-1))
		}
	}
	if at(6).After(time.Now()) {
		t.Errorf("an event of the future: %v", at(6))
	}
}

func TestABadLineDoesNotStopTheOthers(t *testing.T) {
	server := newStreamServer()
	o, stderr := observing(t, func() (Server, error) { return server, nil }, "--conversation", "c1")
	err := o.follow(strings.NewReader("\n{\n" + strings.Repeat("x", 3*observe.MaxLine) + "\n" + `{"event":"started"}` + "\r\n"))
	if ExitCode(err) != exitUsage || !strings.Contains(err.Error(), "2 of 4 lines") {
		t.Errorf("got %v", err)
	}
	for _, want := range []string{"line 2: not a JSON object", "line 3: longer than 256 KiB"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("want %q in %s", want, stderr)
		}
	}
	if len(server.heard) != 1 {
		t.Errorf("the good line did not get through")
	}
}

func TestAStreamOutlivesItsServer(t *testing.T) {
	first, second := newStreamServer(), newStreamServer()
	dials := make(chan struct{}, 10)
	servers := []Server{first, nil, second}
	o, stderr := observing(t, func() (Server, error) {
		dials <- struct{}{}
		s := servers[0]
		servers = servers[1:]
		if s == nil {
			return nil, errors.New("no floe server is running")
		}
		return s, nil
	}, "--conversation", "c1")

	in, out := io.Pipe()
	done := make(chan error)
	go func() { done <- o.follow(in) }()
	say := func(event string) { fmt.Fprintf(out, "{\"event\":%q}\n", event) }
	hears := func(s *streamServer, want lifecycle.Claim) {
		t.Helper()
		select {
		case c := <-s.heard:
			if got := c.Observations[len(c.Observations)-1].What; !reflect.DeepEqual(got, want) {
				t.Fatalf("heard %#v, want %#v", got, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("never heard %#v", want)
		}
	}
	say("started")
	hears(first, lifecycle.Began{})
	say("turn_started")
	hears(first, lifecycle.PromptTaken{})
	if len(dials) != 1 {
		t.Errorf("dialled %d times", len(dials))
	}
	close(first.events)
	<-o.lost
	say("turn_ended")
	say("started")
	hears(second, lifecycle.Began{})
	_ = out.Close()
	if err := <-done; ExitCode(err) != 1 || !strings.Contains(err.Error(), "1 of 4 lines did not reach floe") {
		t.Errorf("got %v", err)
	}
	if got := stderr.String(); got != "floe: agent observe: line 3: no floe server is running\n" {
		t.Errorf("said %q", got)
	}
}

func TestAnswersGoToWhoeverWritesTheLines(t *testing.T) {
	server := newStreamServer()
	o, stderr := observing(t, func() (Server, error) { return server, nil }, "--conversation", "c1")
	answers, stdout := io.Pipe()
	o.answers = newAnswerWriter(stdout)
	in, out := io.Pipe()
	done := make(chan error)
	go func() { done <- o.follow(in) }()

	fmt.Fprintln(out, `{"event":"asked","request":"r1","kind":"input","answerable":true,"items":[{"text":"Which?","free_text":true}]}`)
	if got := <-server.heard; got.Question == nil || got.Question.Items[0].Text != "Which?" {
		t.Fatalf("the server heard %+v", got)
	}
	// One who does not read keeps nothing else waiting.
	for i := range 3 * maxUnreadAnswers {
		select {
		case server.events <- domain.PassAnswer{ID: fmt.Sprint(i), Request: "r1", Answers: []domain.Answer{{Text: "this"}}}:
		case <-time.After(5 * time.Second):
			t.Fatal("an answer that nobody reads holds up the server's events")
		}
	}
	line, err := bufio.NewReader(answers).ReadString('\n')
	if want := `{"event":"answer","answer":"0","request":"r1","answers":[{"text":"this"}]}` + "\n"; err != nil || line != want {
		t.Errorf("wrote %q, %v", line, err)
	}
	fmt.Fprintln(out, `{"event":"answer_result","answer":"0","how":"gone"}`)
	if got := <-server.passed; got != (domain.AnswerPassed{ID: "0", How: domain.AnswerLate}) {
		t.Errorf("the server heard %+v", got)
	}
	_ = out.Close()
	if err := <-done; err != nil || stderr.Len() > 0 {
		t.Errorf("%v: %s", err, stderr)
	}
}

func TestLinesAreReadToTheirEnd(t *testing.T) {
	in := bufio.NewReaderSize(strings.NewReader("ab\n"+strings.Repeat("x", 100)+"\ncd"), 16)
	var got []string
	for {
		data, long, err := nextLine(in)
		if err != nil && len(data) == 0 {
			break
		}
		got = append(got, fmt.Sprintf("%s %v", data, long))
	}
	if want := []string{"ab\n false", "x true", "cd false"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
