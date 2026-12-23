package service

import (
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// layoutService keeps each pane's screen size matching its window's space.
type layoutService struct {
	host PaneHost
	now  func() time.Time
	// outdate tells clients that a pane's screen changed, as a resize does
	// even if the program prints nothing.
	outdate func(domain.PaneID)
	// sizes is the size each pane was last told about.
	sizes   map[domain.PaneID]domain.Size
	resized map[domain.PaneID]time.Time
}

// redrawQuiet is how long after a resize a pane's output is taken as its
// program redrawing to fit, rather than as activity.
const redrawQuiet = 500 * time.Millisecond

func newLayoutService(host PaneHost, now func() time.Time, outdate func(domain.PaneID)) *layoutService {
	return &layoutService{
		host:    host,
		now:     now,
		outdate: outdate,
		sizes:   make(map[domain.PaneID]domain.Size),
		resized: make(map[domain.PaneID]time.Time),
	}
}

func (l *layoutService) redrawing(id domain.PaneID) bool {
	at, ok := l.resized[id]
	return ok && l.now().Sub(at) < redrawQuiet
}

func (l *layoutService) setArea(sess *domain.Session, size domain.Size) bool {
	area := domain.Rect{W: size.W, H: size.H}
	if sess.Area() == area {
		return false
	}
	sess.SetArea(area)
	return true
}

func (l *layoutService) contentSize(sess *domain.Session, id domain.WindowID) domain.Size {
	for _, w := range sess.Snapshot().Windows {
		if w.ID == id {
			return w.Content.Size()
		}
	}
	return domain.Size{}
}

func (l *layoutService) track(id domain.PaneID, size domain.Size) {
	l.sizes[id] = size
}

func (l *layoutService) forget(id domain.PaneID) {
	delete(l.sizes, id)
	delete(l.resized, id)
}

func (l *layoutService) sync(sess *domain.Session) domain.Snapshot {
	snap := sess.Snapshot()
	for _, w := range snap.Windows {
		size := w.Content.Size()
		if l.sizes[w.Pane] != size {
			l.sizes[w.Pane] = size
			l.resized[w.Pane] = l.now()
			l.host.Resize(w.Pane, size)
			l.outdate(w.Pane)
		}
	}
	return snap
}
