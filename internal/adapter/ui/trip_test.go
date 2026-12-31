package ui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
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

// turned is second with another window to the right of 3, which has the focus.
func turned() domain.Snapshot {
	s := second()
	other := s.Windows[0]
	other.ID, other.Pane = 4, 4
	other.Frame.X += other.Frame.W
	other.Content.X += other.Frame.W
	s.Windows[0].Focused = false
	s.Windows, s.Focused = append(s.Windows, other), 4
	return s
}

func TestATripEndsAtItsWindowThoughAnotherGotTheFocus(t *testing.T) {
	t.Parallel()
	f, b := threeMachines(t, 120, 30)
	f.clickAgent(" 5m")
	f.typed("y")
	f.send(tea.PasteMsg{Content: "pasted"})
	f.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
	f.key(tea.Key{Code: 'l', Text: "l"})
	f.typed("y")
	f.answered(b, nil)
	f.from(b, domain.LayoutChanged{Snapshot: turned()})
	b.applied = nil
	f.send(readyMsg{link: b, of: turned()})
	if f.m.backend != b || f.m.trip != nil {
		t.Fatalf("shows %q", f.m.snap.Name)
	}
	// Before the server hears that the user looks, or it takes window 4 for seen.
	if len(b.applied) == 0 || b.applied[0] != (domain.ShowWindow{Session: 2, Window: 3}) {
		t.Errorf("did %+v", b.applied)
	}
	if got := sent[domain.Paste](b); !reflect.DeepEqual(got, []domain.Paste{{Text: "pasted", Session: 2, Window: 3}}) {
		t.Errorf("pasted %+v", got)
	}
	keys := sent[domain.SendKey](b)
	if len(keys) != 2 || keys[0].Session != 2 || keys[0].Window != 3 {
		t.Fatalf("typed %+v", keys)
	}
	if keys[1].Window != 0 {
		t.Errorf("typed after turning to the next window, %+v went to the one before", keys[1])
	}
}

// Whatever a key does, it does to the window that the user went to.
func TestEveryKeyTypedOnATripIsForItsWindow(t *testing.T) {
	t.Parallel()
	prefix := domain.Key{Code: 'b', Mod: domain.ModCtrl}
	keymap := input.DefaultKeymap()
	named := 0
	for _, arrange := range []bool{false, true} {
		bindings := keymap.Bindings
		if arrange {
			bindings = keymap.Arrange
		}
		for _, bound := range bindings {
			if bound.Command == nil || len(bound.Keys) == 0 {
				continue
			}
			f, b := threeMachines(t, 120, 30)
			f.clickAgent(" 5m")
			keys := []domain.Key{prefix, bound.Keys[0]}
			if arrange {
				keys = []domain.Key{prefix, {Code: 'A', Text: "A"}, bound.Keys[0]}
			}
			for _, k := range keys {
				f.key(tea.Key{Code: k.Code, Text: k.Text, Mod: tea.KeyMod(k.Mod)})
			}
			f.answered(b, nil)
			f.from(b, domain.LayoutChanged{Snapshot: turned()})
			b.applied = nil
			f.send(readyMsg{link: b, of: turned()})
			for _, cmd := range b.applied {
				if kill, ok := cmd.(domain.KillSession); ok && kill.ID != 2 {
					t.Errorf("%s: %+v", bound.Name, kill)
				}
				if in, id, ok := domain.WindowOf(cmd); ok {
					named++
					if in != 2 || id != 3 {
						t.Errorf("%s: %T for window %d of session %d", bound.Name, cmd, id, in)
					}
				}
			}
		}
	}
	if named < 20 {
		t.Errorf("only %d keys did something to a window", named)
	}
}

// Keys on the way can lead somewhere else again, and those after them are for there.
func TestWhatIsTypedAfterTurningElsewhereOnATripIsForThere(t *testing.T) {
	t.Parallel()
	up, down, enter := tea.Key{Code: tea.KeyUp}, tea.Key{Code: tea.KeyDown}, tea.Key{Code: tea.KeyEnter}
	for name, tc := range map[string]struct {
		keys []tea.Key
		// home is set if they lead to this machine, and trip if to a window of it.
		home, trip bool
	}{
		"the list of machines": {keys: []tea.Key{{Code: 'r', Text: "r"}, up, enter}, home: true},
		"the list of sessions": {keys: []tea.Key{{Code: 's', Text: "s"}, up, enter}},
		"the list of agents":   {keys: []tea.Key{{Code: 'w', Text: "w"}, down, down, enter}, home: true, trip: true},
		"the next session":     {keys: []tea.Key{{Code: ')', Text: ")"}}},
		"a new window":         {keys: []tea.Key{{Code: 'c', Text: "c"}}},
	} {
		t.Run(name, func(t *testing.T) {
			f, b := threeMachines(t, 120, 30)
			home := f.backend
			f.clickAgent(" 5m")
			f.typed("a")
			f.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
			for _, k := range tc.keys {
				f.key(k)
			}
			f.typed("z")
			f.answered(b, nil)
			f.from(b, domain.LayoutChanged{Snapshot: second()})
			home.applied = nil
			f.send(readyMsg{link: b, of: second()})
			if tc.trip {
				if f.m.trip == nil || f.m.trip.to != f.m.home() {
					t.Fatalf("trip %+v", f.m.trip)
				}
				f.answered(home, nil)
				f.send(readyMsg{link: home, of: f.m.home().layout})
			}
			there, here := sent[domain.SendKey](b), sent[domain.SendKey](home)
			if len(there) == 0 || there[0].Key.Text != "a" || there[0].Window != 3 {
				t.Errorf("workbox got %+v", there)
			}
			if tc.home {
				if len(there) != 1 || len(here) != 1 || here[0].Key.Text != "z" || f.m.view != f.m.home() {
					t.Errorf("workbox got %+v, and this machine %+v", there, here)
				}
			} else if len(there) != 2 || there[1].Window != 0 || len(here) != 0 {
				t.Errorf("workbox got %+v, and this machine %+v", there, here)
			}
		})
	}
}

