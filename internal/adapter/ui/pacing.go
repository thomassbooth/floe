package ui

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// echoWait is how long a program gets to answer a key before the screen is
// looked at. Most answer sooner; one that does not waits for the next frame.
const echoWait = 3 * time.Millisecond

type (
	frameMsg struct{}
	echoMsg  struct{}
)

// pacing decides when to draw. Each draw takes one of the slots that come
// every frameInterval, so drawing early for a key only brings a slot forward
// and never draws more often than the fps setting allows.
type pacing struct {
	frameInterval time.Duration
	// nextFrame is the first slot not taken yet.
	nextFrame time.Time
	// stale is set while the screen shown is behind the model or a pane.
	stale bool
	// framePending and echoPending are set while their timer runs.
	framePending, echoPending bool
	// typed is set by a key sent to a program, until its echo has a timer.
	typed bool
	// typedInto is the focused window's screen as last drawn.
	typedInto *domain.Grid
	// after sends msg once d has passed.
	after func(d time.Duration, msg tea.Msg) tea.Cmd
}

func newPacing() pacing {
	return pacing{
		typedInto: new(domain.Grid),
		after: func(d time.Duration, msg tea.Msg) tea.Cmd {
			return tea.Tick(d, func(time.Time) tea.Msg { return msg })
		},
	}
}

// take uses up a slot. One taken a little late does not move those after it,
// or the time lost to each draw and timer would add up; one taken long after
// it was free starts them afresh, so there is nothing to catch up on.
func (p *pacing) take(now time.Time) {
	if now.Sub(p.nextFrame) > p.frameInterval/2 {
		p.nextFrame = now
	}
	p.nextFrame = p.nextFrame.Add(p.frameInterval)
}

// redraw draws now if a slot is free, or else once the next one is. After a
// key it looks again a moment later, as the program has yet to answer.
func (m *Model) redraw() tea.Cmd {
	m.stale = true
	if !m.typed {
		return m.drawOrWait()
	}
	m.typed = false
	if m.echoPending {
		return m.drawOrWait()
	}
	m.echoPending = true
	return tea.Batch(m.after(echoWait, echoMsg{}), m.drawOrWait())
}

func (m *Model) drawOrWait() tea.Cmd {
	if m.framePending {
		return nil
	}
	if wait := m.nextFrame.Sub(m.now()); wait > 0 {
		m.framePending = true
		return m.after(wait, frameMsg{})
	}
	return m.draw()
}

func (m *Model) frameDue() tea.Cmd {
	m.framePending = false
	if !m.stale {
		return nil // drawn early, for a key
	}
	return m.drawOrWait()
}

// echoDue shows what a key did without waiting for the next slot, if the
// window typed in has changed and no slot was brought forward just before.
func (m *Model) echoDue() tea.Cmd {
	m.echoPending = false
	if !m.stale {
		return nil
	}
	if early := m.nextFrame.Sub(m.now()); early > 0 && early <= m.frameInterval && m.anim == nil && m.echoed() {
		return m.draw()
	}
	return m.drawOrWait()
}

func (m *Model) handOver() tea.Cmd {
	if o, ok := m.overlay.(interface{ handOver() tea.Cmd }); ok {
		return o.handOver()
	}
	return nil
}

func (m *Model) echoed() bool {
	w, ok := m.snap.FocusedWindow()
	if !ok || w.Minimized {
		return false
	}
	g, ok := m.backend.Grid(w.Pane, m.topOf(w.Pane))
	last := m.typedInto
	return ok && (g.Cursor != last.Cursor || g.CursorVisible != last.CursorVisible || !slices.Equal(g.Cells, last.Cells))
}

func (m *Model) draw() tea.Cmd {
	m.take(m.now())
	m.stale = false
	var listen tea.Cmd
	if !m.listening {
		m.clampTops()
		m.fitCopyMode()
		m.listening = true
		listen = waitChanged(m.backend)
	}
	m.frame, m.cursor = m.render()
	return tea.Batch(listen, m.refreshSearch(), m.handOver())
}
