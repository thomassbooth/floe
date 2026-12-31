package ui

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// dragBackend carries out commands in a real session. Its layouts reach the client only
// when a test sends them.
type dragBackend struct {
	*fakeBackend
	session *domain.Session
}

func (b *dragBackend) Apply(c domain.Command) {
	b.fakeBackend.Apply(c)
	switch c.(type) {
	case domain.PlaceWindow, domain.ResizeWindowEdge, domain.SnapWindow, domain.FocusWindow, domain.ToggleMaximize:
		_, _ = b.session.Apply(c)
	}
}

type dragger struct {
	*client
	b *dragBackend
}

// newDragger shows up to 4 windows that were placed, snapped, tidied or maximized at
// random. The same seed gives the same ones.
func newDragger(t *testing.T, seed uint64) *dragger {
	t.Helper()
	r := rand.New(rand.NewPCG(seed, 5))
	s := domain.NewSession(1, "work")
	w, h := 20+r.IntN(100), 8+r.IntN(40)
	s.SetArea(domain.Rect{W: w, H: h})
	for i := range 1 + r.IntN(4) {
		id := domain.WindowID(i + 1)
		var err error
		if i == 0 || r.IntN(2) == 0 {
			_, err = s.OpenAt("sh", domain.PaneID(id), domain.Rect{X: r.IntN(w), Y: r.IntN(h), W: 12 + r.IntN(w), H: 3 + r.IntN(h)})
		} else {
			_, err = s.OpenWindow("sh", 0, domain.Direction(r.IntN(4)), domain.PaneID(id))
		}
		if err != nil {
			t.Fatal(err)
		}
		switch r.IntN(6) {
		case 0:
			s.Snap(id, domain.Zone(1+r.IntN(6)))
		case 1:
			s.ToggleMaximize(id)
		case 2:
			s.Tidy()
		}
	}
	c := newClient(t)
	b := &dragBackend{fakeBackend: c.backend, session: s}
	c.m.backend, c.m.link = b, b
	c.send(tea.WindowSizeMsg{Width: w, Height: h + 1})
	d := &dragger{client: c, b: b}
	d.answered()
	return d
}

func (d *dragger) answered() { d.show(d.b.session.Snapshot()) }

func (d *dragger) frames() map[domain.WindowID]domain.Rect {
	out := map[domain.WindowID]domain.Rect{}
	for _, w := range d.b.session.Snapshot().Windows {
		out[w.ID] = w.Frame
	}
	return out
}

// grab presses at a random place that a window is moved or resized by.
func (d *dragger) grab(r *rand.Rand) (at domain.Point, of target, ok bool) {
	area := d.m.snap.Area
	for range 200 {
		at = domain.Point{X: r.IntN(area.W), Y: r.IntN(area.H)}
		if of, ok = d.m.targetAt(at.X, at.Y); ok && (of.part == partTitle || of.part == partEdge) {
			d.press(at.X, at.Y, tea.ModCtrl)
			return at, of, true
		}
	}
	return at, of, false
}

