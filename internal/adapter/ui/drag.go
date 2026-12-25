package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

type drag struct {
	of windowRef
	// move is set when dragging by the title bar; otherwise edges are.
	move   bool
	offset domain.Point // mouse position within the frame while moving
	size   domain.Size  // frame size while moving
	edges  []domain.Direction
	// start is where the button went down. The drag begins only once the
	// mouse leaves that cell: some terminals report motion on the same cell
	// during a plain click, which must not move or snap anything.
	start domain.Point
	moved bool
	zone  domain.Zone
}

// moveDrag keeps the window's size, except that a window filling the
// whole screen, which could not move otherwise, comes away at its
// pre-maximize size or half the screen. The grab point keeps its place
// along the title.
func (m Model) moveDrag(w domain.WindowView, p domain.Point) *drag {
	f := w.Frame
	size := f.Size()
	if area := m.snap.Area; f == area {
		size = domain.Size{W: area.W / 2, H: area.H / 2}
		if !w.Restore.Empty() {
			size = w.Restore.Size()
		}
	}
	offset := domain.Point{X: p.X - f.X, Y: p.Y - f.Y}
	if size != f.Size() {
		offset.X = min(max(offset.X*size.W/max(f.W, 1), 1), max(size.W-2, 1))
	}
	return &drag{of: m.refTo(w), move: true, offset: offset, size: size, start: p}
}

func (m Model) resizeDrag(w domain.WindowView, edges []domain.Direction, p domain.Point) *drag {
	return &drag{of: m.refTo(w), edges: edges, start: p}
}

// motion sends absolute commands, so a fast drag that skips cells still
// lands exactly under the mouse.
func (d *drag) motion(m *Model, mouse tea.Mouse) {
	p := cellUnder(mouse)
	if !d.moved && p == d.start {
		return
	}
	d.moved = true
	if d.move {
		d.zone = domain.ZoneAt(p, m.snap.Area)
		at := m.toServer(domain.Point{X: p.X - d.offset.X, Y: p.Y - d.offset.Y})
		m.backend.Apply(domain.PlaceWindow{Session: d.of.session, ID: d.of.id, Frame: domain.Rect{
			X: at.X,
			Y: at.Y,
			W: d.size.W,
			H: d.size.H,
		}})
		return
	}
	at := m.toServer(p)
	for _, edge := range d.edges {
		pos := at.X
		switch edge {
		case domain.Right:
			pos = at.X + 1
		case domain.Up:
			pos = at.Y
		case domain.Down:
			pos = at.Y + 1
		}
		m.backend.Apply(domain.ResizeWindowEdge{Session: d.of.session, ID: d.of.id, Edge: edge, Position: pos})
	}
}

// release snaps a window dropped at the edge of the area.
func (d *drag) release(m *Model, mouse tea.Mouse) tea.Cmd {
	if !d.move || !d.moved {
		return nil
	}
	if zone := domain.ZoneAt(cellUnder(mouse), m.snap.Area); zone != domain.ZoneNone {
		m.backend.Apply(domain.SnapWindow{Session: d.of.session, ID: d.of.id, Zone: zone})
	}
	return nil
}

func (d *drag) cancel() bool { return false }

func (d *drag) window() (windowRef, bool) { return d.of, true }
