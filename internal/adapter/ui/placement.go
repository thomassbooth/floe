package ui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// placement is where the session sits on the screen. Everything in screen
// cells uses snap; a position sent back to the server goes through toServer.
type placement struct {
	// layout is the session as the server sent it, in the coordinates of
	// the area it was given, and snap the same moved right to column
	// sessionX.
	layout   domain.Snapshot
	snap     domain.Snapshot
	sessionX int
	// areaX is where the area last sent to the server starts. placing is
	// set while waiting for the server to lay windows out in it, and
	// placings counts those waits so a timeout knows if it is the latest.
	areaX    int
	placing  bool
	placings int
}

// moveArea starts the next area at column x. The session goes there with
// moveSession, unless it is there already.
func (p *placement) moveArea(x int) {
	p.areaX = x
	p.placing = x != p.sessionX
	if p.placing {
		p.placings++
	}
}

// moveSession puts the session where the area last sent starts.
func (p *placement) moveSession() {
	p.placing = false
	p.sessionX = p.areaX
	p.shiftLayout()
}

// shiftLayout brings snap up to date with layout.
func (p *placement) shiftLayout() {
	p.snap = shiftSnapshot(p.layout, p.sessionX)
}

// toServer takes a place on the screen to the server's coordinates, which
// start at the left of the session's area.
func (p placement) toServer(at domain.Point) domain.Point {
	return domain.Point{X: at.X - p.sessionX, Y: at.Y}
}

func shiftSnapshot(s domain.Snapshot, dx int) domain.Snapshot {
	if dx == 0 {
		return s
	}
	move := func(r domain.Rect) domain.Rect {
		if r.Empty() {
			return r // no place to move, such as no Restore
		}
		r.X += dx
		return r
	}
	s.Area = move(s.Area)
	s.Windows = slices.Clone(s.Windows)
	for i := range s.Windows {
		w := &s.Windows[i]
		w.Frame, w.Content, w.Restore = move(w.Frame), move(w.Content), move(w.Restore)
	}
	return s
}

// placeTimeout is how long to wait for the server's layout of a new area
// before moving the windows there anyway. The server misses it only when it
// lays the session out for another client used since.
const placeTimeout = 250 * time.Millisecond

type placeTimeoutMsg struct {
	view *view
	n    int
}

// placeSession puts the session's area right of the sidebar, or at the left
// edge, and tells the server when that moves it. The screen keeps its
// arrangement until the server's layout arrives (see placed): moving the
// old layout across would briefly show windows cut off by the edge.
func (m *Model) placeSession() (moved bool, wait tea.Cmd) {
	x := m.sidebarColumn()
	if x == m.areaX {
		return false, nil
	}
	m.moveArea(x)
	m.sendArea()
	if !m.placing {
		return true, nil
	}
	v, n := m.view, m.placings
	return true, tea.Tick(placeTimeout, func(time.Time) tea.Msg { return placeTimeoutMsg{view: v, n: n} })
}

// sidebarColumn is where the session goes: right of the sidebar if there is one.
func (m Model) sidebarColumn() int {
	if m.sidebarShown() {
		return sidebarSpace
	}
	return 0
}

func (m *Model) placed() {
	m.moveSession()
	// Animating windows from where they were would sweep them under the
	// sidebar.
	m.anim = nil
	m.dropStaleSelection()
	m.dropStaleCopyMode()
}

func (m *Model) placeTimedOut(msg placeTimeoutMsg) {
	if msg.view == m.view && m.placing && msg.n == m.placings {
		m.placed()
	}
}

func (m Model) areaSize() domain.Size {
	return domain.Size{W: max(m.width-m.areaX, 0), H: max(m.height-statusBarHeight, 0)}
}

func (m *Model) sendArea() {
	m.backend.Apply(domain.SetArea{Size: m.areaSize()})
}
