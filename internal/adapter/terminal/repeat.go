package terminal

import (
	"strings"
	"unicode/utf8"

	"charm.land/cvt"
	"github.com/charmbracelet/x/ansi"
)

// repeater writes a program's output to an emulator and carries out CSI b,
// which repeats the character before it, in the emulator's place: the library
// repeats the last ASCII character instead, and as often as it is asked to.
//
// As in tmux, only a character printed just before the sequence is repeated.
type repeater struct {
	emu    *cvt.Emulator
	parser *ansi.Parser
	// last is 0 unless the last thing in the output was a character.
	last  rune
	count int
}

func newRepeater(emu *cvt.Emulator) *repeater {
	r := &repeater{emu: emu, parser: ansi.NewParser()}
	// The contents of strings such as titles are not needed here.
	r.parser.SetDataSize(1)
	forget := func() { r.last = 0 }
	r.parser.SetHandler(ansi.Handler{
		Print: func(c rune) {
			// A combining mark belongs to the character before it.
			if c < 0x300 || ansi.StringWidth(string(c)) > 0 {
				r.last = c
			}
		},
		HandleCsi: func(cmd ansi.Cmd, params ansi.Params) {
			if cmd == 'b' && r.last != 0 {
				n, _, _ := params.Param(0, 1)
				// More than a screenful only costs time.
				r.count = min(max(n, 1), emu.Width()*emu.Height())
				return
			}
			forget()
		},
		Execute:   func(byte) { forget() },
		HandleEsc: func(ansi.Cmd) { forget() },
		HandleOsc: func(int, []byte) { forget() },
		HandleDcs: func(ansi.Cmd, ansi.Params, []byte) { forget() },
		HandleApc: func([]byte) { forget() },
		HandlePm:  func([]byte) { forget() },
		HandleSos: func([]byte) { forget() },
	})
	emu.RegisterCsiHandler('b', func(ansi.Params) bool { return true })
	return r
}

// pieceSize is small, since each byte can be a line feed, which moves every
// line of the screen.
const pieceSize = 16

// write writes a short piece of output, or up to and including its first
// repeat, and returns the rest, so that the caller can let go of the pane's
// lock in between.
//
// A piece ends before an ASCII character, since the emulator ends a cluster
// such as an emoji of several characters where a write ends.
func (r *repeater) write(output []byte) []byte {
	for i, b := range output {
		if i >= pieceSize && b < utf8.RuneSelf {
			_, _ = r.emu.Write(output[:i])
			return output[i:]
		}
		r.parser.Advance(b)
		if r.count > 0 {
			_, _ = r.emu.Write(output[:i+1])
			_, _ = r.emu.WriteString(strings.Repeat(string(r.last), r.count))
			r.count, r.last = 0, 0
			return output[i+1:]
		}
	}
	_, _ = r.emu.Write(output)
	return nil
}
