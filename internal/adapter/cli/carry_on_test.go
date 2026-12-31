package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

var (
	errWent  = errors.New("the server went away")
	errOther = errors.New("the server is another build")
)

// goneServer went away before it answered.
type goneServer struct{ *streamServer }

func (s goneServer) Request(domain.Command) <-chan domain.Result {
	r := make(chan domain.Result, 1)
	r <- domain.Result{Err: errWent}
	return r
}

// dialling answers each dial with the next of these, servers or errors, and then with the last.
func dialling(answers ...any) Options {
	return Options{
		Dial: func() (Server, error) {
			now := answers[0]
			if len(answers) > 1 {
				answers = answers[1:]
			}
			if err, failed := now.(error); failed {
				return nil, err
			}
			return now.(Server), nil
		},
		Went:       func(err error) bool { return errors.Is(err, errWent) },
		OtherBuild: func(err error) bool { return errors.Is(err, errOther) },
	}
}

// replaced has a floe that carries on be the next one here. It keeps what that is given.
func replaced(t *testing.T, o *Options) (times *int) {
	t.Helper()
	t.Setenv(binEnv, "/new/floe")
	times = new(int)
	o.Replace = func(exe string, _, env []string) error {
		if *times++; exe != "/new/floe" {
			t.Errorf("%s goes on", exe)
		}
		name, value, _ := strings.Cut(env[len(env)-1], "=")
		t.Setenv(name, value)
		passed, _ = takeCarried()
		return errors.New("this is only a test")
	}
	return times
}

// passed is what replaced was given last.
var passed carried

func TestAHookThatMeetsAnUpgradeStillReports(t *testing.T) {
	const prompt = `{"hook_event_name":"UserPromptSubmit","session_id":"s","prompt":"fix it"}`
	t.Setenv(PaneEnv, "7")
	for name, first := range map[string]any{
		"as it connects": errWent, "as it reports": goneServer{newStreamServer()},
	} {
		t.Run(name, func(t *testing.T) {
			hookInput(t, prompt)
			server := &heardServer{}
			if err := (&App{opts: dialling(first, server)}).reportFromHook(nil, nil, "claude"); err != nil || len(server.heard.Observations) == 0 {
				t.Errorf("the next server heard %+v: %v", server.heard, err)
			}
		})
	}
	t.Run("to another build", func(t *testing.T) {
		hookInput(t, prompt)
		opts := dialling(errWent, errOther)
		times := replaced(t, &opts)
		began := time.Now()
		_ = (&App{opts: opts}).reportFromHook(nil, nil, "claude")
		if *times != 1 || string(passed.Unread) != prompt || passed.At.Before(began) || passed.At.After(time.Now()) {
			t.Fatalf("passed on %d times: %+v", *times, passed)
		}
	})
}

func carriedOver(t *testing.T, json string) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(json); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	t.Setenv(carriedEnv, fmt.Sprint(f.Fd()))
}

func TestAHookGoesOnFromWhatAnotherFloeRead(t *testing.T) {
	t.Setenv(PaneEnv, "7")
	hookInput(t, "nothing that is left to read")
	at := time.Date(2026, 1, 31, 9, 30, 0, 0, time.UTC)
	carriedOver(t, `{"At":"2026-01-31T09:30:00Z","Unread":"eyJob29rX2V2ZW50X25hbWUiOiJTdG9wIiwic2Vzc2lvbl9pZCI6InMifQ==","Later":1}`)
	server := &heardServer{}
	if err := (&App{opts: dialling(server)}).reportFromHook(nil, nil, "claude"); err != nil {
		t.Fatal(err)
	}
	if got := server.heard.Observations; len(got) == 0 || !got[0].At.Equal(at) {
		t.Errorf("the server heard %+v", got)
	}
	// Whatever that was, two that are not of the server's build do not take turns for ever.
	carriedOver(t, `{"At":"2026-01-31T09:30:00Z","Unread":"eyJob29rX2V2ZW50X25hbWUiOiJTdG9wIiwic2Vzc2lvbl9pZCI6InMifQ=="}`)
	opts := dialling(errOther)
	times := replaced(t, &opts)
	if err := (&App{opts: opts}).reportFromHook(nil, nil, "claude"); !errors.Is(err, errOther) || *times != 0 {
		t.Errorf("%v, after another %d", err, *times)
	}
}

