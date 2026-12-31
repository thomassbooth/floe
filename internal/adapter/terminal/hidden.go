package terminal

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// hiddenState is what the emulator neither tells nor shows by any test, but has
// to be known to save a pane.
type hiddenState struct {
	// modes are those that were set or reset since the start or a full reset.
	modes map[ansi.Mode]bool
	// charsets are the final bytes of the sequences that chose G0 to G3, or 0,
	// and shifted is which of them is in use.
	charsets [4]byte
	shifted  int
	// fullScreen is the size of the screen for full-screen programs, which the
	// emulator resizes only while one runs. It keeps its scroll region for the
	// next one of the same size.
	fullScreen domain.Size
}

// followHidden keeps p.hidden, but for the modes, which come by callbacks.
func (p *pane) followHidden() {
	h := &p.hidden
	for set := range len(h.charsets) {
		for _, final := range []byte{'A', 'B', '0'} {
			p.emu.RegisterEscHandler(ansi.Command(0, byte('('+set), final), func() bool {
				h.charsets[set] = final
				return false
			})
		}
	}
	// Nothing but a reset shifts back to G0: the emulator knows neither SO nor SI.
	for set, final := range map[int]int{2: 'n', 3: 'o'} {
		p.emu.RegisterEscHandler(final, func() bool {
			h.shifted = set
			return false
		})
	}
	p.emu.RegisterCsiHandler(ansi.Command('?', 0, 'h'), func(params ansi.Params) bool {
		if switchesScreen(params) && !p.emu.IsAltScreen() {
			h.fullScreen = domain.Size{W: p.emu.Width(), H: p.emu.Height()}
		}
		return false
	})
	p.emu.RegisterEscHandler('c', func() bool {
		clear(h.modes)
		h.charsets, h.shifted = [4]byte{}, 0
		return false
	})
}
