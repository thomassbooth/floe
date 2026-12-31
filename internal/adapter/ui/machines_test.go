package ui

import (
	"context"
	"errors"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// fakeMachines has a list that the tests change, and records what is asked.
type fakeMachines struct {
	list  MachineList
	asked []string
	// suggest is what a search finds, until searching is done.
	suggest   chan Suggestion
	searching context.Context
}

func (f *fakeMachines) List() MachineList {
	return MachineList{Machines: slices.Clone(f.list.Machines), Problem: f.list.Problem, Here: "here"}
}
func (f *fakeMachines) Changed() <-chan struct{} { return nil }
func (f *fakeMachines) SuggestName(address string) (string, error) {
	if strings.Contains(address, " ") {
		return "", errors.New("it has spaces")
	}
	return address, nil
}

// SuggestUser knows only of box who to log in as.
func (f *fakeMachines) SuggestUser(address string) string {
	if address == "box" || strings.Contains(address, "@") {
		return ""
	}
	return "thom"
}

func (f *fakeMachines) Suggest(ctx context.Context) <-chan Suggestion {
	f.searching, f.suggest = ctx, make(chan Suggestion, 100)
	return f.suggest
}

func (f *fakeMachines) Add(address, name string) (string, error) {
	if name == "taken" {
		return "", errors.New("there is one already")
	}
	f.asked = append(f.asked, "add "+address+" as "+name)
	f.list.Machines = append(f.list.Machines, SavedMachine{ID: name, Machine: Machine{Name: name}, Address: address})
	return name, nil
}

func (f *fakeMachines) SetAddress(id, address string) error {
	f.asked = append(f.asked, "move "+id+" to "+address)
	return nil
}

func (f *fakeMachines) Rename(id, name string) error {
	f.asked = append(f.asked, "rename "+id+" to "+name)
	return nil
}

func (f *fakeMachines) Remove(id string) error {
	f.asked = append(f.asked, "remove "+id)
	f.list.Machines = slices.DeleteFunc(f.list.Machines, func(s SavedMachine) bool { return s.ID == id })
	return nil
}

func (f *fakeMachines) Connect(id string) { f.asked = append(f.asked, "connect "+id) }

func (f *fakeMachines) Login(id string) tea.ExecCommand {
	f.asked = append(f.asked, "log in to "+id)
	return noLogin{}
}

func (f *fakeMachines) Install(id string) tea.ExecCommand {
	f.asked = append(f.asked, "install on "+id)
	return noLogin{}
}

type noLogin struct{}

func (noLogin) Run() error          { return nil }
func (noLogin) SetStdin(io.Reader)  {}
func (noLogin) SetStdout(io.Writer) {}
func (noLogin) SetStderr(io.Writer) {}

// fleet is a client with this machine on the screen and others on its list.
type fleet struct {
	*client
	machines *fakeMachines
}

func session(name, title string) domain.Snapshot {
	return domain.Snapshot{
		Session: 1, Name: name, Area: domain.Rect{W: 100, H: 29}, Focused: 1,
		Windows: []domain.WindowView{{
			ID: 1, Pane: 1, Title: title, Focused: true, Frame: testWindow, Content: testWindow.Inset(1),
		}},
	}
}

func newFleet(t *testing.T, names ...string) *fleet {
	t.Helper()
	b := &fakeBackend{states: map[domain.PaneID]domain.PaneState{1: {}}}
	machines := &fakeMachines{}
	for _, name := range names {
		machines.list.Machines = append(machines.list.Machines, SavedMachine{ID: name, Machine: Machine{Name: name, Elsewhere: true}, Address: name})
	}
	f := &fleet{machines: machines, client: &client{
		t: t, backend: b,
		m: New(b, Options{Config: Config{Keymap: input.DefaultKeymap()}, Machines: machines}),
	}}
	f.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	f.show(session("home", "home-window"))
	f.sync()
	return f
}

// sync has the client see what the test did to the list.
func (f *fleet) sync() {
	f.t.Helper()
	f.send(machinesChangedMsg{})
}

func (f *fleet) set(name string, state MachineState, b Backend) {
	f.t.Helper()
	for i := range f.machines.list.Machines {
		if s := &f.machines.list.Machines[i]; s.ID == name {
			s.State, s.Backend, s.Status = state, b, map[MachineState]string{
				MachineConnected: "connected", MachineAway: "disconnected", MachineNeedsLogin: "needs login", MachineStuck: "no floe",
			}[state]
		}
	}
	f.sync()
}

func (f *fleet) connect(name string) *fakeBackend {
	f.t.Helper()
	b := &fakeBackend{states: map[domain.PaneID]domain.PaneState{1: {}}}
	f.set(name, MachineConnected, b)
	return b
}

func (f *fleet) from(b Backend, ev domain.Event) {
	f.t.Helper()
	f.send(eventMsg{from: b, event: ev})
}

// open selects a connected machine, whose server answers with s.
func (f *fleet) open(name string, b *fakeBackend, s domain.Snapshot) {
	f.t.Helper()
	f.pick(name)
	f.from(b, domain.LayoutChanged{Snapshot: s})
	f.send(readyMsg{link: b, of: s})
	if f.m.backend != b {
		f.t.Fatalf("%s is not on the screen", name)
	}
}

// pick presses enter on a machine in the list.
func (f *fleet) pick(id string) {
	f.t.Helper()
	f.m.openMachineList()
	f.m.overlay.(*machineList).selected = id
	f.send(tea.KeyPressMsg{Code: tea.KeyEnter})
}

func (f *fleet) typed(s string) {
	f.t.Helper()
	for _, r := range s {
		f.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestNothingIsAskedOfAMachineThatIsNotOpened(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	b := f.connect("workbox")
	// It is asked for its agents, for the list of them all, and hears that the
	// user is at this terminal but looks elsewhere.
	want := []domain.Command{domain.Watch{}, domain.TerminalFocus{Focused: true, Aside: true}}
	if !reflect.DeepEqual(b.applied, want) || b.grids != 0 {
		t.Errorf("sent %v and fetched %d screens", b.applied, b.grids)
	}
	if f.m.backend != f.backend {
		t.Error("it opened by itself")
	}
}

func TestAMachineShowsOnceItsScreensAreThere(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	b := f.connect("workbox")
	f.pick("workbox")
	if got := sent[domain.AttachSession](b); !reflect.DeepEqual(got, []domain.AttachSession{{}}) {
		t.Fatalf("attached %+v", got)
	}
	if f.m.backend != f.backend {
		t.Fatal("it shows before there is anything to show")
	}
	f.from(b, domain.LayoutChanged{Snapshot: session("far", "far-window")})
	if f.m.backend != f.backend {
		t.Fatal("it shows before its screens are there")
	}
	f.send(readyMsg{link: b, of: session("far", "far-window")})
	if f.m.backend != b || f.m.snap.Name != "far" || f.m.overlay != nil {
		t.Errorf("shows %q, overlay %T", f.m.snap.Name, f.m.overlay)
	}
	if got := sent[domain.TerminalFocus](f.backend); len(got) == 0 || !got[len(got)-1].Aside {
		t.Errorf("this machine was not told that another shows: %v", got)
	}
}

func TestLeavingTheListStopsWaitingForAMachine(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]tea.Msg{
		"escape":            tea.KeyPressMsg{Code: tea.KeyEscape},
		"another selection": tea.KeyPressMsg{Code: tea.KeyUp},
		"a click outside":   tea.MouseClickMsg{X: 1, Y: 1, Button: tea.MouseLeft},
	} {
		f := newFleet(t, "workbox")
		b := f.connect("workbox")
		f.pick("workbox")
		f.send(leave)
		f.from(b, domain.LayoutChanged{Snapshot: session("far", "far-window")})
		f.send(readyMsg{link: b, of: session("far", "far-window")})
		if f.m.backend != f.backend {
			t.Errorf("%s: it opened all the same", name)
		}
	}
}

// Both machines have a session 1 with a window 1 and a pane 1.
func TestMachinesWithTheSameNumbersDoNotMix(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	f.backend.states[1] = domain.PaneState{Scrollback: 40}
	f.m.top[1] = 7
	b := f.connect("workbox")
	f.open("workbox", b, session("far", "far-window"))
	if f.m.topOf(1) != domain.Live {
		t.Errorf("at line %d, as on the other machine", f.m.top[1])
	}

	// What this machine says now stays with it.
	home := f.backend
	f.from(home, domain.LayoutChanged{Snapshot: session("renamed", "late-window")})
	f.from(home, domain.SessionsChanged{Sessions: []domain.SessionInfo{{Name: "renamed"}}})
	f.from(home, domain.AgentsChanged{Agents: []domain.WindowInfo{{Pane: 1}}})
	f.from(home, domain.CommandFailed{Err: errors.New("too late")})
	f.from(home, domain.AgentNeedsYou{})
	if f.m.snap.Name != "far" || len(f.m.sessions.Sessions) != 0 || len(f.m.agents) != 0 || f.m.notice != "" || f.m.alert != nil {
		t.Errorf("shows %q, %v, %v, %q, %v", f.m.snap.Name, f.m.sessions, f.m.agents, f.m.notice, f.m.alert)
	}

	home.applied, b.applied = nil, nil
	f.typed("q")
	if len(home.applied) != 0 || len(b.applied) != 1 {
		t.Errorf("a key went to %v and %v", home.applied, b.applied)
	}

	f.m.top[1] = 3 // after typing, which goes back to the bottom
	f.pick("")
	if f.m.backend != home || f.m.snap.Name != "renamed" || f.m.top[1] != 7 || len(f.m.agents) != 1 || len(f.m.sessions.Sessions) != 1 {
		t.Errorf("back at %q, at line %d, %v, %v", f.m.snap.Name, f.m.top[1], f.m.agents, f.m.sessions)
	}
	f.pick("workbox")
	if f.m.backend != b || f.m.top[1] != 3 {
		t.Errorf("at line %d", f.m.top[1])
	}
}

func TestALateAnswerToAnotherMachineIsDropped(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	b := f.connect("workbox")
	home := f.m.view
	f.open("workbox", b, session("far", "far-window"))
	f.send(resultMsg{view: home, result: domain.Result{Err: errors.New("no such session")}})
	f.send(readyMsg{link: f.backend, of: session("far", "far-window")})
	if f.m.notice != "" || f.m.backend != b {
		t.Errorf("notice %q", f.m.notice)
	}
}

func TestABusyMachineThatIsNotShownIsNotDrawn(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	b := f.connect("workbox")
	f.open("workbox", b, session("far", "far-window"))
	f.pick("")
	f.m.nextFrame = f.m.now()
	f.send(frameMsg{})
	b.grids = 0
	drawn := f.m.frame
	for range 5 {
		f.send(changedMsg{from: b})
		f.from(b, domain.LayoutChanged{Snapshot: session("far", "changed")})
	}
	if b.grids != 0 || f.m.frame != drawn {
		t.Errorf("fetched %d screens", b.grids)
	}
	if v := f.m.views["workbox"]; v.listening {
		t.Error("it still waits to hear of changes")
	}
}

func TestTheOpenMachineCarriesOnWhenItIsBack(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	b := f.connect("workbox")
	f.open("workbox", b, session("far", "far-window"))
	f.m.top[1] = 5
	b.away = true
	f.from(b, domain.Detached{Err: errors.New("lost")})
	f.set("workbox", MachineAway, nil)
	if f.m.backend != b || f.m.snap.Name != "far" || !strings.HasPrefix(f.bar(), "  workbox disconnected  far ") {
		t.Fatalf("bar = %q", f.bar())
	}
	f.set("workbox", MachineNeedsLogin, nil)
	if !strings.HasPrefix(f.bar(), "  workbox needs login  far ") {
		t.Errorf("bar = %q", f.bar())
	}
	if slices.Contains(f.machines.asked, "log in to workbox") {
		t.Error("it asked for a login by itself")
	}

	again := f.connect("workbox")
	if got := sent[domain.AttachSession](again); !reflect.DeepEqual(got, []domain.AttachSession{{Name: "far"}}) {
		t.Fatalf("attached %+v", got)
	}
	f.from(again, domain.LayoutChanged{Snapshot: session("far", "far-window")})
	f.send(readyMsg{link: again, of: session("far", "far-window")})
	if f.m.backend != again || f.m.top[1] != 5 || f.m.notice != "" {
		t.Errorf("at line %d, notice %q", f.m.top[1], f.m.notice)
	}
	// The end of the old one says nothing about the new one.
	f.from(b, domain.Detached{Err: errors.New("lost")})
	if f.m.view.link != again {
		t.Error("the new connection was given up")
	}
}

func TestASessionThatIsGoneIsReplacedWithANotice(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	b := f.connect("workbox")
	f.open("workbox", b, session("far", "far-window"))
	f.m.top[1] = 5
	f.from(b, domain.Detached{Err: errors.New("lost")})
	f.set("workbox", MachineAway, nil)
	again := f.connect("workbox")
	f.send(joinedMsg{link: again, session: "far", result: domain.Result{Err: errors.New("no session far")}})
	if got := sent[domain.AttachSession](again); len(got) != 2 || got[1].Name != "" {
		t.Fatalf("attached %+v", got)
	}
	f.from(again, domain.LayoutChanged{Snapshot: session("other", "x")})
	f.send(readyMsg{link: again, of: session("far", "far-window")})
	if f.m.notice != "session far is gone from workbox; this is other" || f.m.topOf(1) != domain.Live {
		t.Errorf("notice %q, at line %d", f.m.notice, f.m.top[1])
	}
}

func TestOnlyTheServerHereEndsFloe(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	b := f.connect("workbox")
	f.open("workbox", b, session("far", "far-window"))
	f.waiting = nil
	f.from(b, domain.Detached{})
	if f.m.backend != f.backend || f.m.notice != "floe on workbox ended" {
		t.Errorf("notice %q", f.m.notice)
	}
	lost := errors.New("lost the server")
	_, cmd := f.m.Update(eventMsg{from: f.backend, event: domain.Detached{Err: lost}})
	if !quits(cmd) {
		t.Error("floe goes on without its own server")
	}
}

func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	switch msg := cmd().(type) {
	case tea.QuitMsg:
		return true
	case tea.BatchMsg:
		return slices.ContainsFunc(msg, quits)
	}
	return false
}

func TestSelectingAMachineDoesWhatItNeeds(t *testing.T) {
	t.Parallel()
	for state, want := range map[MachineState][]string{
		MachineAway:       {"connect workbox"},
		MachineStuck:      {"connect workbox"},
		MachineNeedsLogin: {"connect workbox", "log in to workbox"},
	} {
		f := newFleet(t, "workbox")
		f.set("workbox", state, nil)
		if len(f.machines.asked) != 0 {
			t.Errorf("state %d: did %v by itself", state, f.machines.asked)
		}
		f.pick("workbox")
		f.sync()
		if !slices.Equal(f.machines.asked, want) {
			t.Errorf("state %d: did %v, want %v", state, f.machines.asked, want)
		}
	}
}

func TestAFailedLoginIsNotAskedForAgain(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	f.set("workbox", MachineNeedsLogin, nil)
	f.pick("workbox")
	f.send(loginDoneMsg{err: errors.New("not finished")})
	f.sync()
	if n := len(f.machines.asked); n != 2 {
		t.Errorf("did %v", f.machines.asked)
	}
	if _, ok := f.m.overlay.(*machineList); !ok {
		t.Errorf("overlay is %T, want the list, which says why", f.m.overlay)
	}
}

func TestWhoToLogInAsIsAskedIfTheAddressDoesNotSay(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ address, user, want string }{
		{"den:2222", "", "den:2222"},
		{"den:2222", "tb", "tb@den:2222"},
		{"ssh://den:2222", "tb", "ssh://tb@den:2222"},
		{"tb@den", "none", "tb@den"},
		{"box", "none", "box"},
	} {
		f := newFleet(t)
		f.m.openMachineList()
		f.typed("a" + tc.address)
		f.key(tea.Key{Code: tea.KeyEnter})
		p := f.m.overlay.(*prompt)
		if asks := p.label == "log in as"; asks != (tc.user != "none") {
			t.Errorf("%s: asks for the %s", tc.address, p.label)
			continue
		} else if asks {
			if string(p.text) != "thom" {
				t.Errorf("it suggests %q", string(p.text))
			}
			if tc.user != "" {
				f.key(tea.Key{Code: 'u', Mod: tea.ModCtrl})
				f.typed("t b")
				f.key(tea.Key{Code: tea.KeyEnter})
				if p.err != "it has spaces" {
					t.Errorf("a wrong name: %q", p.err)
				}
				f.key(tea.Key{Code: 'u', Mod: tea.ModCtrl})
				f.typed(tc.user)
			}
			f.key(tea.Key{Code: tea.KeyEnter})
		}
		f.key(tea.Key{Code: 'u', Mod: tea.ModCtrl})
		f.typed("mine")
		f.key(tea.Key{Code: tea.KeyEnter})
		if want := "add " + tc.want + " as mine"; !slices.Contains(f.machines.asked, want) {
			t.Errorf("did %q, want %q", f.machines.asked, want)
		}
	}
}

