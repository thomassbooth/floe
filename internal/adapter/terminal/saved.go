package terminal

import (
	"bytes"
	"encoding/gob"
	"errors"
	"fmt"
	"image/color"
	"time"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// savedVersion comes first in a saved pane. A newer floe reads what an older one
// wrote, never the other way round. Gob leaves out fields that one side does not
// know, so only a field whose absence would be misread, or one that has changed
// its meaning, needs a new version. Every version has a file in testdata.
const savedVersion = 1

// savedPane is all there is to a pane, but for its process and its terminal.
// Its types are its own, so that renaming a field elsewhere cannot change what
// is written.
type savedPane struct {
	W, H int
	// Main is the screen with the history, and Full the one for full-screen
	// programs. Its rows and cursor count only if InFull.
	Main, Full savedScreen
	InFull     bool
	// FullW and FullH are the size at which Full has a region while it is not
	// in use, or else 0. A window can have been resized since.
	FullW, FullH int
	// Wraps is set if the next character goes on the next row.
	Wraps bool
	// Tabs leaves out the first and the last column, where every tab ends anyway.
	Tabs     []int
	Modes    []savedMode
	Charsets [4]byte
	Shifted  int
	Shift    byte
	// These are nil unless a program has set them.
	Foreground, Background, CursorColor *savedColor
	// Looks are what cells and cursors look like. They name one by its index
	// plus one, and 0 is none.
	Looks   []savedLook
	History []savedLine
	Printed int
	Covered *savedCover
	// Unfinished is the end of the output if that is in the middle of a
	// sequence or a character, and Last is what CSI b would repeat.
	Unfinished []byte
	Last       rune
	// Unsent is input that has yet to be written to the terminal.
	Unsent []byte

	// PID is that of the pane's process, or 0 if it has yet to start.
	PID int
	// Ending is set if the pane was killed and its process may not be gone yet.
	Ending bool
	Name   string
	Args   []string
	// Boxed, Inner and Root are as in pane. They are missing from what a release without
	// sandboxes wrote.
	Boxed bool
	Inner int
	Root  string
	// Waiting is as in pane.
	Waiting    bool
	StartDir   string
	Title      string
	TitledBy   int
	Dir        string
	Token      string
	ResumePID  int
	ResumeArgv []string
	AgentDir   string
	// AtWork is the agent whose screen kept changing, or 0.
	AtWork     int
	Kind       string
	TypedInto  bool
	ReadsLines bool
	Lines      savedLineEditing
	Seq        uint64
}

type savedScreen struct {
	Rows          []savedLine
	Cursor, Saved savedCursor
	// Region is nil if the whole screen scrolls.
	Region *savedRegion
}

type savedCursor struct {
	X, Y, Look, Shape int
	Steady, Hidden    bool
}

// savedRegion is a scroll region, without the row and the column after it.
type savedRegion struct{ Left, Top, Right, Bottom int }

type savedMode struct {
	Number int
	// ANSI is set for a mode of CSI h rather than CSI ? h.
	ANSI, On bool
}

type savedCover struct {
	Rows    []savedLine
	Resized bool
}

type savedLineEditing struct {
	EnteredAt          time.Time
	Raw, Pastes, Taken bool
	Workers            []int
	Idle               uint64
	IdleSince          time.Time
}

// savedLook is comparable, to find one that is there already.
type savedLook struct {
	Fg, Bg, UnderlineColor savedColor
	Underline, Attrs       uint8
	URL, Params            string
}

// savedColor is a color of the palette, or with a kind of its own any other as
// 16 bits each of red, green, blue and alpha.
type savedColor struct {
	Kind  uint8
	Value uint64
}

const (
	noColor uint8 = iota
	basicColor
	indexedColor
	directColor
)

// savedLine is a row of cells.
type savedLine []savedRun

// savedRun is a stretch of cells that look the same. Without Cells, each rune of
// Text is one character of so many columns, and what is left of them are empty
// cells. Otherwise it is that many times a cell with all of Text.
type savedRun struct {
	Look, Width, Cells int
	Text               string
}

func (s *savedPane) encode() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte(savedVersion)
	if err := gob.NewEncoder(&b).Encode(s); err != nil {
		return nil, fmt.Errorf("write down a pane: %w", err)
	}
	return b.Bytes(), nil
}

func decodePane(state []byte) (*savedPane, error) {
	if len(state) == 0 {
		return nil, errors.New("a saved pane is empty")
	}
	if v := state[0]; v == 0 || v > savedVersion {
		return nil, fmt.Errorf("a saved pane is of version %d, and this floe reads up to %d", v, savedVersion)
	}
	s := new(savedPane)
	if err := gob.NewDecoder(bytes.NewReader(state[1:])).Decode(s); err != nil {
		return nil, fmt.Errorf("read a saved pane: %w", err)
	}
	if s.W < 1 || s.H < 1 {
		return nil, fmt.Errorf("a saved pane is %d by %d", s.W, s.H)
	}
	return s, nil
}

