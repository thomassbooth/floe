package ui

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
	"github.com/thomassbooth/floe/internal/theme"
)

// fakeBackend records the commands the UI sends, requests included, which
// the test answers with answer.
type fakeBackend struct {
	applied []domain.Command
	states  map[domain.PaneID]domain.PaneState
	replies []chan domain.Result
	// grids counts screens fetched, one per window per draw.
	grids int
	// screen is on every pane's screen, and onGrid runs as one is fetched.
	screen string
	onGrid func()
	// asked has what was asked of the history, to answer on histories.
	asked     []string
	histories []chan domain.History
	// away is set while the server's machine does not answer.
	away bool
}

func (b *fakeBackend) Connected() bool { return !b.away }

func (b *fakeBackend) Apply(c domain.Command) { b.applied = append(b.applied, c) }

func (b *fakeBackend) Request(c domain.Command) <-chan domain.Result {
	b.applied = append(b.applied, c)
	reply := make(chan domain.Result, 1)
	b.replies = append(b.replies, reply)
	return reply
}

func (b *fakeBackend) answer(r domain.Result) {
	b.replies[0] <- r
	b.replies = b.replies[1:]
}

func (b *fakeBackend) Events() <-chan domain.Event { return nil }
func (b *fakeBackend) Changed() <-chan struct{}    { return nil }
func (b *fakeBackend) Grid(domain.PaneID, int) (domain.Grid, bool) {
	b.grids++
	if b.onGrid != nil {
		b.onGrid()
	}
	if b.screen == "" {
		return domain.Grid{}, false
	}
	return domain.Grid{Size: domain.Size{W: 1, H: 1}, Cells: []domain.Cell{{Content: b.screen, Width: 1}}}, true
}

func (b *fakeBackend) Text(id domain.PaneID, from, to domain.Place, lines bool) <-chan domain.History {
	b.asked = append(b.asked, fmt.Sprint("text ", id, from, to, lines))
	reply := make(chan domain.History, 1)
	b.histories = append(b.histories, reply)
	return reply
}

func (b *fakeBackend) Search(id domain.PaneID, query string) <-chan domain.History {
	b.asked = append(b.asked, fmt.Sprint("search ", id, " ", query))
	reply := make(chan domain.History, 1)
	b.histories = append(b.histories, reply)
	return reply
}

func (b *fakeBackend) State(id domain.PaneID) (domain.PaneState, bool) {
	st, ok := b.states[id]
	return st, ok
}

func sent[T domain.Command](b *fakeBackend) []T {
	var out []T
	for _, c := range b.applied {
		if t, ok := c.(T); ok {
			out = append(out, t)
		}
	}
	return out
}

// testWindow is 40x12 at (10, 5), on a 100x30 terminal whose status bar is
// row 29.
var testWindow = domain.Rect{X: 10, Y: 5, W: 40, H: 12}

type client struct {
	t       *testing.T
	m       Model
	backend *fakeBackend
	// waiting holds the work Update handed back for Bubble Tea to run.
	waiting []tea.Cmd
}

// newClient shows testWindow, with nothing sent or drawn since.
func newClient(t *testing.T) *client {
	t.Helper()
	c := openClient(t, Config{Keymap: input.DefaultKeymap()}, 100, 30)
	c.backend.states[1] = domain.PaneState{}
	c.show(domain.Snapshot{
		Session: 1,
		Name:    "work",
		Area:    domain.Rect{W: 100, H: 29},
		Focused: 1,
		Windows: []domain.WindowView{{
			ID: 1, Pane: 1, Title: "sh", Focused: true,
			Frame: testWindow, Content: testWindow.Inset(1),
		}},
	})
	c.m.nextFrame = time.Time{}
	c.send(frameMsg{})
	c.backend.applied, c.backend.grids, c.waiting = nil, 0, nil
	return c
}