// A drag ends where the mouse does, however it got there and however late the server's
// layouts come, and only the window dragged is changed.
func TestPropertyADragEndsUnderTheMouse(t *testing.T) {
	t.Parallel()
	for seed := range uint64(400) {
		var ends [2]map[domain.WindowID]domain.Rect
		for way := range ends {
			d := newDragger(t, seed)
			r := rand.New(rand.NewPCG(seed, 6))
			area := d.m.snap.Area
			from, of, ok := d.grab(r)
			if !ok {
				break
			}
			before := d.frames()
			to := domain.Point{X: r.IntN(area.W), Y: r.IntN(area.H + 1)}
			if to == from {
				break
			}
			if way == 1 { // by a long way round
				for range 1 + r.IntN(12) {
					d.move(r.IntN(area.W), r.IntN(area.H+1), tea.ModCtrl)
					if r.IntN(2) == 0 {
						d.answered()
					}
				}
			}
			d.move(to.X, to.Y, tea.ModCtrl)
			zone := domain.ZoneNone
			if g, ok := d.m.windowDrag(); ok {
				zone = g.zone
			}
			d.release(to.X, to.Y, tea.ModCtrl)
			ends[way] = d.frames()

			got, was := ends[way][of.window.ID], before[of.window.ID]
			what := fmt.Sprintf("seed %d, way %d: window %d at %v in %v, part %d %v dragged from %v to %v, is at %v", seed, way, of.window.ID, was, area, of.part, of.edges, from, to, got)
			for id, f := range ends[way] {
				if id != of.window.ID && f != before[id] {
					t.Errorf("%s, and window %d went from %v to %v", what, id, before[id], f)
				}
			}
			if zone != domain.ZoneNone && of.part == partTitle {
				if want := zone.Rect(area); got != want && want.W >= domain.MinWindow.W && want.H >= domain.MinWindow.H {
					t.Errorf("%s, where %v was outlined", what, want)
				}
				continue
			}
			if of.part == partTitle {
				inside := got.X > 0 && got.Y > 0 && got.Right() < area.Right() && got.Bottom() < area.Bottom()
				if inside && (got.Y != to.Y || to.X <= got.X || to.X >= got.Right()-1) {
					t.Errorf("%s, not by its title", what)
				}
				if was != area && inside && to.X-got.X != from.X-was.X {
					t.Errorf("%s, and slipped along its title", what)
				}
				if was != area && got.Size() != was.Size() {
					t.Errorf("%s, of another size", what)
				}
				continue
			}
			for _, edge := range []domain.Direction{domain.Left, domain.Right, domain.Up, domain.Down} {
				had, has, mouse, other := was.X, got.X, to.X, got.W > domain.MinWindow.W
				switch edge {
				case domain.Right:
					had, has = was.Right()-1, got.Right()-1
				case domain.Up:
					had, has, mouse, other = was.Y, got.Y, to.Y, got.H > domain.MinWindow.H
				case domain.Down:
					had, has, mouse, other = was.Bottom()-1, got.Bottom()-1, to.Y, got.H > domain.MinWindow.H
				}
				if !slices.Contains(of.edges, edge) {
					if had != has {
						t.Errorf("%s, and its %v edge moved", what, edge)
					}
				} else if other && has != mouse && mouse < area.H {
					t.Errorf("%s, and its %v edge is not under the mouse", what, edge)
				}
			}
		}
		if fmt.Sprint(ends[0]) != fmt.Sprint(ends[1]) && ends[1] != nil {
			t.Errorf("seed %d: straight there gives %v, and by a long way %v", seed, ends[0], ends[1])
		}
		if t.Failed() {
			return
		}
	}
}

// Dragging an edge away and back leaves every window where it was.
func TestPropertyAnEdgeDraggedBackIsBack(t *testing.T) {
	t.Parallel()
	for seed := range uint64(300) {
		d := newDragger(t, seed)
		r := rand.New(rand.NewPCG(seed, 7))
		from, of, ok := d.grab(r)
		if !ok || of.part != partEdge {
			continue
		}
		before := d.frames()
		for range 1 + r.IntN(6) {
			d.move(r.IntN(d.m.width), r.IntN(d.m.height), tea.ModCtrl)
			if r.IntN(2) == 0 {
				d.answered()
			}
		}
		d.move(from.X, from.Y, tea.ModCtrl)
		d.release(from.X, from.Y, tea.ModCtrl)
		if got := d.frames(); fmt.Sprint(got) != fmt.Sprint(before) {
			t.Fatalf("seed %d: %v of window %d dragged away and back to %v: %v became %v", seed, of.edges, of.window.ID, from, before, got)
		}
	}
}

// A program that heard of a press hears of the release, whatever else happens to the
// mouse, and gets no release of what it was not told of.
func TestPropertyAProgramHearsOfEachRelease(t *testing.T) {
	t.Parallel()
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 8))
		c := newClient(t)
		c.backend.states[1] = domain.PaneState{Mouse: domain.MouseReportDrags}
		// One button at a time: see TestFoundTheSecondButtonStaysDown.
		var held tea.MouseButton
		for range 12 {
			x, y := r.IntN(100), r.IntN(29)
			switch {
			case held == 0:
				held = []tea.MouseButton{tea.MouseLeft, tea.MouseMiddle, tea.MouseRight}[r.IntN(3)]
				c.send(tea.MouseClickMsg{X: x, Y: y, Button: held})
			case r.IntN(2) == 0:
				c.send(tea.MouseMotionMsg{X: x, Y: y, Button: held})
			default:
				c.send(tea.MouseReleaseMsg{X: x, Y: y, Button: held})
				held = 0
			}
		}
		if held != 0 {
			c.send(tea.MouseReleaseMsg{Button: held})
		}
		if down := heldDown(c.backend); len(down) > 0 {
			t.Fatalf("seed %d: the program thinks that %v are down", seed, down)
		}
	}
}

// heldDown are the buttons that a program was told are down, or up without having
// been down, by what it heard of them last.
func heldDown(b *fakeBackend) []domain.MouseButton {
	var down []domain.MouseButton
	for _, m := range sent[domain.SendMouse](b) {
		i := slices.Index(down, m.Event.Button)
		switch {
		case m.Event.Action == domain.MousePress:
			down = append(down, m.Event.Button)
		case m.Event.Action == domain.MouseRelease && i >= 0:
			down = slices.Delete(down, i, i+1)
		case m.Event.Action == domain.MouseRelease:
			down = append(down, m.Event.Button)
		}
	}
	return down
}
