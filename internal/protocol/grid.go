package protocol

import (
	"encoding/binary"
	"errors"
	"fmt"

	"github.com/thomassbooth/floe/internal/domain"
)

// Screens are most of the traffic and gob spends many bytes per cell, so a
// GridReply is encoded by hand: a cell's style or link is written only when
// it differs from the cell before, and cells refer to links by number.

// Cell flags.
const (
	cellStyle = 1 << iota // a style follows
	cellBlank             // the content is a single space
	cellWidth             // the width is not 1 and follows
	cellLink              // a link number follows
)

// maxGridCells bounds a decoded grid, so a corrupt message cannot make the
// reader allocate without limit.
const maxGridCells = 1 << 22

func sizeFits(s domain.Size) bool {
	return s.W >= 0 && s.H >= 0 && s.W <= maxGridCells && s.H <= maxGridCells && s.W*s.H <= maxGridCells
}

// GobEncode writes the reply in the compact form.
func (r GridReply) GobEncode() ([]byte, error) {
	g := r.Grid
	if len(g.Cells) != g.Size.W*g.Size.H {
		return nil, fmt.Errorf("grid of %dx%d has %d cells", g.Size.W, g.Size.H, len(g.Cells))
	}
	b := make([]byte, 0, 64+len(g.Cells)*2)
	b = binary.AppendUvarint(b, r.ID)
	b = appendBool(b, r.OK)
	b = appendBool(b, g.CursorVisible)
	for _, n := range []int{g.Size.W, g.Size.H, g.Cursor.X, g.Cursor.Y, g.Top} {
		b = binary.AppendVarint(b, int64(n))
	}
	b = appendLinks(b, g.Links)
	b = appendCells(b, g.Cells)
	b = binary.AppendVarint(b, int64(r.Pane))
	b = binary.AppendVarint(b, int64(r.Top))
	b = binary.AppendUvarint(b, r.Seq)
	b = binary.AppendVarint(b, int64(r.State.Scrollback))
	b = binary.AppendVarint(b, int64(r.State.Dropped))
	b = appendBool(b, r.State.AltScreen)
	return binary.AppendVarint(b, int64(r.State.Mouse)), nil
}

// GobDecode reads a reply written by GobEncode.
func (r *GridReply) GobDecode(data []byte) error {
	d := decoder{b: data}
	r.ID = d.uvarint()
	r.OK = d.bool()
	g := domain.Grid{CursorVisible: d.bool()}
	g.Size.W, g.Size.H = d.int(), d.int()
	g.Cursor.X, g.Cursor.Y, g.Top = d.int(), d.int(), d.int()
	if d.err != nil {
		return d.err
	}
	if !sizeFits(g.Size) {
		return fmt.Errorf("bad grid size %dx%d", g.Size.W, g.Size.H)
	}
	g.Links = d.links()
	g.Cells = d.cells(g.Size.W*g.Size.H, len(g.Links))
	r.Pane, r.Top, r.Seq = domain.PaneID(d.int()), d.int(), d.uvarint()
	r.State = domain.PaneState{Scrollback: d.int(), Dropped: d.int(), AltScreen: d.bool(), Mouse: domain.MouseReport(d.int())}
	if d.err != nil {
		return d.err
	}
	if len(d.b) != 0 {
		return errors.New("grid has trailing bytes")
	}
	if len(g.Cells) == 0 {
		g.Cells = nil
	}
	r.Grid = g
	return nil
}

func appendCells(b []byte, cells []domain.Cell) []byte {
	var style domain.Style
	link := 0
	for i, c := range cells {
		var flags byte
		if i == 0 || c.Style != style {
			flags |= cellStyle
		}
		if c.Link != link {
			flags |= cellLink
		}
		if c.Content == " " {
			flags |= cellBlank
		}
		if c.Width != 1 {
			flags |= cellWidth
		}
		b = append(b, flags)
		if flags&cellWidth != 0 {
			b = binary.AppendVarint(b, int64(c.Width))
		}
		if flags&cellBlank == 0 {
			b = appendString(b, c.Content)
		}
		if flags&cellStyle != 0 {
			b = appendStyle(b, c.Style)
			style = c.Style
		}
		if flags&cellLink != 0 {
			b = binary.AppendUvarint(b, uint64(c.Link))
			link = c.Link
		}
	}
	return b
}

