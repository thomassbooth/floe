package ui

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/input"
)

// propTiles splits area into windows that share the borders between them, as splits do.
func propTiles(r *rand.Rand, area domain.Rect, splits int) []domain.Rect {
	tiles := []domain.Rect{area}
	for range splits {
		i := r.IntN(len(tiles))
		f := tiles[i]
		a, b := f, f
		if r.IntN(2) == 0 {
			if f.W < 24 {
				continue
			}
			a.W = 10 + r.IntN(f.W-20)
			b.X, b.W = a.Right()-1, f.W-a.W+1
		} else {
			if f.H < 9 {
				continue
			}
			a.H = 4 + r.IntN(f.H-7)
			b.Y, b.H = a.Bottom()-1, f.H-a.H+1
		}
		tiles[i] = a
		tiles = append(tiles, b)
	}
	return tiles
}

// propWindows shows tiles, with at times a free or a pinned window over them. The
// order is as the server has it: pinned ones last, and the focused one last of the rest.
func propWindows(t *testing.T, r *rand.Rand, free int) *client {
	t.Helper()
	c := openClient(t, Config{Keymap: input.DefaultKeymap()}, 40+r.IntN(100), 10+r.IntN(40))
	area := domain.Rect{W: c.m.width, H: c.m.height - 1}
	frames := propTiles(r, area, r.IntN(7))
	for range r.IntN(free + 1) {
		w, h := 10+r.IntN(area.W-10), 4+r.IntN(area.H-4)
		frames = append(frames, domain.Rect{X: r.IntN(area.W - w + 1), Y: r.IntN(area.H - h + 1), W: w, H: h})
	}
	var ws []domain.WindowView
	for i, f := range frames {
		id := domain.WindowID(i + 1)
		w := domain.WindowView{
			ID: id, Pane: domain.PaneID(id), Title: "sh", Frame: f, Content: f.Inset(domain.FrameInset),
			Pinned:  r.IntN(5) == 0,
			Sandbox: domain.SandboxMark(r.IntN(4)),
		}
		// No name has the signs of the buttons or of a border in it.
		if r.IntN(2) == 0 {
			w.Name = propName(r, 20)
		}
		if r.IntN(4) == 0 {
			w.Agent = propAgent(r)
		}
		ws = append(ws, w)
	}
	r.Shuffle(len(ws), func(i, j int) { ws[i], ws[j] = ws[j], ws[i] })
	focused := r.IntN(len(ws))
	ws[focused].Focused = true
	layer := func(w domain.WindowView) int { return 2*btoi(w.Pinned) + btoi(w.Focused) }
	slices.SortStableFunc(ws, func(a, b domain.WindowView) int { return layer(a) - layer(b) })
	s := domain.Snapshot{Session: 1, Name: "work", Area: area, Windows: ws}
	for _, w := range ws {
		if w.Focused {
			s.Focused = w.ID
		}
	}
	c.show(s)
	return c
}

