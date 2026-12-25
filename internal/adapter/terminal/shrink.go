package terminal

import uv "github.com/charmbracelet/ultraviolet"

// keepNewest makes room for a screen of height rows by moving the oldest rows
// into the history, as a terminal does, when the cursor would otherwise be
// left below the new bottom. The emulator cuts rows off the bottom, which are
// the newest and hold the prompt. A full-screen program draws itself again,
// so its screen is left as it is.
//
// The rows are moved cell by cell and not by writing a scroll sequence, which
// would land in the middle of one the program has half sent.
func (p *pane) keepNewest(height int) {
	if p.emu.IsAltScreen() {
		return
	}
	w, h := p.emu.Width(), p.emu.Height()
	n := min(p.emu.CursorPosition().Y-height+1, h)
	if n <= 0 {
		return
	}
	if history := p.emu.Scrollback(); history != nil {
		line := make(uv.Line, w)
		for y := range n {
			clear(line)
			p.eachCell(y, func(x int, c *uv.Cell) { line[x] = *c })
			history.Push(line)
		}
	}
	for y := n; y < h; y++ {
		p.blank(y - n)
		p.eachCell(y, func(x int, c *uv.Cell) { p.emu.SetCell(x, y-n, c) })
	}
	for y := h - n; y < h; y++ {
		p.blank(y)
	}
}

// eachCell calls do for the cells of row y that hold something, a wide one
// once.
func (p *pane) eachCell(y int, do func(x int, c *uv.Cell)) {
	for x, w := 0, p.emu.Width(); x < w; {
		c := p.emu.CellAt(x, y)
		if c == nil {
			x++
			continue
		}
		if c.Width > 0 {
			do(x, c)
		}
		x += max(c.Width, 1)
	}
}

func (p *pane) blank(y int) {
	for x := range p.emu.Width() {
		p.emu.SetCell(x, y, nil)
	}
}
