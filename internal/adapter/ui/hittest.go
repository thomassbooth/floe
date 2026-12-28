package ui

import (
	"charm.land/lipgloss/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

type part int

const (
	partContent part = iota
	partTitle
	partEdge
	partMinimize
	partMaximize
	partClose
)

type target struct {
	window domain.WindowView
	part   part
	// edges is one edge, or two at a corner.
	edges []domain.Direction
}

const minButtonsWidth = 16

// titleButtons sit at the right of the focused window's top border as
// " − □ × ─╮". The others have none, to be clicked by accident or otherwise.
type titleButtons struct {
	minimize, maximize, close int
}

func buttons(w domain.WindowView) (titleButtons, bool) {
	f := w.Frame
	if !w.Focused || f.W < minButtonsWidth {
		return titleButtons{}, false
	}
	corner := f.Right() - 1
	return titleButtons{minimize: corner - 7, maximize: corner - 5, close: corner - 3}, true
}

// targetAt treats the top corners as edges to resize by and the rest of
// the top row as the title.
func (m Model) targetAt(x, y int) (target, bool) {
	w, ok := m.snap.WindowAt(x, y)
	if !ok {
		return target{}, false
	}
	f := w.Frame
	left, right := x == f.X, x == f.Right()-1
	top, bottom := y == f.Y, y == f.Bottom()-1

	if bottom && !top && !left && !right {
		if below, ok := m.titleBelow(w, x, y); ok {
			return target{window: below, part: partTitle}, true
		}
	}

	if top {
		if b, ok := buttons(w); ok {
			switch {
			case x >= b.close-1 && x <= b.close+1:
				return target{window: w, part: partClose}, true
			case x >= b.maximize-1 && x <= b.maximize:
				return target{window: w, part: partMaximize}, true
			case x >= b.minimize-1 && x <= b.minimize:
				return target{window: w, part: partMinimize}, true
			}
		}
	}

	var edges []domain.Direction
	if left {
		edges = append(edges, domain.Left)
	}
	if right {
		edges = append(edges, domain.Right)
	}
	if bottom {
		edges = append(edges, domain.Down)
	}
	if top && (left || right) {
		edges = append(edges, domain.Up)
	}
	switch {
	case len(edges) > 0:
		return target{window: w, part: partEdge, edges: edges}, true
	case top:
		return target{window: w, part: partTitle}, true
	}
	return target{window: w, part: partContent}, true
}

// titleBelow returns the window whose title shows at a cell of the bottom
// border of above, which the two share. The title is that window's to be
// clicked and dragged by; the line beside it still resizes the one above.
func (m Model) titleBelow(above domain.WindowView, x, y int) (domain.WindowView, bool) {
	for i := len(m.snap.Windows) - 1; i >= 0; i-- {
		w := m.snap.Windows[i]
		if !m.snap.Shows(w) || w.ID == above.ID || !w.Frame.Contains(x, y) {
			continue
		}
		if w.Frame.Y != y {
			return domain.WindowView{}, false
		}
		room, _, _ := titleRoom(w)
		start := w.Frame.X + titleInset
		return w, x >= start && x < start+lipgloss.Width(m.windowTitle(w, room))
	}
	return domain.WindowView{}, false
}