// A click on the sign of a button does what the button says, and one on a title is
// on the window that it names.
func TestPropertyAClickOnAFrameIsOnWhatIsDrawnThere(t *testing.T) {
	t.Parallel()
	fails, n := propFails{t: t}, 0
	over := func(ws []domain.WindowView, x, y int) int {
		return len(slices.DeleteFunc(slices.Clone(ws), func(w domain.WindowView) bool { return !w.Frame.Contains(x, y) }))
	}
	for seed := range uint64(150) {
		r := rand.New(rand.NewPCG(seed, 9))
		c := propWindows(t, r, 3)
		scr := c.screen()
		n++
		focused, _ := c.m.snap.FocusedWindow()
		for y := range c.m.statusBarRow() {
			for x := range c.m.width {
				want, ok := map[string]part{minimizeButton: partMinimize, "□": partMaximize, "×": partClose}[scr.CellAt(x, y).Content]
				if !ok {
					continue
				}
				got, _ := c.m.targetAt(x, y)
				if top, _ := c.m.snap.WindowAt(x, y); top.ID != focused.ID {
					continue // TestFoundTheButtonsUnderAPinnedWindowDoNothing
				}
				if got.part != want || got.window.ID != focused.ID {
					fails.add("seed %d: %q at %d, %d of window %d is part %d of window %d:\n%s", seed, scr.CellAt(x, y).Content, x, y, focused.ID, got.part, got.window.ID, propScreen(c))
				}
			}
		}
		for _, w := range c.m.snap.Windows {
			title := ansi.Strip(c.m.windowTitle(w, titleRoom(w)))
			x := w.Frame.X + titleInset
			width := ansi.StringWidth(title)
			whole := title != "" && strings.HasPrefix(ansi.Cut(row(scr, w.Frame.Y), x, x+width), title)
			for at := x; whole && at < x+width; at++ {
				// Of two titles on one place, only the one on top is there.
				if top, _ := c.m.snap.WindowAt(at, w.Frame.Y); top.ID != w.ID && top.Frame.Y == w.Frame.Y {
					break
				}
				if top, _ := c.m.snap.WindowAt(at, w.Frame.Y); top.ID != w.ID && (at == top.Frame.X || at == top.Frame.Right()-1) {
					continue // TestFoundATitleOverACornerIsNotAllItsWindows
				}
				if above := slices.IndexFunc(c.m.snap.Windows, func(o domain.WindowView) bool { return o.ID == w.ID }) + 1; over(c.m.snap.Windows[above:], at, w.Frame.Y) > 1 {
					continue // the same: of those with a border there, only the top one is asked
				}
				if got, _ := c.m.targetAt(at, w.Frame.Y); got.part != partTitle || got.window.ID != w.ID {
					fails.add("seed %d: %d, %d in the title %q of window %d is part %d of window %d:\n%s", seed, at, w.Frame.Y, title, w.ID, got.part, got.window.ID, propScreen(c))
					break
				}
			}
		}
	}
	fails.done(n)
}

func propScreen(c *client) string { return c.text() }

var propArms = map[string]uint8{
	"─": armLeft | armRight, "│": armUp | armDown,
	"╭": armDown | armRight, "╮": armDown | armLeft, "╰": armUp | armRight, "╯": armUp | armLeft,
	"├": armUp | armDown | armRight, "┤": armUp | armDown | armLeft,
	"┬": armLeft | armRight | armDown, "┴": armLeft | armRight | armUp,
	"┼": armUp | armDown | armLeft | armRight,
}

// In a layout of windows that only share borders, every line goes on where it leads:
// a border cell reaches just those cells beside it that reach back, or that a title
// is written on.
func TestPropertySharedBordersJoinWithoutGaps(t *testing.T) {
	t.Parallel()
	fails, n := propFails{t: t}, 0
	for seed := range uint64(150) {
		r := rand.New(rand.NewPCG(seed, 10))
		c := propWindows(t, r, 0)
		scr := c.screen()
		n++
		arms := func(x, y int) (uint8, bool) {
			if x < 0 || y < 0 || x >= c.m.width || y >= c.m.statusBarRow() {
				return 0, true
			}
			a, ok := propArms[scr.CellAt(x, y).Content]
			return a, ok
		}
		for y := range c.m.statusBarRow() {
			for x := range c.m.width {
				own, ok := arms(x, y)
				if !ok {
					continue
				}
				for _, side := range []struct {
					dx, dy    int
					out, back uint8
				}{{-1, 0, armLeft, armRight}, {1, 0, armRight, armLeft}, {0, -1, armUp, armDown}, {0, 1, armDown, armUp}} {
					beside, line := arms(x+side.dx, y+side.dy)
					if line && (own&side.out != 0) != (beside&side.back != 0) {
						fails.add("seed %d: %q at %d, %d does not meet the cell beside it at %+d, %+d:\n%s", seed, scr.CellAt(x, y).Content, x, y, side.dx, side.dy, propScreen(c))
					}
				}
			}
		}
	}
	fails.done(n)
}