// openClient has had no layout from the server yet.
func openClient(t *testing.T, cfg Config, w, h int) *client {
	t.Helper()
	b := &fakeBackend{states: map[domain.PaneID]domain.PaneState{}}
	c := &client{t: t, m: New(b, Options{Config: cfg}), backend: b}
	c.send(tea.WindowSizeMsg{Width: w, Height: h})
	return c
}

func (c *client) show(s domain.Snapshot) {
	c.t.Helper()
	c.send(eventMsg{event: domain.LayoutChanged{Snapshot: s}})
}

// change sends the server's layout again with something about it changed.
func (c *client) change(edit func(*domain.Snapshot)) {
	c.t.Helper()
	s := c.m.layout
	s.Windows = slices.Clone(s.Windows)
	edit(&s)
	c.show(s)
}

func (c *client) send(msg tea.Msg) {
	c.t.Helper()
	// Unless a test says otherwise, it is from the machine on the screen.
	switch from := msg.(type) {
	case eventMsg:
		from.from = cmp.Or(from.from, c.m.backend)
		msg = from
	case changedMsg:
		from.from = cmp.Or(from.from, c.m.backend)
		msg = from
	case placeTimeoutMsg:
		from.view = cmp.Or(from.view, c.m.view)
		msg = from
	}
	next, cmd := c.m.Update(msg)
	c.m = next.(Model)
	if cmd != nil {
		c.waiting = append(c.waiting, cmd)
	}
}

// settle runs the work Update handed back, as Bubble Tea would.
func (c *client) settle() {
	c.t.Helper()
	for len(c.waiting) > 0 {
		cmd := c.waiting[0]
		c.waiting = c.waiting[1:]
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			c.waiting = append(c.waiting, msg...)
		default:
			c.send(msg)
		}
	}
}

func (c *client) press(x, y int, mod tea.KeyMod) {
	c.t.Helper()
	c.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft, Mod: mod})
}

func (c *client) move(x, y int, mod tea.KeyMod) {
	c.t.Helper()
	c.send(tea.MouseMotionMsg{X: x, Y: y, Button: tea.MouseLeft, Mod: mod})
}

func (c *client) release(x, y int, mod tea.KeyMod) {
	c.t.Helper()
	c.send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft, Mod: mod})
}

func (c *client) key(k tea.Key) {
	c.t.Helper()
	c.send(tea.KeyPressMsg(k))
}

// Bubble Tea sends the size of the terminal beside what it reads there, so what
// was typed while floe started can come first. The server has no window yet then.
func TestWhatIsTypedBeforeTheSizeIsKnownWaitsForTheWindow(t *testing.T) {
	t.Parallel()
	b := &fakeBackend{states: map[domain.PaneID]domain.PaneState{}}
	c := &client{t: t, m: New(b, Options{Config: Config{Keymap: input.DefaultKeymap()}}), backend: b}
	c.key(tea.Key{Code: 'l', Text: "l"})
	c.send(tea.PasteMsg{Content: "s"})
	c.key(tea.Key{Code: tea.KeyEnter})
	if len(b.applied) != 0 {
		t.Errorf("sent %v before the size", b.applied)
	}

	c.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	c.send(tea.WindowSizeMsg{Width: 100, Height: 20})
	want := []domain.Command{
		domain.SetArea{Size: domain.Size{W: 100, H: 29}},
		domain.SendKey{Key: domain.Key{Code: 'l', Text: "l"}},
		domain.Paste{Text: "s"},
		domain.SendKey{Key: domain.Key{Code: domain.KeyEnter}},
		domain.SetArea{Size: domain.Size{W: 100, H: 19}},
	}
	if !reflect.DeepEqual(b.applied, want) {
		t.Errorf("sent %v, want %v", b.applied, want)
	}
}