func last(c domain.ObserveAgent) observed.Claim { return c.Observations[len(c.Observations)-1].What }

const answerable = `{"event":"asked","request":"r1","kind":"input","answerable":true,"items":[{"text":"Which?","free_text":true}]}`

// An agent that waits for an answer says nothing more, so it is up to its stream to find the
// next server.
func TestAStreamSaysAgainWhatIsStillAsked(t *testing.T) {
	first, second := newStreamServer(), newStreamServer()
	in, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	opts := dialling(first, errWent, second)
	o, _ := observing(t, opts.Dial, "--conversation", "c1")
	o.app = &App{opts: opts}
	done := make(chan error)
	go func() { done <- o.follow(in) }()
	fmt.Fprintln(out, strings.ReplaceAll(answerable, "r1", "r0"))
	fmt.Fprintln(out, `{"event":"settled","request":"r0"}`)
	fmt.Fprintln(out, answerable)
	<-first.heard
	<-first.heard
	before := <-first.heard
	_, _ = out.WriteString(`{"event":"set`) // half a line, which is not to be lost
	close(first.events)
	select {
	case again := <-second.heard:
		if again.Question == nil || !again.Observations[0].At.Equal(before.Observations[0].At) || last(again).(observed.Asked).Request != "r1" {
			t.Errorf("it said %+v after %+v", again, before)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the next server never heard of it")
	}
	fmt.Fprintln(out, `tled","request":"r1"}`)
	if got := <-second.heard; last(got) != (observed.Settled{Request: "r1"}) {
		t.Errorf("then it said %+v", got)
	}
	_ = out.Close()
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestAStreamPassesOnAllThatTheNextFloeNeeds(t *testing.T) {
	first := newStreamServer()
	opts := dialling(goneServer{first}, errOther)
	times := replaced(t, &opts)
	o, _ := observing(t, opts.Dial, "--conversation", "c1")
	o.app = &App{opts: opts}
	o.makeWay = o.app.carryOn
	at := time.Now().Add(-time.Minute).UTC()
	const line, rest = `{"event":"turn_started"}` + "\n", `{"event":"turn_en`
	o.goOn(strings.NewReader(""), carried{Unread: []byte(line + rest), Tally: tally{Lines: 3}}, false)
	o.asked = []askedLine{{Line: []byte(answerable), At: at}}
	_ = o.follow(strings.NewReader(""))
	if *times == 0 || len(passed.Asked) != 1 || string(passed.Asked[0].Line) != answerable || !passed.Asked[0].At.Equal(at) {
		t.Errorf("passed on %+v", passed)
	}
}

func TestAStreamGoesOnForAnotherFloe(t *testing.T) {
	server := newStreamServer()
	o, _ := observing(t, func() (Server, error) { return server, nil }, "--conversation", "c1")
	at := time.Now().Add(-time.Minute)
	o.goOn(strings.NewReader(`arted"}`), carried{Unread: []byte(`{"event":"turn_st`), Asked: []askedLine{{Line: []byte(answerable), At: at}}, Tally: tally{Lines: 3, Unsent: 1}}, true)
	err := o.follow(o.in.from)
	if err == nil || !strings.Contains(err.Error(), "1 of 4 lines") {
		t.Errorf("got %v", err)
	}
	if again := <-server.heard; again.Question == nil || !again.Observations[0].At.Equal(at) {
		t.Errorf("first it said %+v", again)
	}
	if got := <-server.heard; last(got) != (observed.PromptTaken{}) {
		t.Errorf("then it said %+v", got)
	}
}
