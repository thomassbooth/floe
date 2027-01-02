package service

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// keyLog notes who typed each key: floe for an answer, or someone in the window.
type keyLog struct {
	*fakeHost
	by []string
}

func (h *keyLog) SendKey(id domain.PaneID, key domain.Key) {
	h.by = append(h.by, "someone")
	h.fakeHost.SendKey(id, key)
}

func (h *keyLog) TypeAt(id domain.PaneID, version uint64, key domain.Key, text string) bool {
	ok := h.fakeHost.TypeAt(id, version, key, text)
	if ok {
		h.by = append(h.by, "floe")
	}
	return ok
}

// asked is a call that needs a permission, and what came of it.
type asked struct {
	id, line string
	by       string // who allowed it
	over     bool
}

// given is an answer that someone gave from outside the window.
type given struct {
	line   string // what they read
	reply  <-chan domain.Result
	result *domain.Result
	typed  int // keys of floe's before it
}

// answersWorld has an agent that asks about its calls one after the other, reads
// keys when it gets to it, and draws after that.
type answersWorld struct {
	*stepped
	keys    *keyLog
	who     observed.Origin
	calls   []*asked
	read    int
	closed  bool
	answers []*given
	left    []string
	// wrongs are what went wrong on the way.
	wrongs []string
}

func newAnswersWorld(left []string) *answersWorld {
	s := newStepped()
	w := &answersWorld{stepped: s, keys: &keyLog{fakeHost: s.host}, left: slices.Clone(left), who: observed.Origin{
		Harness: "claude", Window: paneWindow(1), Conversation: "c", Process: observed.Process{PID: 100, Started: 1},
	}}
	w.Service = New(w.keys, Options{Title: "sh", Now: s.clock.Now, After: s.clock.After, Roll: func() float64 { return 0 }})
	w.joins(1)
	w.does(1, domain.SetArea{Size: domain.Size{W: 80, H: 24}})
	w.does(1, domain.CreateSession{Name: "s"})
	s.host.setBusy(1, true)
	w.says(domain.ObserveAgent{}, observed.PromptTaken{})
	w.sees()
	w.asks("c1", "touch a")
	w.sees()
	return w
}

func (w *answersWorld) says(c domain.ObserveAgent, what observed.Claim) {
	w.clock.advance(time.Millisecond)
	c.Pane = 1
	c.Observations = []observed.Observation{{Who: w.who, At: w.clock.Now(), What: what}}
	w.does(1, c)
}

func (w *answersWorld) asks(id, line string) {
	w.calls = append(w.calls, &asked{id: id, line: line})
	w.says(domain.ObserveAgent{Call: &domain.ToolCall{ID: id, Action: domain.CallRun, Dir: "/tmp", New: line}}, observed.ToolBegan{Call: agent.ToolCallID(id), Tool: "Bash"})
	w.says(domain.ObserveAgent{}, observed.Asked{Kind: agent.Permission, Call: agent.ToolCallID(id), Text: line})
	w.draws()
}

// current is the call whose dialog the agent shows.
func (w *answersWorld) current() *asked {
	for _, c := range w.calls {
		if c.by == "" {
			return c
		}
	}
	return nil
}

func (w *answersWorld) dialog() *domain.Dialog {
	c := w.current()
	if c == nil {
		return nil
	}
	d := touchDialog()
	d.Text, d.New = c.line+"\nProceed?", c.line
	return d
}

func (w *answersWorld) draws() {
	w.host.show(1, w.dialog())
	w.settle()
}

// sees has floe look at the window, which it does a moment after it changed.
func (w *answersWorld) sees() {
	d, st := w.dialog(), domain.AgentWorking
	if d != nil {
		st = domain.AgentBlocked
	}
	w.host.notify(domain.PaneNotice{Pane: 1, Kind: domain.NoticeAgent, Text: "claude", Agent: st, Sure: true, Dialog: d})
	w.settle()
}

func (w *answersWorld) steps() []string {
	if w.closed {
		return []string{"100ms"}
	}
	out := slices.Clone(w.left)
	slices.Sort(out)
	out = append(slices.Compact(out), "sees", "100ms", "3s")
	if w.read < len(w.keys.by) {
		out = append(out, "reads")
	}
	if slices.ContainsFunc(w.calls, func(c *asked) bool { return c.by != "" && !c.over }) {
		out = append(out, "call ends")
	}
	return out
}

func (w *answersWorld) step(name string) {
	if i := slices.Index(w.left, name); i >= 0 {
		w.left = slices.Delete(w.left, i, i+1)
	}
	switch name {
	case "answer":
		win, _ := w.server.WindowOfPane(1)
		q := win.Agent.Question
		if !q.Any() {
			break
		}
		g := &given{line: q.ForUser().Items[0].Text, typed: w.typed()}
		g.reply = w.does(1, domain.AnswerAgent{Pane: 1, Question: q.ForUser().ID, Answers: []domain.Answer{{Picks: []int{1}}}})
		w.answers = append(w.answers, g)
	case "asks the same":
		w.asks("c2", "touch a")
	case "asks another":
		w.asks("c2", "rm b")
	case "someone types":
		w.does(1, domain.SendKey{Key: domain.Key{Code: '1', Text: "1"}})
	case "upgrade":
		w.upgraded()
	case "closes":
		w.closed = true
		w.host.Kill(1)
		w.settle()
	case "reads":
		for ; w.read < len(w.keys.by); w.read++ {
			if c := w.current(); c != nil {
				c.by = w.keys.by[w.read]
				if c.by == "floe" && !w.wasGiven(c.line) {
					w.wrongs = append(w.wrongs, "floe allowed what nobody was asked about")
				}
			}
		}
		w.draws()
	case "call ends":
		for _, c := range w.calls {
			if c.by != "" && !c.over {
				c.over = true
				w.says(domain.ObserveAgent{}, observed.ToolEnded{Call: agent.ToolCallID(c.id)})
				break
			}
		}
	case "sees":
		w.sees()
	case "100ms", "3s":
		d, _ := time.ParseDuration(name)
		w.clock.advance(d)
		w.fires()
	}
	w.hear()
}

