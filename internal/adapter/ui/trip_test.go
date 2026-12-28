package ui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// answered has a server answer the oldest request of the trip.
func (f *fleet) answered(b *fakeBackend, err error) {
	f.t.Helper()
	b.replies = nil
	f.send(tripAnswerMsg{trip: f.m.trip, result: domain.Result{Err: err}})
}

// second is session 2 of workbox, with focus in window 3.
func second() domain.Snapshot {
	s := session("second", "claude")
	s.Session, s.Focused = 2, 3
	s.Windows[0].ID, s.Windows[0].Pane = 3, 3
	return s
}

func (f *fleet) clickAgent(text string) {
	f.t.Helper()
	y := f.rowOf(text)
	f.press(5, y, 0)
	f.release(5, y, 0)
}

func TestAClickOnAnAgentElsewhereGoesStraightToIt(t *testing.T) {
	t.Parallel()
	f, b := threeMachines(t, 120, 30)
	home := f.backend
	home.applied, b.applied = nil, nil
	f.clickAgent(" 5m")
	if got := sent[domain.ShowWindow](b); !reflect.DeepEqual(got, []domain.ShowWindow{{Session: 2, Window: 3}}) {
		t.Fatalf("asked for %+v", got)
	}
	// It is not to count as looking at what had focus there.
	if last := b.applied[len(b.applied)-1]; last != (domain.TerminalFocus{Focused: true}) {
		t.Errorf("last came %+v", last)
	}

	// Typing on the way is for the agent.
	f.typed("yes")
	f.send(tea.PasteMsg{Content: "pasted"})
	stays := func(when string) {
		t.Helper()
		if f.m.backend != home || f.m.snap.Name != "floe" {
			t.Fatalf("%s, %q shows", when, f.m.snap.Name)
		}
	}
	other := session("work", "claude")
	f.from(b, domain.LayoutChanged{Snapshot: other})
	f.send(readyMsg{link: b, of: other})
	stays("with another session there")
	f.answered(b, nil)
	stays("before the session is there")
	f.from(b, domain.LayoutChanged{Snapshot: second()})
	f.send(readyMsg{link: b, of: other})
	stays("before its screens are there")
	if keys := sent[domain.SendKey](b); len(keys) != 0 {
		t.Fatalf("typed %v too early", keys)
	}
	f.send(readyMsg{link: b, of: second()})
	if f.m.backend != b || f.m.snap.Name != "second" || f.m.trip != nil {
		t.Fatalf("shows %q", f.m.snap.Name)
	}
	if n, pasted := len(sent[domain.SendKey](b)), sent[domain.Paste](b); n != 3 || len(pasted) != 1 {
		t.Errorf("typed %d keys and pasted %v", n, pasted)
	}
	if n := len(sent[domain.SendKey](home)) + len(sent[domain.Paste](home)); n != 0 {
		t.Errorf("%d went to this machine", n)
	}

	// The rows moved under the mouse, so a second click there is dropped.
	n := len(b.applied)
	f.m.sidebarLayout()
	f.press(f.m.lastClick.x, f.m.lastClick.y, 0)
	if len(b.applied) != n || f.m.trip != nil {
		t.Errorf("a double-click did %v", b.applied[n:])
	}
}

func TestGoingBackToAMachineThatAlreadyShowsIt(t *testing.T) {
	t.Parallel()
	f, b := threeMachines(t, 120, 30)
	f.open("workbox", b, second())
	f.settleArea()
	home := f.backend
	home.applied = nil
	f.clickAgent("floe") // its session, which has not changed
	if got := sent[domain.SwitchSession](home); !reflect.DeepEqual(got, []domain.SwitchSession{{ID: 1}}) {
		t.Fatalf("asked for %+v", got)
	}
	f.answered(home, nil)
	f.send(readyMsg{link: home, of: f.m.home().layout})
	if f.m.backend != home || f.m.trip != nil {
		t.Fatalf("shows %q", f.m.snap.Name)
	}
}

