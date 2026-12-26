package terminal

import uv "github.com/charmbracelet/ultraviolet"

// countLines keeps p.printed. The emulator's history has no such count, and
// its length says nothing once it is full or has been cleared. A sink gets each
// line in place of the history, so this one steps aside to hand it on.
func (p *pane) countLines() {
	history := p.emu.Scrollback()
	var count func(uv.Line)
	count = func(line uv.Line) {
		p.printed++
		history.SetSink(nil)
		history.Push(line)
		history.SetSink(count)
	}
	history.SetSink(count)
}