func TestMachinesAreAddedRenamedAndRemovedByKeys(t *testing.T) {
	t.Parallel()
	f := newFleet(t)
	f.m.openMachineList()
	enter, esc := tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: tea.KeyEscape}
	clear := func() { f.send(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}) }
	f.typed("a")
	f.typed("box")
	f.send(enter)
	clear()
	f.typed("taken")
	f.send(enter)
	if p, ok := f.m.overlay.(*prompt); !ok || p.err != "there is one already" {
		t.Fatalf("overlay is %+v", f.m.overlay)
	}
	clear()
	f.typed("mine")
	f.send(enter)
	f.typed("r")
	clear()
	f.typed("den")
	f.send(enter)
	f.typed("e")
	f.send(esc)
	f.typed("x")
	f.typed("n")
	f.typed("x")
	f.typed("y")
	want := []string{"add box as mine", "connect mine", "rename mine to den", "remove mine"}
	if !slices.Equal(f.machines.asked, want) {
		t.Errorf("did %q, want %q", f.machines.asked, want)
	}
	f.send(esc)
	if f.m.overlay != nil {
		t.Errorf("overlay is %T", f.m.overlay)
	}
}

func TestTheOpenMachineLeavesTheScreenWhenItLeavesTheList(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	b := f.connect("workbox")
	f.open("workbox", b, session("far", "far-window"))
	f.machines.list.Machines = nil
	f.sync()
	if f.m.backend != f.backend || f.m.notice != "workbox is no longer on the list of machines" {
		t.Errorf("notice %q", f.m.notice)
	}
}

