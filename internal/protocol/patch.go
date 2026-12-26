package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"
	"slices"

	"github.com/thomassbooth/floe/internal/domain"
)

// Patch turns one screen into the next.
type Patch struct {
	Size          domain.Size
	Top           int
	Cursor        domain.Point
	CursorVisible bool
	// Whole is set if Spans has every cell, whatever the screen was before.
	// Links is only sent then, as cells refer to them by number.
	Whole bool
	Links []domain.Link
	// Up is how many rows the screen moved up before Spans changed it.
	Up    int
	Spans []Span
}

// Span is a run of new cells within a row, counted from the screen's top left.
type Span struct {
	At    int
	Cells []domain.Cell
}

// Diff returns the patch from old to next.
func Diff(old, next domain.Grid) Patch {
	p := Patch{Size: next.Size, Top: next.Top, Cursor: next.Cursor, CursorVisible: next.CursorVisible}
	if old.Size != next.Size || len(old.Cells) != len(next.Cells) || !slices.Equal(old.Links, next.Links) {
		p.Whole, p.Links = true, next.Links
		p.Spans = []Span{{Cells: next.Cells}}
		return p
	}
	p.Up = movedUp(old, next)
	w := next.Size.W
	for y := range next.Size.H {
		row := next.Cells[y*w : (y+1)*w]
		was := rowAfter(old, y, p.Up)
		first := 0
		for first < w && row[first] == was(first) {
			first++
		}
		if first == w {
			continue
		}
		last := w - 1
		for row[last] == was(last) {
			last--
		}
		p.Spans = append(p.Spans, Span{At: y*w + first, Cells: row[first : last+1]})
	}
	return p
}

// movedUp returns how many rows up most of the screen went, as when a program
// prints lines at the bottom: every row differs then, but few are new.
func movedUp(old, next domain.Grid) int {
	w, h := next.Size.W, next.Size.H
	same := func(up int) (rows int) {
		for y := range h - up {
			if slices.Equal(next.Cells[y*w:(y+1)*w], old.Cells[(y+up)*w:(y+up+1)*w]) {
				rows++
			}
		}
		return rows
	}
	best, most := 0, same(0)
	for up := 1; up < h && most < h-up; up++ {
		if n := same(up); n > most {
			best, most = up, n
		}
	}
	return best
}

var blank = domain.Cell{Content: " ", Width: 1}

// rowAfter returns the cells of row y once g moved up. Rows that come in at
// the bottom are blank.
func rowAfter(g domain.Grid, y, up int) func(x int) domain.Cell {
	if y+up >= g.Size.H {
		return func(int) domain.Cell { return blank }
	}
	row := g.Cells[(y+up)*g.Size.W:]
	return func(x int) domain.Cell { return row[x] }
}

// Apply returns the screen that p makes of old, which it leaves as it was.
func (p Patch) Apply(old domain.Grid) (domain.Grid, error) {
	n := p.Size.W * p.Size.H
	g := domain.Grid{Size: p.Size, Top: p.Top, Cursor: p.Cursor, CursorVisible: p.CursorVisible, Links: old.Links}
	if n > 0 {
		g.Cells = make([]domain.Cell, n)
	}
	if p.Whole {
		g.Links = p.Links
	} else {
		if old.Size != p.Size || p.Up < 0 || p.Up > p.Size.H {
			return domain.Grid{}, fmt.Errorf("a patch for %dx%d, moved up %d, does not fit a screen of %dx%d", p.Size.W, p.Size.H, p.Up, old.Size.W, old.Size.H)
		}
		kept := copy(g.Cells, old.Cells[p.Up*p.Size.W:])
		for i := kept; i < n; i++ {
			g.Cells[i] = blank
		}
	}
	for _, s := range p.Spans {
		if s.At < 0 || s.At > n || len(s.Cells) > n-s.At {
			return domain.Grid{}, fmt.Errorf("%d cells at %d do not fit a screen of %dx%d", len(s.Cells), s.At, p.Size.W, p.Size.H)
		}
		for _, c := range s.Cells {
			if c.Link > len(g.Links) {
				return domain.Grid{}, fmt.Errorf("bad link number %d of %d", c.Link, len(g.Links))
			}
		}
		copy(g.Cells[s.At:], s.Cells)
	}
	return g, nil
}

// GobEncode writes the patch in the compact form of a GridReply.
func (p Patch) GobEncode() ([]byte, error) {
	var b []byte
	for _, n := range []int{p.Size.W, p.Size.H, p.Top, p.Cursor.X, p.Cursor.Y, p.Up} {
		b = binary.AppendVarint(b, int64(n))
	}
	b = appendBool(b, p.CursorVisible)
	b = appendBool(b, p.Whole)
	b = appendLinks(b, p.Links)
	b = binary.AppendUvarint(b, uint64(len(p.Spans)))
	for _, s := range p.Spans {
		b = binary.AppendUvarint(b, uint64(s.At))
		b = binary.AppendUvarint(b, uint64(len(s.Cells)))
		b = appendCells(b, s.Cells)
	}
	return b, nil
}

// GobDecode reads a patch written by GobEncode. Apply checks that it fits.
func (p *Patch) GobDecode(data []byte) error {
	d := decoder{b: data}
	*p = Patch{}
	for _, n := range []*int{&p.Size.W, &p.Size.H, &p.Top, &p.Cursor.X, &p.Cursor.Y, &p.Up} {
		*n = d.int()
	}
	p.CursorVisible, p.Whole = d.bool(), d.bool()
	p.Links = d.links()
	if d.err == nil && !sizeFits(p.Size) {
		return fmt.Errorf("bad screen size %dx%d", p.Size.W, p.Size.H)
	}
	for range d.uvarint() {
		s := Span{At: int(d.uvarint())}
		// Links not sent again are still there to refer to: Apply checks.
		s.Cells = d.cells(int(d.uvarint()), maxGridCells)
		if d.err != nil {
			break
		}
		p.Spans = append(p.Spans, s)
	}
	if d.err != nil {
		return d.err
	}
	if len(d.b) != 0 {
		return errors.New("patch has trailing bytes")
	}
	return nil
}