func TestTargetAt(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	// The frame spans columns 10 to 49 and rows 5 to 16. Its buttons sit
	// at columns 42, 44 and 46 of the top row.
	tests := []struct {
		name  string
		x, y  int
		part  part
		edges []domain.Direction
	}{
		{"title", 20, 5, partTitle, nil},
		{"minimize", 42, 5, partMinimize, nil},
		{"maximize", 44, 5, partMaximize, nil},
		{"close", 46, 5, partClose, nil},
		{"space right of close", 47, 5, partClose, nil},
		{"top left corner", 10, 5, partEdge, []domain.Direction{domain.Left, domain.Up}},
		{"top right corner", 49, 5, partEdge, []domain.Direction{domain.Right, domain.Up}},
		{"right edge", 49, 10, partEdge, []domain.Direction{domain.Right}},
		{"bottom edge", 30, 16, partEdge, []domain.Direction{domain.Down}},
		{"bottom left corner", 10, 16, partEdge, []domain.Direction{domain.Left, domain.Down}},
		{"content", 30, 10, partContent, nil},
	}
	for _, tt := range tests {
		got, ok := c.m.targetAt(tt.x, tt.y)
		if !ok || got.part != tt.part || !reflect.DeepEqual(got.edges, tt.edges) {
			t.Errorf("%s: got part %d edges %v, want part %d edges %v", tt.name, got.part, got.edges, tt.part, tt.edges)
		}
	}
	if _, ok := c.m.targetAt(5, 5); ok {
		t.Error("a cell outside every window has no target")
	}
}

func TestTitleBarButtons(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		x    int
		want domain.Command
	}{
		{42, domain.MinimizeWindow{Session: 1, ID: 1}},
		{44, domain.ToggleMaximize{Session: 1, ID: 1}},
		{46, domain.CloseWindow{Session: 1, ID: 1}},
	} {
		c := newClient(t)
		c.press(tt.x, 5, 0)
		if !slices.Contains(c.backend.applied, tt.want) {
			t.Errorf("click at column %d sent %v, want %v", tt.x, c.backend.applied, tt.want)
		}
	}
}

func TestPlainTitleDragDoesNotMove(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.press(20, 5, 0)
	c.move(30, 8, 0)
	c.release(30, 8, 0)
	if got := sent[domain.PlaceWindow](c.backend); len(got) != 0 {
		t.Fatalf("a plain drag outside arrange mode moved the window: %v", got)
	}
	if got := sent[domain.FocusWindow](c.backend); len(got) != 1 {
		t.Fatalf("the click should focus the window once, sent %v", c.backend.applied)
	}
}

func TestCtrlTitleDragMovesAndSnaps(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.press(20, 5, tea.ModCtrl)
	c.move(20, 5, tea.ModCtrl) // motion within the pressed cell
	if got := sent[domain.PlaceWindow](c.backend); len(got) != 0 {
		t.Fatalf("motion on the pressed cell must not move anything: %v", got)
	}

	c.move(30, 8, tea.ModCtrl)
	want := domain.PlaceWindow{Session: 1, ID: 1, Frame: domain.Rect{X: 20, Y: 8, W: 40, H: 12}}
	if got := sent[domain.PlaceWindow](c.backend); len(got) != 1 || got[0] != want {
		t.Fatalf("got %v, want %v", got, want)
	}

	c.move(0, 14, tea.ModCtrl)
	c.release(0, 14, tea.ModCtrl)
	if got := sent[domain.SnapWindow](c.backend); len(got) != 1 || got[0] != (domain.SnapWindow{Session: 1, ID: 1, Zone: domain.ZoneLeft}) {
		t.Fatalf("dropping on the left edge should snap left, sent %v", got)
	}
	if c.m.gesture != nil {
		t.Fatal("the drag should end on release")
	}
}

func TestCtrlEdgeDragResizes(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.press(49, 16, tea.ModCtrl) // bottom right corner
	c.move(55, 20, tea.ModCtrl)
	c.release(55, 20, tea.ModCtrl)
	want := []domain.ResizeWindowEdge{
		{Session: 1, ID: 1, Edge: domain.Right, Position: 56},
		{Session: 1, ID: 1, Edge: domain.Down, Position: 21},
	}
	if got := sent[domain.ResizeWindowEdge](c.backend); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	if got := sent[domain.SnapWindow](c.backend); len(got) != 0 {
		t.Fatalf("a resize never snaps: %v", got)
	}
}