func TestWithoutAListTheKeySaysWhy(t *testing.T) {
	t.Parallel()
	c := farClient(t, "workbox", 120, 30)
	c.m.openMachineList()
	if c.m.overlay != nil || !strings.Contains(c.m.notice, "floe --remote shows only workbox") {
		t.Errorf("notice %q", c.m.notice)
	}
}

func TestWrapNote(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text, hint string
		most       int
		want       []string
	}{
		{"", "", 4, nil},
		{"", "do it", 4, []string{"do it"}},
		{"one two three", "do it", 4, []string{"one two", "three", "do it"}},
		{"one two three four five six", "do it", 3, []string{"one two", "three f…", "do it"}},
		{"one two three", "do it", 1, []string{"one two…"}},
		{"one", "do it", 0, nil},
		{"", "do it", -1, nil},
	} {
		if got := wrapNote(c.text, c.hint, 8, c.most); !slices.Equal(got, c.want) {
			t.Errorf("%q, %q in %d lines = %q, want %q", c.text, c.hint, c.most, got, c.want)
		}
	}
}

func (f *fleet) stuck(name string, fix Fix) {
	f.t.Helper()
	for i := range f.machines.list.Machines {
		if f.machines.list.Machines[i].ID == name {
			f.machines.list.Machines[i].Fix = fix
		}
	}
	f.set(name, MachineStuck, nil)
}