func TestAWindowRenamedOnATripIsTheOneGoneTo(t *testing.T) {
	t.Parallel()
	for _, onTheWay := range []bool{true, false} { // or once there, before the server says that it has the focus
		f, b := threeMachines(t, 120, 30)
		rename := func() {
			f.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
			f.key(tea.Key{Code: ',', Text: ","})
			f.typed("mine")
			f.key(tea.Key{Code: tea.KeyEnter})
		}
		f.clickAgent(" 5m")
		if onTheWay {
			rename()
		}
		f.answered(b, nil)
		f.from(b, domain.LayoutChanged{Snapshot: turned()})
		f.send(readyMsg{link: b, of: turned()})
		if !onTheWay {
			rename()
		}
		if got := sent[domain.RenameWindow](b); !reflect.DeepEqual(got, []domain.RenameWindow{{Session: 2, ID: 3, Name: "mine"}}) {
			t.Errorf("on the way %v: %+v", onTheWay, got)
		}
	}
}

func TestATripToAWindowThatClosesOnTheWayStays(t *testing.T) {
	t.Parallel()
	without := turned()
	without.Windows = without.Windows[1:]
	for name, ev := range map[string]domain.Event{
		"window":  domain.LayoutChanged{Snapshot: without},
		"session": sessionsNamed("work"),
	} {
		f, b := threeMachines(t, 120, 30)
		f.clickAgent(" 5m")
		f.typed("y")
		f.answered(b, nil)
		f.from(b, ev)
		if want := "second:3 on workbox is gone" + typedDropped; f.m.view != f.m.home() || f.m.trip != nil || f.m.notice != want {
			t.Errorf("%s: shows %q, notice %q", name, f.m.snap.Name, f.m.notice)
		}
	}
}

func TestATripWaitsForTheLayoutThatFollowsAnOlderOne(t *testing.T) {
	t.Parallel()
	f, b := threeMachines(t, 120, 30)
	home := f.m.home()
	f.open("workbox", b, turned())
	f.m.show(home)
	f.settleArea()
	f.clickAgent(" 5m")
	f.answered(b, nil)
	f.send(readyMsg{link: b, of: turned()})
	if f.m.view != home {
		t.Fatal("it shows the layout from before the click")
	}
	f.from(b, domain.LayoutChanged{Snapshot: second()})
	f.send(readyMsg{link: b, of: second()})
	if f.m.view == home || f.m.snap.Focused != 3 {
		t.Errorf("shows %q", f.m.snap.Name)
	}
}

func TestATripBackEndsThoughTheMachineBeforeEnds(t *testing.T) {
	t.Parallel()
	f, b := threeMachines(t, 120, 30)
	home := f.backend
	f.open("workbox", b, second())
	f.settleArea()
	there := f.m.home().layout
	before := there
	before.Focused = 9
	f.from(home, domain.LayoutChanged{Snapshot: before})
	f.clickAgent(" 2m")
	f.typed("y")
	f.answered(home, nil)
	f.from(b, domain.Detached{})
	if f.m.view != f.m.home() {
		t.Fatalf("shows %q", f.m.snap.Name)
	}
	home.applied = nil
	f.from(home, domain.LayoutChanged{Snapshot: there})
	f.send(readyMsg{link: home, of: there})
	if keys := sent[domain.SendKey](home); f.m.trip != nil || len(keys) != 1 || keys[0].Window != 1 {
		t.Errorf("trip %+v, typed %+v", f.m.trip, keys)
	}
}

func TestWhatDoesNotArriveAfterATripIsSaidToBeDropped(t *testing.T) {
	t.Parallel()
	for _, typed := range []string{"", "y"} {
		f, b := threeMachines(t, 120, 30)
		f.clickAgent(" 5m")
		f.typed(typed)
		f.answered(b, nil)
		f.from(b, domain.LayoutChanged{Snapshot: turned()})
		trip := f.m.trip
		f.send(readyMsg{link: b, of: turned()})
		d := &delivery{trip: trip}
		for i, reply := range b.replies {
			reply <- domain.Result{Err: domain.ErrUnknownWindow}
			if i == 0 {
				d.replies = append(d.replies, reply)
			} else {
				d.typed = append(d.typed, reply)
			}
		}
		f.send(d.wait()())
		want := "second:3 on workbox is gone"
		if typed != "" {
			want += typedDropped
		}
		if f.m.notice != want {
			t.Errorf("typed %q: notice %q", typed, f.m.notice)
		}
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