func appendLinks(b []byte, links []domain.Link) []byte {
	b = binary.AppendUvarint(b, uint64(len(links)))
	for _, l := range links {
		b = appendString(b, l.URL)
		b = appendString(b, l.ID)
	}
	return b
}

func appendBool(b []byte, v bool) []byte {
	if v {
		return append(b, 1)
	}
	return append(b, 0)
}

func appendString(b []byte, s string) []byte {
	b = binary.AppendUvarint(b, uint64(len(s)))
	return append(b, s...)
}

func appendStyle(b []byte, s domain.Style) []byte {
	for _, c := range []domain.Color{s.Fg, s.Bg, s.UnderlineColor} {
		b = append(b, byte(c.Kind))
		b = binary.AppendUvarint(b, uint64(c.Value))
	}
	return append(b, byte(s.Underline), byte(s.Attrs))
}

// decoder remembers the first error so callers can check once.
type decoder struct {
	b   []byte
	err error
}

var errShort = errors.New("grid is cut short")

func (d *decoder) byte() byte {
	if d.err != nil {
		return 0
	}
	if len(d.b) == 0 {
		d.err = errShort
		return 0
	}
	v := d.b[0]
	d.b = d.b[1:]
	return v
}

func (d *decoder) bool() bool { return d.byte() != 0 }

func (d *decoder) uvarint() uint64 {
	if d.err != nil {
		return 0
	}
	v, n := binary.Uvarint(d.b)
	if n <= 0 {
		d.err = errShort
		return 0
	}
	d.b = d.b[n:]
	return v
}

func (d *decoder) int() int {
	if d.err != nil {
		return 0
	}
	v, n := binary.Varint(d.b)
	if n <= 0 {
		d.err = errShort
		return 0
	}
	d.b = d.b[n:]
	return int(v)
}

func (d *decoder) string() string {
	n := d.uvarint()
	if d.err != nil {
		return ""
	}
	if n > uint64(len(d.b)) {
		d.err = errShort
		return ""
	}
	s := string(d.b[:n])
	d.b = d.b[n:]
	return s
}

func (d *decoder) style() domain.Style {
	var s domain.Style
	for _, c := range []*domain.Color{&s.Fg, &s.Bg, &s.UnderlineColor} {
		c.Kind = domain.ColorKind(d.byte())
		c.Value = uint32(d.uvarint())
	}
	s.Underline = domain.Underline(d.byte())
	s.Attrs = domain.Attr(d.byte())
	return s
}

func (d *decoder) links() []domain.Link {
	n := d.uvarint()
	// Each link takes at least two bytes, which bounds a corrupt count.
	if d.err == nil && n > uint64(len(d.b))/2 {
		d.err = fmt.Errorf("bad link count %d", n)
	}
	if d.err != nil || n == 0 {
		return nil
	}
	links := make([]domain.Link, n)
	for i := range links {
		links[i] = domain.Link{URL: d.string(), ID: d.string()}
	}
	return links
}

// cells reads n cells, which refer to that many links.
func (d *decoder) cells(n, links int) []domain.Cell {
	// Each cell takes at least a byte, which bounds a corrupt count.
	if d.err == nil && (n < 0 || n > len(d.b)) {
		d.err = errShort
	}
	if d.err != nil {
		return nil
	}
	cells := make([]domain.Cell, n)
	var style domain.Style
	link := 0
	for i := range cells {
		c := &cells[i]
		flags := d.byte()
		c.Width = 1
		if flags&cellWidth != 0 {
			c.Width = d.int()
		}
		if flags&cellBlank != 0 {
			c.Content = " "
		} else {
			c.Content = d.string()
		}
		if flags&cellStyle != 0 {
			style = d.style()
		}
		c.Style = style
		if flags&cellLink != 0 {
			n := d.uvarint()
			if n > uint64(links) {
				d.err = fmt.Errorf("bad link number %d of %d", n, links)
			}
			link = int(n)
		}
		c.Link = link
		if d.err != nil {
			return nil
		}
	}
	return cells
}