var toInstall = Fix{Question: "Install floe v2.0.0 on workbox?", Note: "It goes in ~/.local/bin.", Verb: "install"}

func (f *fleet) installs() int {
	n := 0
	for _, a := range f.machines.asked {
		if a == "install on workbox" {
			n++
		}
	}
	return n
}

func TestFloeIsInstalledOnlyAfterAYes(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	f.stuck("workbox", toInstall)
	if f.m.overlay != nil {
		t.Fatal("it asks by itself")
	}
	for _, no := range []tea.Msg{
		tea.KeyPressMsg{Code: tea.KeyEnter}, tea.KeyPressMsg{Code: tea.KeyEscape},
		tea.KeyPressMsg{Code: 'n', Text: "n"}, tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl},
	} {
		f.pick("workbox")
		if text := strings.Join(f.lines(), "\n"); !strings.Contains(text, toInstall.Question) || !strings.Contains(text, toInstall.Note) {
			t.Fatalf("it does not ask:\n%s", text)
		}
		f.send(no)
		if l, ok := f.m.overlay.(*machineList); !ok || l.selected != "workbox" || f.installs() != 0 {
			t.Fatalf("after %v: overlay %T, %v", no, f.m.overlay, f.machines.asked)
		}
	}

	f.pick("workbox")
	f.typed("y")
	if f.installs() != 1 {
		t.Fatalf("asked for %v", f.machines.asked)
	}
	b := f.connect("workbox")
	f.send(installDoneMsg{id: "workbox"})
	f.from(b, domain.LayoutChanged{Snapshot: session("far", "far-window")})
	f.send(readyMsg{link: b, of: session("far", "far-window")})
	if f.m.backend != b || f.m.overlay != nil {
		t.Errorf("shows %q, overlay %T", f.m.snap.Name, f.m.overlay)
	}
}