func TestABurstOfMessagesDrawsTheScreenOncePerFrame(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	now := time.Now().Add(time.Minute) // well after the last frame
	c.m.now = func() time.Time { return now }

	c.press(49, 16, tea.ModCtrl) // the bottom right corner
	snap := c.m.snap
	for i := 1; i <= 20; i++ {
		c.move(49+i, 16, tea.ModCtrl)
		snap.Windows[0].Frame.W = testWindow.W + i
		snap.Windows[0].Content = snap.Windows[0].Frame.Inset(1)
		c.show(snap)
	}
	if c.backend.grids != 1 {
		t.Fatalf("drew the screen %d times in one frame, want once", c.backend.grids)
	}

	// A frame later the screen catches up with the last of them.
	if !c.m.framePending {
		t.Fatal("no drawing is waiting for the next frame")
	}
	now = now.Add(c.m.frameInterval)
	c.send(frameMsg{})
	if c.backend.grids != 2 {
		t.Fatalf("drew the screen %d times, want once more when the frame came", c.backend.grids)
	}
	if want, _ := c.m.render(); c.m.View().Content != want {
		t.Fatal("the screen shown is not the latest layout")
	}
}

func TestFPSSetsHowOftenTheScreenIsDrawn(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		fps  int
		want time.Duration
	}{
		{0, time.Second / DefaultFPS},
		{30, time.Second / 30},
		{120, time.Second / 120},
	} {
		m := New(&fakeBackend{}, Options{Config: Config{Keymap: input.DefaultKeymap(), FPS: tc.fps}})
		if m.frameInterval != tc.want {
			t.Errorf("fps %d draws every %v, want %v", tc.fps, m.frameInterval, tc.want)
		}
	}
}

func TestProgramThatWantsTheMouseGetsTheDrag(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.backend.states[1] = domain.PaneState{Mouse: domain.MouseReportDrags}
	c.press(30, 10, 0)
	c.move(60, 10, 0) // out of the window, still captured
	c.release(60, 10, 0)
	got := sent[domain.SendMouse](c.backend)
	if len(got) != 3 {
		t.Fatalf("want press, move and release forwarded, got %v", got)
	}
	if e := got[1].Event; e.Action != domain.MouseMove || e.X != testWindow.Inset(1).W-1 {
		t.Fatalf("motion outside should be kept at the content's edge, got %+v", e)
	}
	if c.m.selection != nil {
		t.Fatal("a captured drag must not select text")
	}
}

func TestThemePickerPreviewsAndAClickCancels(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	original := c.m.theme
	c.m.runAction(input.ActionThemePicker)
	c.key(tea.Key{Code: tea.KeyDown})
	if c.m.theme.Name == original.Name {
		t.Fatal("moving in the picker should preview the next theme")
	}

	c.press(30, 10, 0)
	if c.m.overlay != nil || c.m.theme.Name != original.Name {
		t.Fatalf("a click should close the picker and restore %s, got overlay %v, theme %s", original.Name, c.m.overlay, c.m.theme.Name)
	}
	if len(c.backend.applied) != 0 {
		t.Fatalf("the click that closes the picker goes no further, sent %v", c.backend.applied)
	}
}

func TestThemePickerKeepsWithEnter(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.m.runAction(input.ActionThemePicker)
	c.key(tea.Key{Code: tea.KeyDown})
	previewed := c.m.theme
	c.key(tea.Key{Code: tea.KeyEnter})
	if c.m.overlay != nil || c.m.theme.Name != previewed.Name || !c.m.themeChosen {
		t.Fatalf("enter should keep %s, got %s", previewed.Name, c.m.theme.Name)
	}
	if previewed.Name == theme.Default {
		t.Fatal("the test should move off the default theme")
	}
}

