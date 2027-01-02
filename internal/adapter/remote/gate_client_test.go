package remote

import (
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
	"github.com/thomassbooth/floe/internal/observed"
)

// scriptedGate is the server's end of a connection, which the test plays.
type scriptedGate struct {
	net.Conn
	t    *testing.T
	asks chan wanted
}

type wanted struct {
	id uint64
	r  gate.Request
}

func gateClient(t *testing.T) (*GateClient, *scriptedGate) {
	t.Helper()
	near, far := net.Pipe()
	g := &scriptedGate{Conn: far, t: t, asks: make(chan wanted, 10)}
	go func() {
		defer close(g.asks)
		for lines := gate.Lines(far, gate.MaxRequest); lines.Scan(); {
			id, r, err := gate.DecodeRequest(lines.Bytes())
			if err != nil {
				t.Errorf("the client sends %q: %v", lines.Bytes(), err)
				return
			}
			g.asks <- wanted{id, r}
		}
	}()
	c := NewGateClient(near)
	t.Cleanup(c.Close)
	return c, g
}

func (g *scriptedGate) next() wanted {
	g.t.Helper()
	select {
	case a, ok := <-g.asks:
		if !ok {
			g.t.Fatal("the client hung up")
		}
		return a
	case <-time.After(10 * time.Second):
		g.t.Fatal("the client asks nothing")
	}
	return wanted{}
}

func (g *scriptedGate) says(id uint64, r gate.Reply) {
	g.t.Helper()
	line, err := gate.EncodeReply(id, r)
	if err != nil {
		g.t.Fatal(err)
	}
	if _, err := g.Write(line); err != nil {
		g.t.Fatal(err)
	}
}

func soon[T any](t *testing.T, c <-chan T) (v T) {
	t.Helper()
	select {
	case v = <-c:
	case <-time.After(10 * time.Second):
		t.Fatal("nothing came")
	}
	return v
}

func TestARefusalIsTheErrorThatItIsOutside(t *testing.T) {
	c, g := gateClient(t)
	for code, want := range map[gate.Code]error{
		gate.Blocked: domain.ErrAgentBlocked, gate.Quiet: domain.ErrAgentQuiet, gate.OnlyUser: domain.ErrOnlyUser, gate.Busy: domain.ErrLineBefore,
	} {
		result := c.Request(domain.PromptAgent{Pane: 2, Text: "go"})
		g.says(g.next().id, gate.Refused{Code: code, Text: "because"})
		if err := soon(t, result).Err; !errors.Is(err, want) || err.Error() != "because" {
			t.Errorf("%s is %v, want %v", code, err, want)
		}
	}
	// What there are no words for never reaches the gate.
	for _, cmd := range []domain.Command{domain.ListSessions{}, domain.KillSession{}, domain.Scripted{Command: domain.FocusWindow{ID: 1}}} {
		if err := soon(t, c.Request(cmd)).Err; !errors.Is(err, ErrSandbox) {
			t.Errorf("%T: %v", cmd, err)
		}
	}
}

func TestAWindowThatCannotBeReadHasNotClosed(t *testing.T) {
	c, g := gateClient(t)
	for _, tt := range []struct {
		code   gate.Code
		closed bool
	}{{gate.NotAllowed, false}, {gate.Gone, true}} {
		read := make(chan bool, 1)
		go func() { _, ok := c.Grid(3, domain.Live); read <- ok }()
		g.says(g.next().id, gate.Refused{Code: tt.code, Text: "because"})
		if soon(t, read) {
			t.Fatal("it was read")
		}
		if err := c.Unread(3); (err == nil) != tt.closed {
			t.Errorf("%s: %v", tt.code, err)
		}
	}
}

func TestAScreenIsReadAndWatched(t *testing.T) {
	c, g := gateClient(t)
	grids := make(chan domain.Grid, 1)
	go func() { grid, _ := c.Grid(3, domain.Live); grids <- grid }()
	g.says(g.next().id, gate.Screen{Seq: 7, From: 12, Top: 12, Oldest: 2, Lines: []string{"first 界", "", "third"}})
	grid := soon(t, grids)
	if grid.Top != 12 || grid.Size.H != 3 || grid.At(0, 0).Content != "first 界" || grid.At(0, 2).Content != "third" {
		t.Errorf("it shows %+v", grid)
	}
	if state, ok := c.State(3); !ok || state.Dropped != 2 || state.LiveTop() != 12 {
		t.Errorf("its history is %+v", state)
	}
	waits := g.next()
	if r, ok := waits.r.(gate.ReadWindow); !ok || r.Since != 7 || r.Window != 3 {
		t.Fatalf("it waits with %+v", waits.r)
	}
	select {
	case <-c.Changed():
		t.Fatal("it says that the screen changed")
	default:
	}
	g.says(waits.id, gate.Screen{Seq: 8, Lines: []string{}})
	soon(t, c.Changed())
}

func TestTheAnswerToAQuestionIsPassedOn(t *testing.T) {
	c, g := gateClient(t)
	result := c.Request(domain.ObserveAgent{
		Pane:     OwnWindow,
		Question: &domain.Question{Kind: domain.QuestionChoice, Items: []domain.QuestionItem{{Text: "Which?", Options: []domain.QuestionOption{{Label: "a"}}}}},
		Observations: []observed.Observation{{
			Who: observed.Origin{Harness: "pi", Conversation: "c1"}, At: time.Unix(1700000000, 0), What: observed.Asked{Request: "r1", Kind: agent.Input, Text: "Which?"},
		}},
	})
	a := g.next()
	if _, ok := a.r.(gate.Observe); !ok {
		t.Fatalf("it sends %+v", a.r)
	}
	g.says(a.id, gate.Noted{})
	if r := soon(t, result); r.Err != nil {
		t.Fatal(r.Err)
	}
	g.says(a.id, gate.PassAnswer{Answer: "5", Conversation: "c1", Request: "r1", Answers: []gate.Answer{{Picks: []int{0}}}})
	pass, ok := soon(t, c.Events()).(domain.PassAnswer)
	if !ok || pass.ID != "5" || pass.Conversation != "c1" || pass.Request != "r1" || len(pass.Answers) != 1 || pass.Answers[0].Picks[0] != 0 {
		t.Errorf("it hears %+v", pass)
	}
	// The next server of an upgrade is one to connect to again.
	g.Close()
	if ev, ok := soon(t, c.Events()).(domain.Detached); !ok {
		t.Errorf("once the server is gone it hears %+v", ev)
	}
	if err := soon(t, c.Request(domain.DescribeAgent{Text: "x"})).Err; !errors.Is(err, ErrLostServer) {
		t.Errorf("then it says %v", err)
	}
}

// What an agent said can be longer than a gate takes, and that it is done matters more.
func TestTheEndOfATurnIsToldHoweverLongItsWords(t *testing.T) {
	c, g := gateClient(t)
	result := c.Request(domain.ObserveAgent{Pane: OwnWindow, Observations: []observed.Observation{{
		Who: observed.Origin{Harness: "pi", Conversation: "c1"}, What: observed.TurnEnded{How: agent.Completed, Said: strings.Repeat("界\xff", 1<<20)},
	}}})
	a := g.next()
	o, ok := a.r.(gate.Observe)
	if !ok || len(o.Events) != 1 || o.Events[0].What != gate.TurnEnded || o.Events[0].How != "completed" || o.Events[0].Said == "" {
		t.Errorf("it sends %.200v", a.r)
	}
	g.says(a.id, gate.Noted{})
	if err := soon(t, result).Err; err != nil {
		t.Error(err)
	}
}
