package ui

import (
	"errors"
	"image/color"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

func ago(a domain.Agent, d time.Duration) domain.Agent {
	a.Since = sidebarNow.Add(-d)
	return a
}

func sessionsNamed(names ...string) domain.SessionsChanged {
	ev := domain.SessionsChanged{Current: 1}
	for i, n := range names {
		ev.Sessions = append(ev.Sessions, domain.SessionInfo{ID: domain.SessionID(i + 1), Name: n})
	}
	return ev
}

// sized is a fleet on a screen of w by h, at sidebarNow.
func sized(t *testing.T, w, h int, names ...string) *fleet {
	t.Helper()
	f := newFleet(t, names...)
	f.m.now = func() time.Time { return sidebarNow }
	f.m.sidebar = true
	f.send(tea.WindowSizeMsg{Width: w, Height: h})
	return f
}

// threeMachines has an agent here, two sessions of them on workbox and no
// connection to buildbox. All number their sessions, windows and panes alike.
func threeMachines(t *testing.T, w, h int) (*fleet, *fakeBackend) {
	t.Helper()
	f := sized(t, w, h, "workbox", "buildbox")
	s := session("floe", "claude")
	s.Windows[0].Agent = ago(working, 2*time.Minute)
	f.show(s)
	f.from(f.backend, sessionsNamed("floe"))
	f.from(f.backend, domain.AgentsChanged{Agents: []domain.WindowInfo{agentIn(1, "floe", 1, 1, ago(working, 2*time.Minute))}})
	b := f.connect("workbox")
	f.from(b, sessionsNamed("work", "second"))
	f.from(b, domain.AgentsChanged{Agents: []domain.WindowInfo{
		agentIn(1, "work", 1, 1, ago(blocked, 7*time.Hour)),
		agentIn(2, "second", 3, 3, ago(working, 5*time.Minute)),
	}})
	f.set("buildbox", MachineAway, nil)
	f.settleArea()
	return f, b
}

// settleArea has the server here lay its windows out beside the sidebar.
func (f *fleet) settleArea() {
	f.t.Helper()
	f.send(placeTimeoutMsg{n: f.m.placings})
}

func (f *fleet) shows(lines ...string) {
	f.t.Helper()
	got := f.sidebarText()
	for len(got) > 0 && got[len(got)-1] == "" {
		got = got[:len(got)-1]
	}
	if !slices.Equal(got, lines) {
		f.t.Errorf("sidebar:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(lines, "\n"))
	}
}

func (f *fleet) rowOf(text string) int {
	f.t.Helper()
	y := slices.IndexFunc(f.sidebarText(), func(l string) bool { return strings.Contains(l, text) })
	if y < 0 {
		f.t.Fatalf("no %q:\n%s", text, strings.Join(f.sidebarText(), "\n"))
	}
	return y
}

func TestTheSidebarShowsEveryMachine(t *testing.T) {
	f, _ := threeMachines(t, 120, 30)
	here := "  " + hereName() + " "
	here += strings.Repeat("─", 30-ansi.StringWidth(here))
	f.shows(
		"",
		here,
		"",
		"  floe",
		"▌ • claude                  2m",
		"", "",
		"  workbox ────────────────────",
		"",
		"  work",
		"  ? claude                  7h",
		"    Allow rm -rf build?",
		"",
		"  second",
		"  • claude                  5m",
		"", "",
		"  buildbox ────── disconnected",
	)

	// Machines are kept further apart than sessions while there is room.
	f.send(tea.WindowSizeMsg{Width: 120, Height: 18})
	f.shows(
		"",
		here,
		"",
		"  floe",
		"▌ • claude                  2m",
		"",
		"  workbox ────────────────────",
		"",
		"  work",
		"  ? claude                  7h",
		"    Allow rm -rf build?",
		"",
		"  second",
		"  • claude                  5m",
		"",
		"  buildbox ────── disconnected",
	)
	f.send(tea.WindowSizeMsg{Width: 120, Height: 15})
	f.shows(
		"",
		here,
		"  floe",
		"▌ • claude                  2m",
		"",
		"  workbox ────────────────────",
		"  work",
		"  ? claude                  7h",
		"    Allow rm -rf build?",
		"  second",
		"  • claude                  5m",
		"",
		"  buildbox ────── disconnected",
	)

	f.send(tea.WindowSizeMsg{Width: 120, Height: 30})
	f.set("workbox", MachineNeedsLogin, nil)
	f.shows(
		"",
		here,
		"",
		"  floe",
		"▌ • claude                  2m",
		"", "",
		"  workbox ──────── needs login",
		"  buildbox ────── disconnected",
	)
}

func TestTheOpenMachineStandsOutWhereItIs(t *testing.T) {
	f, b := threeMachines(t, 120, 30)
	accent, plain := f.m.theme.Accent, f.m.theme.SidebarFg
	f.open("workbox", b, session("work", "claude"))
	f.settleArea()
	f.open("buildbox", f.connect("buildbox"), session("main", ""))
	f.settleArea()
	h, w, b2 := f.rowOf(hereName()), f.rowOf("workbox"), f.rowOf("buildbox")
	if h != 1 || w < h || b2 < w {
		t.Fatalf("this machine is on row %d, workbox on %d, buildbox on %d", h, w, b2)
	}
	work := session("work", "claude")
	work.Windows[0].Agent = ago(blocked, 7*time.Hour)
	f.open("workbox", b, work)
	f.settleArea()
	if got := []int{f.rowOf(hereName()), f.rowOf("workbox"), f.rowOf("buildbox")}; !slices.Equal(got, []int{h, w, b2}) {
		t.Fatalf("opening another moved them from %v to %v", []int{h, w, b2}, got)
	}
	screen := f.screen()
	if got := fgAt(screen, 2, f.rowOf("workbox")); got != color.Color(accent) {
		t.Errorf("the open machine is %v", got)
	}
	if got, want := fgAt(screen, 2, f.rowOf("workbox")+2), f.m.theme.SidebarSession; got != want {
		t.Errorf("the session on the screen is %v, want %v", got, want)
	}
	// Headings of other machines are plain, and sessions have a color of their own.
	names := f.m.theme.SidebarSession
	for name, want := range map[string]color.Color{hereName() + " ─": plain, "floe": names, "second": names} {
		if got := fgAt(screen, 2, f.rowOf("  "+name)); got != want {
			t.Errorf("%s is %v, want %v", name, got, want)
		}
	}
}

func TestMachinesWithoutAgentsBringNoSidebar(t *testing.T) {
	f := sized(t, 120, 30, "workbox", "buildbox")
	b := f.connect("workbox")
	f.set("buildbox", MachineNeedsLogin, nil)
	if f.m.sidebarShown() {
		t.Fatal("it shows")
	}
	// An agent on a machine that was never opened does.
	f.from(b, domain.AgentsChanged{Agents: []domain.WindowInfo{agentIn(1, "work", 1, 1, working)}})
	if !f.m.sidebarShown() {
		t.Fatal("it does not show")
	}
	f.set("workbox", MachineAway, nil)
	if f.m.sidebarShown() {
		t.Fatal("it stays for agents that nobody can reach")
	}
}

func TestTwoEntriesForOneMachineShowOnce(t *testing.T) {
	f, b := threeMachines(t, 120, 30)
	twin := f.connect("buildbox")
	agents := domain.AgentsChanged{Agents: f.m.views["workbox"].agents}
	f.from(twin, agents)
	for i := range f.machines.list.Machines {
		f.machines.list.Machines[i].Host = "machine-1"
	}
	f.sync()
	if text := strings.Join(f.sidebarText(), "\n"); strings.Contains(text, "buildbox") || !strings.Contains(text, "workbox") {
		t.Errorf("sidebar:\n%s", text)
	}
	if n := len(f.m.allAgents()); n != 3 {
		t.Errorf("%d agents", n)
	}
	f.m.notify = true
	_, cmd := f.m.Update(eventMsg{from: twin, event: domain.AgentNeedsYou{Agent: agents.Agents[0]}})
	batch := cmd().(tea.BatchMsg)
	if got := raws(batch[len(batch)-1]); len(got) != 1 || !strings.Contains(got[0], "workbox") {
		t.Errorf("a notification calls it something else: %q", got)
	}
	// The one that is connected is the one to show.
	b.away = true
	f.set("workbox", MachineAway, nil)
	if text := strings.Join(f.sidebarText(), "\n"); !strings.Contains(text, "buildbox") || strings.Contains(text, "workbox") {
		t.Errorf("sidebar:\n%s", text)
	}
	// A saved machine can be this one.
	f.machines.list.Machines[1].Host = "here"
	f.sync()
	if got := len(f.m.around()); got != 2 {
		t.Errorf("%d machines", got)
	}
}

// crowd has n agents that work and one that is blocked, last, in one session.
func crowd(n int) []domain.WindowInfo {
	var out []domain.WindowInfo
	for i := range n {
		out = append(out, agentIn(1, "work", domain.WindowID(i+1), domain.PaneID(i+1), ago(working, time.Minute)))
	}
	return append(out, agentIn(1, "work", domain.WindowID(n+1), domain.PaneID(n+1), ago(blocked, time.Minute)))
}

func TestWhoNeedsTheUserShowsAtAnyHeight(t *testing.T) {
	for i := 6 * 2; i < 60*2; i++ {
		h, away := i/2, i%2 == 1
		f, b := threeMachines(t, 100, h)
		f.from(b, domain.AgentsChanged{Agents: crowd(12)})
		open := hereName()
		if away {
			open = "workbox"
			elsewhere := session("elsewhere", "")
			elsewhere.Session = 9
			f.open(open, b, elsewhere)
			f.settleArea()
		}
		got := f.sidebarText()
		text := strings.Join(got, "\n")
		if len(got) != h-statusBarHeight {
			t.Fatalf("%d rows on a screen of %d", len(got), h)
		}
		if h >= 7 && (!strings.Contains(text, " ? claude") || !strings.Contains(text, " workbox ─")) {
			t.Errorf("height %d leaves out who is blocked:\n%s", h, text)
		}
		if h > sidebarMinHeading && !strings.Contains(text, " "+open+" ─") {
			t.Errorf("height %d leaves out the open machine:\n%s", h, text)
		}
		// What shows and what is said to be left out are all there is.
		shown, more := 0, 0
		for _, l := range got {
			if strings.Contains(l, " claude ") {
				shown++
			}
		}
		if last := strings.TrimSpace(got[len(got)-1]); strings.HasPrefix(last, "+") {
			for _, r := range strings.TrimPrefix(last, "+") {
				if r < '0' || r > '9' {
					break
				}
				more = more*10 + int(r-'0')
			}
		}
		if shown+more != 14 {
			t.Errorf("height %d shows %d agents and says that %d are left out:\n%s", h, shown, more, text)
		}
	}
}

func TestManyMachinesLeaveRoomForAgents(t *testing.T) {
	var names []string
	for _, r := range "abcdefghijkl" {
		names = append(names, "box-"+string(r))
	}
	f := sized(t, 100, 16, names...)
	b := f.connect("box-a")
	f.from(b, domain.AgentsChanged{Agents: crowd(3)})
	f.settleArea()
	got := f.sidebarText()
	text := strings.Join(got, "\n")
	if strings.Count(text, " claude ") < 2 {
		t.Errorf("headings crowd out the agents:\n%s", text)
	}
	if last := got[len(got)-1]; !strings.Contains(last, "machines") {
		t.Errorf("it does not say that machines are left out: %q", last)
	}
}

func (f *fleet) clickHeading(name string) {
	f.t.Helper()
	y := f.rowOf(" " + name + " ─")
	f.press(5, y, 0)
	f.release(5, y, 0)
}

func TestAClickOnAMachineGoesStraightToIt(t *testing.T) {
	f, b := threeMachines(t, 120, 30)
	home := f.backend
	home.applied, b.applied = nil, nil
	f.clickHeading("workbox")
	if got := sent[domain.AttachSession](b); f.m.overlay != nil || !slices.Equal(got, []domain.AttachSession{{}}) {
		t.Fatalf("overlay %T, asked for %+v", f.m.overlay, got)
	}
	f.typed("ls")
	f.answered(b, nil)
	f.from(b, domain.LayoutChanged{Snapshot: second()})
	f.send(readyMsg{link: b, of: second()})
	if f.m.backend != b || f.m.snap.Name != "second" {
		t.Fatalf("shows %q", f.m.snap.Name)
	}
	if here, there := len(sent[domain.SendKey](home)), len(sent[domain.SendKey](b)); here != 0 || there != 2 {
		t.Errorf("typed %d keys here and %d there", here, there)
	}

	// A click on the open one does nothing, and one on the other goes back.
	n := len(b.applied)
	f.m.lastClick = click{}
	f.clickHeading("workbox")
	if len(b.applied) != n || f.m.overlay != nil || f.m.view.id != "workbox" {
		t.Errorf("it did %v, overlay %T", b.applied[n:], f.m.overlay)
	}
	f.clickHeading(hereName())
	if f.m.view != f.m.home() || f.m.overlay != nil {
		t.Errorf("shows %q, overlay %T", f.m.snap.Name, f.m.overlay)
	}
	// It is as it was left.
	f.m.lastClick = click{}
	f.clickHeading("workbox")
	if f.m.view.id != "workbox" || f.m.snap.Name != "second" {
		t.Errorf("shows %q", f.m.snap.Name)
	}
}

func TestAClickOnAMachineThatIsNotConnected(t *testing.T) {
	t.Run("needs a login", func(t *testing.T) {
		f, _ := threeMachines(t, 120, 30)
		f.set("buildbox", MachineNeedsLogin, nil)
		f.clickHeading("buildbox")
		if !slices.Contains(f.machines.asked, "log in to buildbox") || f.m.overlay != nil {
			t.Fatalf("asked %v, overlay %T", f.machines.asked, f.m.overlay)
		}
		f.send(loginDoneMsg{err: errors.New("exit status 255")})
		if f.m.opening != "" || f.m.overlay != nil || !strings.HasPrefix(f.m.notice, "buildbox: ") {
			t.Errorf("opening %q, overlay %T, notice %q", f.m.opening, f.m.overlay, f.m.notice)
		}
	})
	connecting := func(t *testing.T) *fleet {
		f, _ := threeMachines(t, 120, 30)
		f.set("buildbox", MachineConnecting, nil)
		f.clickHeading("buildbox")
		if f.m.info != "connecting to buildbox" || f.m.overlay != nil {
			t.Fatalf("says %q, overlay %T", f.m.info, f.m.overlay)
		}
		return f
	}
	t.Run("connects", func(t *testing.T) {
		f := connecting(t)
		b := f.connect("buildbox")
		f.from(b, domain.LayoutChanged{Snapshot: second()})
		f.send(readyMsg{link: b, of: second()})
		if f.m.backend != b || f.m.info != "" {
			t.Errorf("shows %q, says %q", f.m.snap.Name, f.m.info)
		}
	})
	t.Run("cannot be reached", func(t *testing.T) {
		f := connecting(t)
		f.set("buildbox", MachineAway, nil)
		if f.m.info != "" || f.m.notice != "buildbox: disconnected" {
			t.Errorf("says %q, notice %q", f.m.info, f.m.notice)
		}
	})
	for name, act := range map[string]func(*fleet){
		"typing":          func(f *fleet) { f.typed("l") },
		"pasting":         func(f *fleet) { f.send(tea.PasteMsg{Content: "ls"}) },
		"a click":         func(f *fleet) { f.press(60, 20, 0) },
		"another machine": func(f *fleet) { f.clickHeading("workbox") },
	} {
		t.Run(name+" calls it off", func(t *testing.T) {
			f := connecting(t)
			act(f)
			b := f.connect("buildbox")
			f.from(b, domain.LayoutChanged{Snapshot: second()})
			f.send(readyMsg{link: b, of: second()})
			if f.m.view != f.m.home() || f.m.info != "" {
				t.Errorf("shows %q, says %q", f.m.snap.Name, f.m.info)
			}
		})
	}
	t.Run("has no floe", func(t *testing.T) {
		f, _ := threeMachines(t, 120, 30)
		f.stuck("buildbox", Fix{Verb: "install", Question: "Install floe on buildbox?", Note: "It goes in ~/.local/bin."})
		f.clickHeading("buildbox")
		if _, ok := f.m.overlay.(*machineFix); !ok {
			t.Fatalf("overlay %T", f.m.overlay)
		}
		f.typed("n")
		if f.m.overlay != nil {
			t.Fatalf("a no leads to %T", f.m.overlay)
		}
		f.clickHeading("buildbox")
		f.typed("y")
		if !slices.Contains(f.machines.asked, "install on buildbox") || f.m.overlay != nil {
			t.Fatalf("asked %v, overlay %T", f.machines.asked, f.m.overlay)
		}
		f.send(installDoneMsg{id: "buildbox", clicked: true, err: errors.New("The disk is full.")})
		if o, ok := f.m.overlay.(*machineFix); !ok || !o.failed {
			t.Fatalf("overlay %T", f.m.overlay)
		}
		f.typed("n")
		if f.m.overlay != nil {
			t.Errorf("then %T", f.m.overlay)
		}
	})
}

func TestAgesGoByTheClockOfTheirMachine(t *testing.T) {
	f, _ := threeMachines(t, 120, 30)
	b := &fakeBackend{states: map[domain.PaneID]domain.PaneState{}}
	f.machines.list.Machines[1].ClockAhead = time.Hour
	f.set("buildbox", MachineConnected, b)
	// Blocked for three minutes, by a clock that is an hour ahead.
	f.from(b, domain.AgentsChanged{Agents: []domain.WindowInfo{agentIn(1, "ci", 1, 1, ago(blocked, 3*time.Minute-time.Hour))}})
	row := f.rowOf("buildbox") + 3
	if got := f.sidebarText()[row]; !strings.HasSuffix(got, " 3m") {
		t.Errorf("it reads %q", got)
	}
	// That of workbox waited for longer.
	if a, _ := f.m.nextAgent(); a.on.id != "workbox" {
		t.Errorf("first is %s on %q", a.Target(), a.on.id)
	}
}

func TestADraggedSessionStaysOnItsMachine(t *testing.T) {
	f, b := threeMachines(t, 120, 30)
	b.applied, f.backend.applied = nil, nil
	from := f.rowOf("second")
	f.press(3, from, 0)
	f.move(3, f.rowOf(" floe"), 0) // over a session of this machine
	f.release(3, f.rowOf(" floe"), 0)
	if got := sent[domain.MoveSession](b); !slices.Equal(got, []domain.MoveSession{{ID: 2, Before: 1}}) {
		t.Errorf("moved %+v", got)
	}
	if got := sent[domain.MoveSession](f.backend); len(got) != 0 {
		t.Errorf("moved %+v here", got)
	}
}

func TestABusyMachineThatIsNotOpenIsDrawnOnlyWhenItLooksDifferent(t *testing.T) {
	f, b := threeMachines(t, 120, 30)
	same := domain.AgentsChanged{Agents: slices.Clone(f.m.views["workbox"].agents)}
	f.m.nextFrame = f.m.now()
	f.send(frameMsg{})
	drawn := f.m.frame
	for range 5 {
		f.from(b, same)
		f.from(b, domain.LayoutChanged{Snapshot: session("work", "title")})
		f.from(b, sessionsNamed("work", "second"))
	}
	if f.m.frame != drawn {
		t.Error("it was drawn")
	}
	f.from(b, domain.AgentsChanged{Agents: same.Agents[:1]})
	f.m.nextFrame = f.m.now()
	f.send(frameMsg{})
	if f.m.frame == drawn {
		t.Error("a change was not drawn")
	}
}

// With no machine saved, floe is as it is without a list of them, down to what
// it sends and prints.
func TestWithoutASavedMachineNothingChanges(t *testing.T) {
	type seen struct {
		frames  []string
		applied []domain.Command
		printed []string
	}
	run := func(o Options, size tea.WindowSizeMsg) seen {
		b := &fakeBackend{states: map[domain.PaneID]domain.PaneState{}}
		o.Config = Config{Keymap: input.DefaultKeymap(), Sidebar: true, Notify: true}
		c := &client{t: t, m: New(b, o), backend: b}
		c.m.now = func() time.Time { return sidebarNow }
		if o.Machines != nil {
			c.send(machinesChangedMsg{})
		}
		var out seen
		look := func() {
			c.m.placed()
			out.frames = append(out.frames, c.screen().Render())
		}
		c.send(size)
		s := sidebarSession(size.Width, size.Height)
		c.show(s)
		c.waiting = nil
		look()
		c.send(eventMsg{event: sessionsNamed("work", "play", "ops")})
		c.send(eventMsg{event: domain.AgentsChanged{Agents: elsewhere()}})
		look()
		needs := agentIn(2, "play", 3, 7, ago(blocked, time.Second))
		more := elsewhere()
		more[2] = needs
		c.send(eventMsg{event: domain.AgentsChanged{Agents: more}})
		look() // with an alert
		c.waiting = nil
		c.send(eventMsg{event: domain.AgentNeedsYou{Agent: needs}})
		for _, cmd := range c.waiting {
			if batch, ok := cmd().(tea.BatchMsg); ok {
				out.printed = append(out.printed, raws(batch[len(batch)-1])...)
			}
		}
		c.waiting = nil
		c.send(tea.BlurMsg{})
		c.send(tea.FocusMsg{})
		for _, key := range "gw" {
			c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
			c.key(tea.Key{Code: key, Text: string(key)})
			look()
		}
		c.key(tea.Key{Code: tea.KeyEnter})
		for y := range size.Height {
			c.press(4, y, 0)
			c.release(4, y, 0)
			c.m.lastClick = click{}
			look()
		}
		out.applied = b.applied
		return out
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 120, Height: 30}, {Width: 100, Height: 16}, {Width: 100, Height: 9}, {Width: 80, Height: 24}} {
		want, got := run(Options{}, size), run(Options{Machines: &fakeMachines{}}, size)
		if len(want.printed) == 0 || len(want.applied) < 5 {
			t.Fatalf("the test does little: %+v", want.applied)
		}
		if !reflect.DeepEqual(got.applied, want.applied) || !slices.Equal(got.printed, want.printed) {
			t.Errorf("%v: sent %v and %q\nwant %v and %q", size, got.applied, got.printed, want.applied, want.printed)
		}
		for i := range want.frames {
			if got.frames[i] != want.frames[i] {
				t.Errorf("%v: frame %d is\n%s\nwant\n%s", size, i, got.frames[i], want.frames[i])
			}
		}
	}
}

func (f *fleet) lines() []string {
	screen := f.screen()
	var out []string
	for y := range f.m.height {
		out = append(out, strings.TrimRight(row(screen, y), " "))
	}
	return out
}