// lookBook collects looks. Neighbors mostly look the same, so it compares with
// the last before it searches.
type lookBook struct {
	looks     []savedLook
	index     map[savedLook]int
	lastStyle uv.Style
	lastLink  uv.Link
	last      int
}

func newLookBook() *lookBook { return &lookBook{index: map[savedLook]int{{}: 0}} }

func (b *lookBook) look(style uv.Style, link uv.Link) int {
	if style == b.lastStyle && link == b.lastLink {
		return b.last
	}
	look := savedLook{
		Fg: saveColor(style.Fg), Bg: saveColor(style.Bg), UnderlineColor: saveColor(style.UnderlineColor),
		Underline: uint8(style.Underline), Attrs: uint8(style.Attrs),
		URL: link.URL, Params: link.Params,
	}
	n, known := b.index[look]
	if !known {
		b.looks = append(b.looks, look)
		n = len(b.looks)
		b.index[look] = n
	}
	b.lastStyle, b.lastLink, b.last = style, link, n
	return n
}

func (b *lookBook) line(cells uv.Line) savedLine {
	var line savedLine
	text := make([]byte, 0, len(cells)) // that of the last run
	end := func() {
		if len(line) > 0 {
			line[len(line)-1].Text = string(text)
		}
	}
	for x := 0; x < len(cells); x++ {
		c := &cells[x]
		look := b.look(c.Style, c.Link)
		if oneCharacter(cells[x:]) {
			if n := len(line) - 1; n < 0 || line[n].Cells > 0 || line[n].Look != look || line[n].Width != c.Width {
				end()
				line, text = append(line, savedRun{Look: look, Width: c.Width}), text[:0]
			}
			text = append(text, c.Content...)
			x += c.Width - 1
			continue
		}
		if n := len(line) - 1; n < 0 || line[n].Cells == 0 || line[n].Look != look || line[n].Width != c.Width || string(text) != c.Content {
			end()
			line, text = append(line, savedRun{Look: look, Width: c.Width}), append(text[:0], c.Content...)
		}
		line[len(line)-1].Cells++
	}
	end()
	return line
}

// oneCharacter reports whether cells start with one rune and nothing but empty
// cells in the rest of its columns. Half of a wide character can be overwritten.
func oneCharacter(cells uv.Line) bool {
	c := &cells[0]
	if r, n := utf8.DecodeRuneInString(c.Content); n == 0 || n < len(c.Content) || r == utf8.RuneError && n == 1 {
		return false
	}
	if c.Width < 1 || c.Width > len(cells) {
		return false
	}
	for i := 1; i < c.Width; i++ {
		if cells[i] != (uv.Cell{}) {
			return false
		}
	}
	return true
}

// cells returns the cells of a line, in buf if they fit.
func (s *savedPane) cells(line savedLine, buf uv.Line) uv.Line {
	buf = buf[:0]
	for _, run := range line {
		style, link := s.look(run.Look)
		cell := uv.Cell{Content: run.Text, Width: run.Width, Style: style, Link: link}
		for range run.Cells {
			buf = append(buf, cell)
		}
		if run.Cells > 0 {
			continue
		}
		for i := 0; i < len(run.Text); {
			_, n := utf8.DecodeRuneInString(run.Text[i:])
			cell.Content = run.Text[i : i+n]
			buf = append(buf, cell)
			for range run.Width - 1 {
				buf = append(buf, uv.Cell{})
			}
			i += n
		}
	}
	return buf
}

func (s *savedPane) look(n int) (uv.Style, uv.Link) {
	if n < 1 || n > len(s.Looks) {
		return uv.Style{}, uv.Link{}
	}
	look := s.Looks[n-1]
	return uv.Style{
		Fg: look.Fg.color(), Bg: look.Bg.color(), UnderlineColor: look.UnderlineColor.color(),
		Underline: uv.Underline(look.Underline), Attrs: look.Attrs,
	}, uv.Link{URL: look.URL, Params: look.Params}
}

func saveColor(c color.Color) savedColor {
	switch c := c.(type) {
	case nil:
		return savedColor{}
	case ansi.BasicColor:
		return savedColor{basicColor, uint64(c)}
	case ansi.IndexedColor:
		return savedColor{indexedColor, uint64(c)}
	}
	r, g, b, a := c.RGBA()
	return savedColor{directColor, uint64(r)<<48 | uint64(g)<<32 | uint64(b)<<16 | uint64(a)}
}

func (c savedColor) color() color.Color {
	switch c.Kind {
	case basicColor:
		return ansi.BasicColor(c.Value)
	case indexedColor:
		return ansi.IndexedColor(c.Value)
	case directColor:
		return color.RGBA64{R: uint16(c.Value >> 48), G: uint16(c.Value >> 32), B: uint16(c.Value >> 16), A: uint16(c.Value)}
	}
	return nil
}