func TestAYesIsOnlyForWhatWasAsked(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	f.stuck("workbox", toInstall)
	f.pick("workbox")
	f.stuck("workbox", Fix{Question: "Update floe on workbox from v1.0.0 to v2.0.0?", Verb: "update"})
	f.typed("y")
	if f.installs() != 0 {
		t.Error("it did something else than it asked")
	}
}

func TestAnInstallThatFailsSaysWhy(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	f.stuck("workbox", toInstall)
	f.pick("workbox")
	f.typed("y")
	f.send(installDoneMsg{id: "workbox", err: errors.New("The disk is full.\nNothing on workbox was changed.")})
	if text := strings.Join(f.lines(), "\n"); !strings.Contains(text, "The disk is full.") || !strings.Contains(text, "Nothing on workbox was changed.") {
		t.Fatalf("it does not say why:\n%s", text)
	}
	f.typed("y")
	if _, ok := f.m.overlay.(*machineList); !ok || f.installs() != 1 {
		t.Errorf("overlay %T, %v", f.m.overlay, f.machines.asked)
	}
	// Someone who gives up knows why.
	f.pick("workbox")
	f.typed("y")
	f.send(installDoneMsg{id: "workbox", err: ErrGaveUp})
	if _, ok := f.m.overlay.(*machineList); !ok {
		t.Errorf("overlay %T", f.m.overlay)
	}
}