func TestATripThatFailsSaysWhyAndStays(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fail func(*fleet, *fakeBackend)
		want string
	}{
		"gone":         {func(f *fleet, b *fakeBackend) { f.answered(b, errors.New("no window 3")) }, "second:3 on workbox is gone"},
		"silent":       {func(f *fleet, _ *fakeBackend) { f.send(tripTimeMsg{trip: f.m.trip, over: true}) }, "workbox does not answer"},
		"disconnected": {func(f *fleet, b *fakeBackend) { f.from(b, domain.Detached{Err: errors.New("lost")}) }, "workbox is disconnected"},
	} {
		t.Run(name, func(t *testing.T) {
			f, b := threeMachines(t, 120, 30)
			f.clickAgent(" 5m")
			trip := f.m.trip
			f.typed("y")
			f.backend.applied = nil
			tc.fail(f, b)
			if f.m.view != f.m.home() || f.m.trip != nil || f.m.notice != tc.want+", and what you typed was dropped" {
				t.Errorf("notice %q", f.m.notice)
			}
			if n := len(sent[domain.SendKey](f.backend)); n != 0 {
				t.Error("a key meant for the agent went to this machine")
			}
			defer func() {
				if name != "disconnected" {
					f.clickAgent(" 5m")
					if f.m.notice != "" {
						t.Errorf("the next try still says %q", f.m.notice)
					}
				}
			}()
			// What still comes of it moves nothing.
			f.send(tripAnswerMsg{trip: trip})
			f.from(b, domain.LayoutChanged{Snapshot: second()})
			f.send(readyMsg{link: b, of: second()})
			if f.m.view != f.m.home() {
				t.Error("it went there all the same")
			}
			if focus := sent[domain.TerminalFocus](b); name != "disconnected" && !focus[len(focus)-1].Aside {
				t.Error("the machine still thinks that it shows")
			}
		})
	}
}

func TestAClickElsewhereEndsTheTrip(t *testing.T) {
	t.Parallel()
	f, b := threeMachines(t, 120, 30)
	f.clickAgent(" 5m")
	f.press(60, 20, 0)
	f.release(60, 20, 0)
	f.from(b, domain.LayoutChanged{Snapshot: second()})
	f.send(readyMsg{link: b, of: second()})
	if f.m.trip != nil || f.m.view != f.m.home() || f.m.notice != "" {
		t.Errorf("shows %q, notice %q", f.m.snap.Name, f.m.notice)
	}
}

func TestTheNextAgentIsOnAnyMachine(t *testing.T) {
	t.Parallel()
	f, b := threeMachines(t, 120, 30)
	c := f.connect("buildbox")
	f.from(c, domain.AgentsChanged{Agents: []domain.WindowInfo{
		agentIn(1, "ci", 1, 1, ago(blocked, 8*60*60*1e9)),
		agentIn(1, "ci", 2, 2, ago(done, 9*60*60*1e9)),
	}})
	next := func() {
		f.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
		f.key(tea.Key{Code: 'g', Text: "g"})
	}
	arrive := func(b *fakeBackend, window domain.WindowID) {
		t.Helper()
		if f.m.trip == nil || f.m.trip.window != window || f.m.trip.to.link != b {
			t.Fatalf("goes to %+v", f.m.trip)
		}
		s := session("there", "claude")
		s.Focused, s.Windows[0].ID, s.Windows[0].Pane = window, window, domain.PaneID(window)
		f.from(b, domain.LayoutChanged{Snapshot: s})
		f.answered(b, nil)
		f.send(readyMsg{link: b, of: s})
	}
	next()
	arrive(c, 1) // waited longest
	next()
	arrive(b, 1)
	next()
	arrive(c, 2) // done comes after blocked
	next()
	if got := sent[domain.ShowWindow](c); f.m.trip != nil || got[len(got)-1].Window != 1 {
		t.Errorf("goes to %+v, asked for %v", f.m.trip, got)
	}

	f.from(b, domain.AgentsChanged{})
	f.from(c, domain.AgentsChanged{})
	c.applied = nil
	next()
	if len(sent[domain.FocusAgent](c)) != 1 {
		t.Error("nobody says that no agent is waiting")
	}
}

