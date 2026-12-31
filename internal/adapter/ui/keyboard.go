package ui

import (
	"bytes"
	"os"
	"regexp"

	"github.com/charmbracelet/x/ansi"
)

// Keyboard reads what the terminal sends, for the program that shows a Model.
//
// In kitty's keyboard protocol a key can be CSI 59:46:44;4u: the key, what shift
// makes of it and the key at that place on a US keyboard. Bubble Tea takes the third
// for the second, which would make alt with a dot, on a French keyboard, alt with a
// comma. Floe has no use for the third, so Keyboard leaves it out.
type Keyboard struct {
	*os.File
	layouts layoutFilter
}

// NewKeyboard returns a Keyboard that reads from a terminal.
func NewKeyboard(terminal *os.File) *Keyboard { return &Keyboard{File: terminal} }

// Read implements io.Reader.
func (k *Keyboard) Read(p []byte) (int, error) {
	n, err := k.File.Read(p)
	return len(k.layouts.filter(p[:n])), err
}

// keyOfThreeCodes has the third code as its group.
var keyOfThreeCodes = regexp.MustCompile(`^\x1b\[\d+:\d*(:\d+)(?:;[\d:]*)*u`)

// layoutFilter takes only a key that came whole in one read for one. What is cut could
// as well be escape and then typed text, of which nothing may be lost.
type layoutFilter struct {
	// pasting lasts as long as what comes is pasted text, which stays as it is.
	pasting bool
	// ending is how much of the mark that ends a paste has come. A long paste comes in
	// several reads, which can cut the mark.
	ending int
}

// filter leaves the result at the start of p.
func (f *layoutFilter) filter(p []byte) []byte {
	kept := p[:0]
	for len(p) > 0 {
		n := 1
		switch {
		case f.pasting:
			f.paste(p[0])
		case p[0] != ansi.ESC:
		case bytes.HasPrefix(p, []byte(ansi.BracketedPasteStart)):
			f.pasting, n = true, len(ansi.BracketedPasteStart)
		default:
			if at := keyOfThreeCodes.FindSubmatchIndex(p); at != nil {
				kept = append(kept, p[:at[2]]...)
				p, n = p[at[3]:], at[1]-at[3]
			}
		}
		kept, p = append(kept, p[:n]...), p[n:]
	}
	return kept
}

func (f *layoutFilter) paste(b byte) {
	if b != ansi.BracketedPasteEnd[f.ending] {
		f.ending = 0
	}
	if b == ansi.BracketedPasteEnd[f.ending] {
		f.ending++
	}
	if f.ending == len(ansi.BracketedPasteEnd) {
		f.pasting, f.ending = false, 0
	}
}
