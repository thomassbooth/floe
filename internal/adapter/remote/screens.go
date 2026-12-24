package remote

import (
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/protocol"
	"github.com/thomassbooth/floe/internal/queue"
	"github.com/thomassbooth/floe/internal/stage"
)

const (
	// maxUnseen bounds how far a client can fall behind.
	maxUnseen = 8
	// updateGap spaces out updates the client has yet to say Seen to. Without
	// any of those, a distant client would get one for each round trip.
	updateGap = time.Second / 60
)

// screens keeps one client's copies of the screens it asked for up to date.
// Only run touches it, so that sending over a slow link never holds up keys.
type screens struct {
	conn   *protocol.Conn
	client LocalClient
	// asked has the GridRequests and Seens to deal with.
	asked *queue.Unbounded[protocol.Message]
	views map[domain.PaneID]*view
}

// view is what the client has of a pane.
type view struct {
	scroll int
	grid   domain.Grid
	// changed is set while the pane has changed since.
	changed    bool
	sent, seen uint64
	sentAt     time.Time
}

func newScreens(conn *protocol.Conn, client LocalClient) *screens {
	return &screens{conn: conn, client: client, asked: queue.New[protocol.Message](), views: make(map[domain.PaneID]*view)}
}

// run returns once done is closed or the connection breaks.
func (s *screens) run(done <-chan struct{}) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-done:
			return
		case <-s.asked.Ready():
			for _, m := range s.asked.Drain() {
				if err := s.take(m); err != nil {
					return
				}
			}
		case <-s.client.Changed():
			for _, id := range s.client.TakeChanged() {
				if v := s.views[id]; v != nil {
					v.changed = true
				}
			}
		case <-timer.C:
		}
		wait, err := s.update(time.Now())
		if err != nil {
			return
		}
		timer.Stop()
		if wait > 0 {
			timer.Reset(wait)
		}
	}
}

func (s *screens) take(m protocol.Message) error {
	switch m := m.(type) {
	case protocol.GridRequest:
		return s.show(m)
	case protocol.Seen:
		if v := s.views[m.Pane]; v != nil {
			v.seen = max(v.seen, m.Seq) // it can be from before a GridRequest
		}
	}
	return nil
}

func (s *screens) show(m protocol.GridRequest) error {
	v := s.views[m.Pane]
	if v == nil {
		v = &view{}
		s.views[m.Pane] = v
	}
	g, ok := s.client.Grid(m.Pane, m.Scroll)
	state, _ := s.client.State(m.Pane)
	v.scroll, v.grid, v.changed = m.Scroll, g, false
	v.sent++
	v.seen = v.sent // someone waits for it
	if !ok {
		delete(s.views, m.Pane)
	}
	return s.conn.Send(protocol.GridReply{ID: m.ID, Pane: m.Pane, Scroll: m.Scroll, Seq: v.sent, Grid: g, State: state, OK: ok})
}

// update sends what is due, and returns how long until more is, or 0 if that
// takes a change or a Seen.
func (s *screens) update(now time.Time) (wait time.Duration, err error) {
	for id, v := range s.views {
		unseen := v.sent - v.seen
		if !v.changed || unseen >= maxUnseen {
			continue
		}
		if left := updateGap - now.Sub(v.sentAt); unseen > 0 && left > 0 {
			if wait == 0 || left < wait {
				wait = left
			}
			continue
		}
		g, ok := s.client.Grid(id, v.scroll)
		if !ok {
			delete(s.views, id)
			if err := s.conn.Send(protocol.ScreenUpdate{Pane: id, Gone: true}); err != nil {
				return 0, err
			}
			continue
		}
		state, _ := s.client.State(id)
		comparing := stage.Compare.Begin()
		patch := protocol.Diff(v.grid, g)
		comparing.End()
		v.grid, v.changed, v.sentAt = g, false, now
		v.sent++
		if err := s.conn.Send(protocol.ScreenUpdate{Pane: id, Seq: v.sent, Patch: patch, State: state}); err != nil {
			return 0, err
		}
	}
	return wait, nil
}