func TestTheAgentListNamesTheMachine(t *testing.T) {
	t.Parallel()
	f, b := threeMachines(t, 120, 30)
	f.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
	f.key(tea.Key{Code: 'w', Text: "w"})
	list := f.m.overlay.(*agentList)
	v := list.layout(f.m)
	if len(v.items) != 3 || v.items[0].on.id != "workbox" {
		t.Fatalf("lists %+v", v.items)
	}
	text := strings.Join(f.lines(), "\n")
	for _, want := range []string{"workbox · work:1", hereName()} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q:\n%s", want, text)
		}
	}
	// The same pane number here must not take the selection.
	f.key(tea.Key{Code: tea.KeyDown})
	if list.selected == list.layout(f.m).items[0].paneAt() {
		t.Error("the selection did not move")
	}
	f.key(tea.Key{Code: tea.KeyUp})
	f.key(tea.Key{Code: tea.KeyEnter})
	if f.m.overlay != nil || f.m.trip == nil || len(sent[domain.ShowWindow](b)) != 1 {
		t.Errorf("trip %+v", f.m.trip)
	}
}

func TestTheStatusBarCountsWhoWaitsOnConnectedMachines(t *testing.T) {
	t.Parallel()
	f, _ := threeMachines(t, 120, 30)
	if bar := f.bar(); !strings.Contains(bar, " 1 needs you ") {
		t.Errorf("bar = %q", bar)
	}
	f.set("workbox", MachineAway, nil)
	if bar := f.bar(); strings.Contains(bar, "need") {
		t.Errorf("bar = %q", bar)
	}
}

func TestAMachineThatWasNeverOpenedNotifiesByName(t *testing.T) {
	t.Parallel()
	f, b := threeMachines(t, 120, 30)
	f.m.notify = true
	if f.m.alert != nil {
		t.Fatalf("what was there on connecting raised %+v", f.m.alert)
	}
	agents := func(third domain.Agent) domain.AgentsChanged {
		return domain.AgentsChanged{Agents: []domain.WindowInfo{agentIn(1, "work", 1, 1, blocked), agentIn(2, "second", 3, 3, third)}}
	}
	f.from(b, agents(done))
	if f.m.alert == nil || !strings.Contains(f.m.alert.text, "workbox") {
		t.Fatalf("alert %+v", f.m.alert)
	}
	// This machine's pane 3 has nothing to do with it.
	f.from(f.backend, domain.AgentsChanged{})
	if f.m.alert == nil {
		t.Error("another machine took the alert away")
	}
	_, cmd := f.m.Update(eventMsg{from: b, event: domain.AgentNeedsYou{Agent: agentIn(2, "second", 3, 3, done)}})
	batch := cmd().(tea.BatchMsg)
	if got := raws(batch[len(batch)-1]); len(got) != 1 || !strings.Contains(got[0], "workbox") {
		t.Errorf("printed %q", got)
	}

	// After a reconnection, what happened meanwhile is no news.
	f.from(b, domain.Detached{Err: errors.New("lost")})
	f.set("workbox", MachineAway, nil)
	if f.m.alert != nil {
		t.Errorf("sends the user to a machine that is gone: %+v", f.m.alert)
	}
	f.m.alert = nil
	again := f.connect("workbox")
	f.from(again, agents(failed))
	if f.m.alert != nil {
		t.Errorf("reconnecting raised %+v", f.m.alert)
	}
}

func TestEveryMachineHearsWhetherTheUserIsHere(t *testing.T) {
	t.Parallel()
	f, b := threeMachines(t, 120, 30)
	last := func(b *fakeBackend) domain.TerminalFocus {
		all := sent[domain.TerminalFocus](b)
		return all[len(all)-1]
	}
	f.send(tea.BlurMsg{})
	if got := last(b); got != (domain.TerminalFocus{Aside: true}) {
		t.Errorf("workbox heard %+v", got)
	}
	if got := last(f.backend); got != (domain.TerminalFocus{}) {
		t.Errorf("this machine heard %+v", got)
	}
	f.send(tea.FocusMsg{})
	if got := last(b); got != (domain.TerminalFocus{Focused: true, Aside: true}) {
		t.Errorf("workbox heard %+v", got)
	}
	f.open("workbox", b, second())
	if got := last(b); got != (domain.TerminalFocus{Focused: true}) {
		t.Errorf("workbox heard %+v", got)
	}
	if got := last(f.backend); got != (domain.TerminalFocus{Focused: true, Aside: true}) {
		t.Errorf("this machine heard %+v", got)
	}
}