// upgraded has a next server go on, unless this one is typing an answer.
func (w *answersWorld) upgraded() {
	var over domain.Handover
	if err := w.handOver(handover{pass: func(h domain.Handover, _ func()) error { over = h; return nil }}); err != nil {
		if !errors.Is(err, errBusy) {
			w.wrongs = append(w.wrongs, err.Error())
		}
		return
	}
	before, _ := w.server.WindowOfPane(1)
	w.Service = New(w.keys, Options{Title: "sh", Now: w.clock.Now, After: w.clock.After, Roll: func() float64 { return 0 }, From: &over})
	if err := w.takeOver(over); err != nil {
		w.wrongs = append(w.wrongs, err.Error())
	}
	if after, _ := w.server.WindowOfPane(1); !reflect.DeepEqual(after.Agent, before.Agent) {
		w.wrongs = append(w.wrongs, "an agent shows as something else after an upgrade")
	}
	w.joins(1)
	w.does(1, domain.SetArea{Size: domain.Size{W: 80, H: 24}})
	w.does(1, domain.AttachSession{})
}

// fires runs what waits for a time that has come.
func (w *answersWorld) fires() {
	for range 10 {
		select {
		case <-w.Service.answers.due():
			w.turn(w.Service.answers.tick)
		case <-w.reconcile.due():
			w.turn(w.reconcile.tick)
		case <-w.agents.due():
			w.turn(w.agents.tick)
		default:
			return
		}
	}
}

func (w *answersWorld) typed() (n int) {
	for _, by := range w.keys.by {
		if by == "floe" {
			n++
		}
	}
	return n
}

func (w *answersWorld) wasGiven(line string) bool {
	return slices.ContainsFunc(w.answers, func(g *given) bool { return strings.Contains(g.line, line) })
}

func (w *answersWorld) hear() {
	for _, g := range w.answers {
		select {
		case r := <-g.reply:
			g.result = &r
			typed := w.typed() > g.typed
			allowed := slices.ContainsFunc(w.calls, func(c *asked) bool { return c.by == "floe" && strings.Contains(g.line, c.line) })
			switch {
			case r.Err == nil && !typed:
				w.wrongs = append(w.wrongs, "it says that an answer was given that was never typed")
			case r.Err == nil && !allowed && !w.closed:
				w.wrongs = append(w.wrongs, "it says that an answer was given before the agent took it")
			case r.Err != nil && allowed && typed && !w.closed:
				w.wrongs = append(w.wrongs, fmt.Sprintf("it says %q of an answer that the agent took", r.Err))
			}
		default:
		}
	}
}

// ends has all that is on its way arrive, and says what went wrong.
func (w *answersWorld) ends() []string {
	for _, s := range []string{"reads", "sees", "3s", "reads", "sees", "3s", "3s"} {
		if !w.closed || s == "3s" {
			w.step(s)
		}
	}
	for _, g := range w.answers {
		if g.result == nil {
			w.wrongs = append(w.wrongs, "an answer never gets a result")
		}
	}
	if c := w.current(); c != nil && !w.closed {
		win, _ := w.server.WindowOfPane(1)
		switch {
		case win.Agent.State != domain.AgentBlocked:
			w.wrongs = append(w.wrongs, fmt.Sprintf("the agent asks, but shows as %v", win.Agent.State))
		case !win.Agent.Question.Any():
			w.wrongs = append(w.wrongs, "the agent asks, but nobody can read or answer it from outside its window")
		}
	}
	return w.wrongs
}

func surveyAnswers(left []string, most int) (count map[string]int, first map[string][]string, played int) {
	count, first = map[string]int{}, map[string][]string{}
	for paths := [][]string{nil}; len(paths) > 0; paths = paths[1:] {
		path := paths[0]
		w := newAnswersWorld(left)
		for _, s := range path {
			w.step(s)
		}
		next := w.steps()
		if len(path) < most {
			for _, s := range next {
				paths = append(paths, append(slices.Clone(path), s))
			}
		}
		played++
		for _, kind := range w.ends() {
			if count[kind]++; count[kind] == 1 {
				first[kind] = path
			}
		}
	}
	return count, first, played
}

// Two calls that look the same in the dialog are left out: once the first is
// allowed the second looks as if nothing happened, and floe says so.
func TestAnswersGoOnlyToWhatWasAskedInAnyOrder(t *testing.T) {
	t.Parallel()
	most := 5
	for _, left := range [][]string{
		{"answer", "closes"},
		{"answer", "answer", "asks another", "someone types"},
		{"answer", "asks another", "upgrade", "upgrade"},
	} {
		count, first, played := surveyAnswers(left, most)
		t.Logf("%q: %d orders", left, played)
		for kind, n := range count {
			t.Errorf("%q: %s in %d of %d orders, such as %s", left, kind, n, played, strings.Join(first[kind], ", "))
		}
	}
}
