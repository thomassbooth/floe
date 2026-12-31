package terminal

import (
	"strings"
	"unicode/utf8"

	"charm.land/cvt"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/parser"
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
	// cut is set where a piece has to end. It is one flag for every reason, as
	// it is looked at after each byte.
	cut bool
	// unfinished is the sequence or character that the output has ended in the
	// middle of, and given how much of that the emulator has. It is kept from the
	// emulator until the rest comes, except for strings such as titles, which can
	// be long and change nothing before they end.
	unfinished []byte
	given      int
	// shift is SS2 or SS3 if that was the last thing in the output, or 0. It
	// picks the character set of the next character alone.
	shift byte
}

const (
	// maxString is as much of a string as the emulator keeps too.
	maxString = 4 << 20
	// maxHeld is more than any sequence takes. What is longer is output that
	// had a sequence begin by mistake.
	maxHeld = 4 << 10
)

func newRepeater(emu *cvt.Emulator) *repeater {
	r := &repeater{emu: emu, parser: ansi.NewParser()}
	// The contents of strings such as titles are not needed here.
	r.parser.SetDataSize(1)
	forget := func() { r.last = 0 }
	r.parser.SetHandler(ansi.Handler{
		Print: func(c rune) {
			r.shift = 0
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
				r.cut = true
				return
			}
			r.cut = cmd == leaveModes && switchesScreen(params)
			forget()
		},
		Execute: func(c byte) {
			forget()
			if c == ansi.SS2 || c == ansi.SS3 {
				r.shift = c
			}
		},
		HandleEsc: func(cmd ansi.Cmd) {
			forget()
			if cmd == 'c' {
				r.shift = 0
			}
		},
		HandleOsc: func(int, []byte) { forget() },
		HandleDcs: func(ansi.Cmd, ansi.Params, []byte) { forget() },
		HandleApc: func([]byte) { forget() },
		HandlePm:  func([]byte) { forget() },
		HandleSos: func([]byte) { forget() },
	})
	emu.RegisterCsiHandler('b', func(ansi.Params) bool { return true })
	return r
}

var leaveModes = ansi.Cmd(ansi.Command('?', 0, 'l'))

// pieceSize is small, since each byte can be a line feed, which moves every
// line of the screen. A piece goes on to the end of a sequence, but only up to
// longPiece.
const (
	pieceSize = 16
	longPiece = 256
)

// write writes a short piece of output and returns the rest, so that the caller
// can let go of the pane's lock in between. The piece ends early after a repeat,
// and where a full-screen program gives its screen back, so that the caller can
// put the one behind it right before more is printed there.
//
// A piece ends before an ASCII character, since the emulator ends a cluster
// such as an emoji of several characters where a write ends.
func (r *repeater) write(output []byte) []byte {
	// whole is how much of the output is before what is unfinished, or -1 while
	// that began before the output did.
	whole := -1
	if len(r.unfinished) == 0 {
		whole = 0
	}
	state := r.parser.State()
	for i, b := range output {
		if i >= pieceSize && b < utf8.RuneSelf && (whole == i || i >= longPiece) {
			r.pass(output[:i], whole)
			return output[i:]
		}
		if state == parser.GroundState && b >= ' ' && b < ansi.DEL {
			// This is what the parser would do, for what most output is.
			r.last, r.shift, whole = rune(b), 0, i+1
			continue
		}
		r.parser.Advance(b)
		before := state
		if state = r.parser.State(); state != parser.GroundState {
			if b == ansi.ESC && state == parser.EscapeState || b >= utf8.RuneSelf && state != before && executes(before) {
				whole = i // it ends what came before, finished or not
			}
			continue
		}
		whole = i + 1
		if r.cut {
			r.cut = false
			r.pass(output[:i+1], i+1)
			if r.count > 0 {
				_, _ = r.emu.WriteString(strings.Repeat(string(r.last), r.count))
				r.count, r.last = 0, 0
			}
			return output[i+1:]
		}
	}
	r.pass(output, whole)
	return nil
}

// pass gives the emulator a piece of output, less what it is not to have yet.
func (r *repeater) pass(output []byte, whole int) {
	if whole == len(output) && len(r.unfinished) == 0 {
		_, _ = r.emu.Write(output)
		return
	}
	switch {
	case whole >= 0:
		r.give()
		_, _ = r.emu.Write(output[:whole])
		if cap(r.unfinished) > maxHeld {
			r.unfinished = nil // it was a long string
		}
		r.unfinished, r.given = append(r.unfinished[:0], output[whole:]...), 0
	case r.inString():
		r.give()
		_, _ = r.emu.Write(output)
		r.unfinished = append(r.unfinished, output[:min(len(output), maxString-len(r.unfinished))]...)
		r.given = len(r.unfinished)
	default:
		r.unfinished = append(r.unfinished, output...)
	}
	// An escape does nothing yet but end a string before it.
	if r.inString() || r.parser.State() == parser.EscapeState && len(r.unfinished) == 1 {
		r.give()
	}
	if len(r.unfinished)-r.given > maxHeld {
		r.give()
		r.unfinished, r.given = r.unfinished[:0], 0
	}
}

// give has the emulator catch up with the output.
func (r *repeater) give() {
	if r.given < len(r.unfinished) {
		_, _ = r.emu.Write(r.unfinished[r.given:])
		r.given = len(r.unfinished)
	}
}

// executes reports whether control characters are carried out in the middle of
// a sequence that is in this state.
func executes(state parser.State) bool {
	switch state {
	case parser.EscapeState, parser.EscapeIntermediateState, parser.CsiEntryState, parser.CsiParamState, parser.CsiIntermediateState:
		return true
	}
	return false
}

func (r *repeater) inString() bool {
	switch r.parser.State() {
	case parser.OscStringState, parser.DcsStringState, parser.SosStringState, parser.PmStringState, parser.ApcStringState:
		return true
	}
	return false
}