func TestWhatIsNoLongerAsTheQuestionSaidIsAskedAnew(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	f.stuck("workbox", toInstall)
	f.pick("workbox")
	f.typed("y")
	now := Fix{Question: "Restart floe on workbox?", Note: "This stops the 2 programs running in floe there.", Verb: "restart"}
	f.stuck("workbox", now)
	f.send(installDoneMsg{id: "workbox", err: ErrAskAnew})
	if text := strings.Join(f.lines(), "\n"); !strings.Contains(text, now.Question) || !strings.Contains(text, now.Note) || f.installs() != 1 {
		t.Fatalf("it does not ask:\n%s", text)
	}
	f.typed("y")
	if f.installs() != 2 {
		t.Errorf("asked for %v", f.machines.asked)
	}
}

// The question follows the login that found out, without another.
func TestALoginThatFindsNoFloeLeadsToTheQuestion(t *testing.T) {
	t.Parallel()
	f := newFleet(t, "workbox")
	f.set("workbox", MachineNeedsLogin, nil)
	f.pick("workbox")
	for i := range f.machines.list.Machines {
		f.machines.list.Machines[i].Fix, f.machines.list.Machines[i].State = toInstall, MachineStuck
	}
	f.send(loginDoneMsg{err: errors.New("no floe")})
	if _, ok := f.m.overlay.(*machineFix); !ok {
		t.Errorf("overlay %T", f.m.overlay)
	}
}

func TestAdviceFitsSmallTerminals(t *testing.T) {
	t.Parallel()
	long := Fix{Note: strings.Repeat("floe on workbox is v1.0.0, from Homebrew. ", 6) + "\nbrew update && brew upgrade floe"}
	for _, size := range [][2]int{{120, 30}, {80, 24}, {40, 12}, {20, 8}, {10, 3}, {8, 1}} {
		f := newFleet(t, "workbox")
		f.stuck("workbox", long)
		f.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		f.pick("workbox")
		if _, ok := f.m.overlay.(*machineFix); !ok {
			t.Fatalf("%v: overlay %T", size, f.m.overlay)
		}
		for range 40 {
			f.key(tea.Key{Code: tea.KeyDown})
			f.lines()
		}
		if text := strings.Join(f.lines(), "\n"); size[0] >= 40 && !strings.Contains(text, "upgrade floe") {
			t.Errorf("%v: the end cannot be reached:\n%s", size, text)
		}
	}
}
