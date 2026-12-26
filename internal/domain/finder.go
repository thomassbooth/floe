package domain

import (
	"bytes"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Finder finds some text in rows of cells. The server searches a history with
// it and the client what is on the screen, so the two agree on what matches.
// Case is ignored unless the text has a capital.
type Finder struct {
	query []byte
	fold  bool
	// text is that of the row last looked at, and cells for each byte of it the
	// first and last cell of the character it is from.
	text  []byte
	cells [][2]int
	found [][2]int
}

// NewFinder returns a Finder of query, which finds nothing if that is empty.
func NewFinder(query string) *Finder {
	f := &Finder{fold: !strings.ContainsFunc(query, unicode.IsUpper)}
	if f.fold {
		query = strings.Map(unicode.ToLower, query)
	}
	f.query = []byte(query)
	return f
}

// In returns the first and last cell of each match in a row of so many cells.
// The blanks at the end of a row are no text. The result is only good until the
// next call.
func (f *Finder) In(width int, cell func(x int) (content string, width int)) [][2]int {
	f.found = f.found[:0]
	if len(f.query) == 0 {
		return nil
	}
	f.read(width, cell)
	for from := 0; ; {
		i := bytes.Index(f.text[from:], f.query)
		if i < 0 {
			return f.found
		}
		first, last := from+i, from+i+len(f.query)-1
		f.found = append(f.found, [2]int{f.cells[first][0], f.cells[last][1]})
		from = last + 1
	}
}

func (f *Finder) read(width int, cell func(x int) (string, int)) {
	f.text, f.cells = f.text[:0], f.cells[:0]
	end := 0
	for x := range width {
		content, w := cell(x)
		switch {
		case w == 0: // the right half of a wide character
			continue
		case content == "" || content == " ":
			f.text = append(f.text, ' ')
		case f.fold:
			for _, char := range content {
				f.text = utf8.AppendRune(f.text, unicode.ToLower(char))
			}
			end = len(f.text)
		default:
			f.text = append(f.text, content...)
			end = len(f.text)
		}
		for len(f.cells) < len(f.text) {
			f.cells = append(f.cells, [2]int{x, x + w - 1})
		}
	}
	f.text = f.text[:end]
}