func TestSwitcherClosesOnAClickThatGoesNoFurther(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.m.runAction(input.ActionSessionSwitcher)
	c.press(20, 5, 0)
	if c.m.overlay != nil {
		t.Fatal("a click should close the switcher")
	}
	if len(c.backend.applied) != 0 {
		t.Fatalf("the click that closes the switcher goes no further, sent %v", c.backend.applied)
	}
}

func TestPromptCoversTheStatusBarButNotTheWindows(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.m.runAction(input.ActionRenameSession)

	c.press(0, 29, 0) // where the session badge would be
	if _, ok := c.m.overlay.(*prompt); !ok {
		t.Fatalf("a click on the prompt should leave it open, overlay is %v", c.m.overlay)
	}
	if len(c.backend.applied) != 0 {
		t.Fatalf("the status bar under the prompt should not be clicked, sent %v", c.backend.applied)
	}

	c.press(30, 10, 0)
	if got := sent[domain.FocusWindow](c.backend); len(got) != 1 {
		t.Fatalf("windows can be clicked while the prompt is open, sent %v", c.backend.applied)
	}

	c.key(tea.Key{Code: 'u', Mod: tea.ModCtrl})
	c.key(tea.Key{Code: 'x', Text: "x"})
	c.key(tea.Key{Code: tea.KeyEnter})
	if got := sent[domain.RenameSession](c.backend); len(got) != 1 || got[0].Name != "x" {
		t.Fatalf("enter should rename to x, sent %v", c.backend.applied)
	}
	c.backend.answer(domain.Result{})
	c.settle()
	if c.m.overlay != nil {
		t.Fatal("the prompt should close once the rename goes through")
	}
}

func TestPromptDrawsOverTheStatusBarWithItsCursor(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.m.runAction(input.ActionRenameSession)
	_, cursor := c.m.render()
	if cursor == nil || cursor.Y != 29 {
		t.Fatalf("the cursor should be in the prompt on row 29, got %+v", cursor)
	}
}

func TestPromptStaysOpenWithTheReasonWhenRefused(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.m.runAction(input.ActionRenameSession)
	c.key(tea.Key{Code: 'u', Mod: tea.ModCtrl})
	c.key(tea.Key{Code: '1', Text: "1"})
	c.key(tea.Key{Code: tea.KeyEnter})
	if got := sent[domain.RenameSession](c.backend); len(got) != 1 || got[0].Name != "1" {
		t.Fatalf("enter should ask to rename to 1, sent %v", c.backend.applied)
	}

	c.backend.answer(domain.Result{Err: domain.ErrSessionExists})
	c.settle()
	p, ok := c.m.overlay.(*prompt)
	if !ok || p.err != domain.ErrSessionExists.Error() || string(p.text) != "1" {
		t.Fatalf("the prompt should stay open with the name and the reason, got %#v", c.m.overlay)
	}
	if c.m.notice != "" {
		t.Fatalf("the reason belongs in the prompt, not the status bar: %q", c.m.notice)
	}

	c.key(tea.Key{Code: 'x', Text: "x"})
	if p.err != "" {
		t.Fatal("typing should clear the reason")
	}
	c.key(tea.Key{Code: tea.KeyEnter})
	c.backend.answer(domain.Result{})
	c.settle()
	if c.m.overlay != nil {
		t.Fatal("the prompt should close once the rename goes through")
	}
}

func TestResultAfterThePromptClosedShowsInTheStatusBar(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.m.runAction(input.ActionRenameSession)
	c.key(tea.Key{Code: tea.KeyEnter})
	c.key(tea.Key{Code: tea.KeyEscape})
	c.backend.answer(domain.Result{Err: domain.ErrSessionExists})
	c.settle()
	if c.m.overlay != nil || c.m.notice != domain.ErrSessionExists.Error() {
		t.Fatalf("a late failure should show as a notice, got overlay %v, notice %q", c.m.overlay, c.m.notice)
	}
}
