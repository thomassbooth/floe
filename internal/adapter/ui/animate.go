package ui

import (
	"math"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

const animDuration = 150 * time.Millisecond

// animNudge is the most an edge may move without animating: small steps,
// like a keyboard resize, read better as a jump.
const animNudge = 2

// spinnerStep is slow enough that agents at work cost few redraws.
const spinnerStep = 120 * time.Millisecond

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// spinnerAt depends on the time alone, so all spinners turn together.
func spinnerAt(now time.Time) string {
	return spinnerFrames[now.UnixNano()/int64(spinnerStep)%int64(len(spinnerFrames))]
}

func nextSpin(now time.Time) time.Time {
	return time.Unix(0, (now.UnixNano()/int64(spinnerStep)+1)*int64(spinnerStep))
}

// spins reports whether the agent or one of its subagents has a spinner.
func spins(a domain.Agent) bool {
	return agentRank(a) == rankWorking ||
		slices.ContainsFunc(a.Tasks, func(t domain.Task) bool { return t.State == domain.AgentWorking })
}

type animTickMsg struct{ at time.Time }

// animation moves only frames: programs get their new size at once.
type animation struct {
	start time.Time
	now   time.Time
	from  map[domain.WindowID]domain.Rect
}

func (a *animation) frameOf(id domain.WindowID, target domain.Rect) domain.Rect {
	from, ok := a.from[id]
	if !ok {
		return target
	}
	return lerpRect(from, target, easeOut(a.progress()))
}

func (a *animation) progress() float64 {
	return min(max(float64(a.now.Sub(a.start))/float64(animDuration), 0), 1)
}

func (a *animation) done() bool { return a.progress() >= 1 }

func easeOut(p float64) float64 { return 1 - math.Pow(1-p, 3) }

// lerpRect moves the edges rather than the position and size, so an edge
// that stays put does not wobble from rounding.
func lerpRect(a, b domain.Rect, p float64) domain.Rect {
	lerp := func(x, y int) int { return int(math.Round(float64(x) + float64(y-x)*p)) }
	left, top := lerp(a.X, b.X), lerp(a.Y, b.Y)
	right, bottom := lerp(a.Right(), b.Right()), lerp(a.Bottom(), b.Bottom())
	return domain.Rect{X: left, Y: top, W: right - left, H: bottom - top}
}

// seedFrame is where a new window starts, so it grows into place.
func seedFrame(r domain.Rect) domain.Rect {
	w, h := r.W/2, r.H/2
	return domain.Rect{X: r.X + (r.W-w)/2, Y: r.Y + (r.H-h)/2, W: w, H: h}
}

func farApart(a, b domain.Rect) bool {
	d := func(x, y int) bool { return x-y > animNudge || y-x > animNudge }
	return d(a.X, b.X) || d(a.Y, b.Y) || d(a.Right(), b.Right()) || d(a.Bottom(), b.Bottom())
}

// setLayout animates only real layout changes. Windows follow the mouse
// while dragged, and jump when the terminal or the session changes.
func (m *Model) setLayout(next domain.Snapshot) tea.Cmd {
	m.layout = next
	// The first or last agent brings or takes the sidebar; the screen keeps
	// its arrangement until the server has laid the windows out again.
	_, wait := m.placeSession()
	if m.placing && next.Area.Size() == m.areaSize() {
		m.placed()
		return wait
	}
	return tea.Batch(wait, m.showLayout())
}

func (m *Model) showLayout() tea.Cmd {
	prev := m.snap
	m.shiftLayout()
	next := m.snap
	_, dragging := m.windowDrag()
	if !m.animate || dragging || len(prev.Windows) == 0 ||
		prev.Session != next.Session || prev.Area != next.Area {
		m.anim = nil
		return nil
	}

	// A change that only redraws or nudges leaves a running animation
	// alone: restarting it would hold windows back each time a busy program
	// updates its title. Minimized windows are left out, so one coming back
	// grows into place like a new window.
	targets := make(map[domain.WindowID]domain.Rect, len(prev.Windows))
	for _, w := range prev.Windows {
		if !w.Minimized {
			targets[w.ID] = w.Frame
		}
	}
	moved := false
	for _, w := range next.Windows {
		if w.Minimized {
			continue
		}
		if t, ok := targets[w.ID]; !ok || farApart(t, w.Frame) {
			moved = true
			break
		}
	}
	if !moved {
		return nil
	}

	// Start from where windows are drawn now, partway along if an animation
	// is running.
	from := make(map[domain.WindowID]domain.Rect, len(next.Windows))
	for _, w := range prev.Windows {
		if !w.Minimized {
			from[w.ID] = m.drawnFrame(w)
		}
	}
	for _, w := range next.Windows {
		if _, ok := from[w.ID]; !ok {
			from[w.ID] = seedFrame(w.Frame)
		}
	}
	now := time.Now()
	running := m.anim != nil
	m.anim = &animation{start: now, now: now, from: from}
	if running {
		return nil // its ticks carry on
	}
	return m.animTick()
}

func (m *Model) animTick() tea.Cmd {
	return tea.Tick(m.frameInterval, func(t time.Time) tea.Msg { return animTickMsg{at: t} })
}

func (m *Model) stepAnimation(t time.Time) tea.Cmd {
	if m.anim == nil {
		return nil
	}
	m.anim.now = t
	if m.anim.done() {
		m.anim = nil
		return nil
	}
	return m.animTick()
}

func (m Model) drawnFrame(w domain.WindowView) domain.Rect {
	if m.anim == nil {
		return w.Frame
	}
	return m.anim.frameOf(w.ID, w.Frame)
}

func (m Model) drawnView(w domain.WindowView) domain.WindowView {
	if m.anim == nil {
		return w
	}
	w.Frame = m.drawnFrame(w)
	w.Content = w.Frame.Inset(domain.FrameInset)
	return w
}
