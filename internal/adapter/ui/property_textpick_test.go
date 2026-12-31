package ui

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/theme"
)

// pickSign is a character and how many cells it takes, which the tests say
// themselves rather than ask the code.
type pickSign struct {
	text  string
	width int
}

func (s pickSign) String() string { return s.text }

// pickSigns are a letter, one with a combining mark, two that words end at, a
// wide letter, an emoji of several characters and the two blanks.
var pickSigns = []pickSign{
	{"a", 1}, {"e\u0301", 1}, {",", 1}, {"(", 1}, {"世", 2}, {"👩\u200d👩\u200d👧", 2}, {" ", 1}, {"\u3000", 2},
}

// placedSign is a character of a row and the cells it is in.
type placedSign struct {
	pickSign
	row, from, to int
}

func pickGrid(width int, rows ...[]pickSign) (domain.Grid, []placedSign) {
	g := domain.Grid{Size: domain.Size{W: width, H: len(rows)}, Cells: slices.Repeat([]domain.Cell{{Content: " ", Width: 1}}, width*len(rows))}
	var placed []placedSign
	for y, row := range rows {
		x := 0
		for _, s := range row {
			if x+s.width > width {
				break
			}
			g.Cells[y*width+x] = domain.Cell{Content: s.text, Width: s.width}
			if s.width == 2 {
				g.Cells[y*width+x+1] = domain.Cell{}
			}
			placed = append(placed, placedSign{s, y, x, x + s.width - 1})
			x += s.width
		}
	}
	return g, placed
}

func pickRow(r *rand.Rand, width int) []pickSign {
	var row []pickSign
	for used := r.IntN(3) * width / 4; used < width; {
		s := pickSigns[r.IntN(len(pickSigns))]
		row = append(row, s)
		used += s.width
	}
	return row
}

// everyRow calls do with every row of up to n characters.
func everyRow(n int, do func(row []pickSign)) {
	var more func(row []pickSign)
	more = func(row []pickSign) {
		do(row)
		if len(row) < n {
			for _, s := range pickSigns {
				more(append(slices.Clone(row), s))
			}
		}
	}
	more(nil)
}

// What is copied is the characters that the selection touches, each whole and
// once, and what is highlighted is the same.
func TestPropertyWhatIsHighlightedIsCopied(t *testing.T) {
	t.Parallel()
	const width = 7
	m := Model{theme: theme.MustLookup(theme.Default)}
	r := rand.New(rand.NewPCG(1, 1))
	failed := 0
	for range 60 {
		g, placed := pickGrid(width, pickRow(r, width), pickRow(r, width), pickRow(r, width))
		for from := range width * 3 {
			for to := range width * 3 {
				s := sel(from%width, from/width, to%width, to/width)
				lo, hi := min(from, to), max(from, to)
				rows := make([]string, 3)
				var want []string
				for _, c := range placed {
					if c.row*width+c.to < lo || c.row*width+c.from > hi {
						continue
					}
					rows[c.row] += c.text
				}
				for y := lo / width; y <= hi/width; y++ {
					want = append(want, strings.TrimRight(rows[y], " "))
				}
				// Blanks past the last character of a row do not matter, and none
				// come before one.
				got := selectedText(g, s)

				scr := uv.NewScreenBuffer(width+2, 3)
				area := domain.Rect{X: 1, W: width, H: 3}
				drawGrid(scr, area, g, nil, false)
				m.highlight(scr, area, s)
				shown := make([]string, 3)
				for y := range 3 {
					for x := range width + 2 {
						if c := scr.CellAt(x, y); c.Style.Bg != nil && c.Width > 0 {
							shown[y] += c.Content
						}
					}
				}
				var lit []string
				for y := lo / width; y <= hi/width; y++ {
					lit = append(lit, strings.TrimRight(shown[y], " "))
				}
				if w := strings.Join(want, "\n"); got != w || strings.Join(lit, "\n") != w {
					if failed++; failed < 4 {
						t.Errorf("cells %d to %d of %q: copied %q, highlighted %q, want %q", from, to, placed, got, lit, w)
					}
				}
			}
		}
	}
	if failed > 0 {
		t.Errorf("%d failed", failed)
	}
}

// A double click takes a word whole: whichever of its cells is clicked, and no
// more than it.
func TestPropertyADoubleClickTakesTheWholeWord(t *testing.T) {
	t.Parallel()
	const width = 9
	everyRow(4, func(row []pickSign) {
		g, placed := pickGrid(width, row)
		for i, c := range placed {
			from, to := i, i
			if pickKind(c.text) == wordCell {
				for from > 0 && pickKind(placed[from-1].text) == wordCell {
					from--
				}
				for to < len(placed)-1 && pickKind(placed[to+1].text) == wordCell {
					to++
				}
			}
			want := ""
			for _, c := range placed[from : to+1] {
				want += c.text
			}
			for x := c.from; x <= c.to; x++ {
				a, b := wordAt(g, x, 0)
				if got := selectedText(g, sel(a, 0, b, 0)); got != strings.TrimRight(want, " ") {
					t.Errorf("a double click on cell %d of %q takes %q, want %q", x, row, got, want)
				}
			}
		}
		end := 0
		for _, c := range placed {
			if c.text != " " {
				end = c.from
			}
		}
		if got := lineEnd(g, 0); got != end {
			t.Errorf("%q ends at %d, want %d", row, got, end)
		}
	})
}

func pickKind(text string) cellKind {
	switch text {
	case " ", "\u3000":
		return blankCell
	case ",", "(":
		return markCell
	}
	return wordCell
}

// linesBackend has lines of its own, of which the newest are the screen.
type linesBackend struct {
	*fakeBackend
	lines  domain.Grid
	height int
}

func (b *linesBackend) State(domain.PaneID) (domain.PaneState, bool) {
	return domain.PaneState{Scrollback: b.lines.Size.H - b.height}, true
}

func (b *linesBackend) Grid(_ domain.PaneID, top int) (domain.Grid, bool) {
	g := b.lines
	g.Top = min(max(top, 0), g.Size.H-b.height)
	g.Cells = g.Cells[g.Top*g.Size.W:][:b.height*g.Size.W]
	g.Size.H, g.Cursor = b.height, domain.Point{Y: b.height - 1}
	return g, true
}

func newLines(t *testing.T, height int, lines domain.Grid) *client {
	t.Helper()
	c := newClient(t)
	b := &linesBackend{fakeBackend: c.backend, lines: lines, height: height}
	c.m.backend, c.m.link = b, b
	now := time.Now()
	c.m.now = func() time.Time { return now }
	c.m.after = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	c.copyMode()
	c.waiting = nil
	return c
}

func byPlace(a, b domain.Place) int {
	return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.X, b.X))
}

// The keys w, b and e go to the next start, the start before and the next end of
// a word, for which a blank line counts too. They skip none, and take none twice.
func TestPropertyWordKeysGoToEachWord(t *testing.T) {
	t.Parallel()
	const width, height, count = 8, 3, 6
	for seed := range uint64(150) {
		r := rand.New(rand.NewPCG(seed, 2))
		rows := make([][]pickSign, count)
		for y := range rows {
			if r.IntN(4) > 0 {
				rows[y] = pickRow(r, width)
			}
		}
		g, placed := pickGrid(width, rows...)
		var starts, ends []domain.Place
		blank := make([]bool, count)
		for y := range count {
			var line []placedSign
			for _, c := range placed {
				if c.row == y {
					line = append(line, c)
				}
			}
			words := 0
			for i, c := range line {
				kind := pickKind(c.text)
				if kind == blankCell {
					continue
				}
				if i == 0 || pickKind(line[i-1].text) != kind {
					starts = append(starts, domain.Place{Line: y, X: c.from})
					words++
				}
				if i == len(line)-1 || pickKind(line[i+1].text) != kind {
					ends = append(ends, domain.Place{Line: y, X: c.from})
				}
			}
			if blank[y] = words == 0; blank[y] {
				starts, ends = append(starts, domain.Place{Line: y}), append(ends, domain.Place{Line: y})
			}
		}
		c := newLines(t, height, g)
		for _, c0 := range placed {
			at := domain.Place{Line: c0.row, X: c0.from}
			if at.X > 0 && blank[at.Line] {
				continue // nothing says whether its own row still counts as a word
			}
			for _, key := range []string{"w", "b", "e"} {
				stops := starts
				if key == "e" {
					stops = ends
				}
				i, on := slices.BinarySearchFunc(stops, at, byPlace)
				if key == "b" {
					i--
				} else if on {
					i++
				}
				if i < 0 || i >= len(stops) {
					continue // it goes as far as it can, which is not of words
				}
				c.m.copyMode.at, c.m.copyMode.column = at, at.X
				c.keys(key)
				if got := c.m.copyMode.at; got != stops[i] {
					t.Errorf("seed %d: %s from %v goes to %v, want %v\n%q", seed, key, at, got, stops[i], rows)
				}
			}
		}
		if t.Failed() {
			return
		}
	}
}

// Whatever keys are pressed, the cursor is at the start of a character that
// shows, and l then h, or j then k, go back.
func TestPropertyTheCopyCursorStaysOnCharacters(t *testing.T) {
	t.Parallel()
	const width, height, count = 8, 3, 7
	keys := []string{"h", "j", "k", "l", "w", "b", "e", "0", "$", "g", "G", "v", "V"}
	for seed := range uint64(80) {
		r := rand.New(rand.NewPCG(seed, 3))
		rows := make([][]pickSign, count)
		for y := range rows {
			if r.IntN(4) > 0 {
				rows[y] = pickRow(r, width)
			}
		}
		g, _ := pickGrid(width, rows...)
		c := newLines(t, height, g)
		typed := ""
		for range 30 {
			key := keys[r.IntN(len(keys))]
			typed += key
			c.keys(key)
			at, top := c.m.copyMode.at, c.m.topOf(1)
			cell := g.At(at.X, at.Line)
			if cell.Width == 0 || at.Line < top || at.Line >= top+height || at.X >= width {
				t.Fatalf("seed %d: after %s the cursor is at %v, with line %d on top, in %q", seed, typed, at, top, rows)
			}
			if at.X < lineEnd(g, at.Line) {
				c.keys("lh")
				if got := c.m.copyMode.at; got != at {
					t.Fatalf("seed %d: after %s, l and h go from %v to %v in %q", seed, typed, at, got, rows)
				}
			}
			if at.Line < count-1 {
				column := c.m.copyMode.column
				c.keys("jk")
				if got := c.m.copyMode.at; got != at || c.m.copyMode.column != column {
					t.Fatalf("seed %d: after %s, j and k go from %v to %v in %q", seed, typed, at, got, rows)
				}
			}
		}
	}
}

// Going on through the matches of a search comes by every one, in order, and
// says which it is; N goes the other way.
func TestPropertyNextComesByEveryMatch(t *testing.T) {
	t.Parallel()
	const width, height, count = 8, 3, 6
	queries := []string{"a", "e", "é", "世", "a世", ",", " ", "👩", "(a", "\u0301"}
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 4))
		rows := make([][]pickSign, count)
		for y := range rows {
			rows[y] = pickRow(r, width)
		}
		g, _ := pickGrid(width, rows...)
		query := queries[r.IntN(len(queries))]
		finder := domain.NewFinder(query)
		var h domain.History
		for y := range count {
			for _, cells := range finder.In(width, func(x int) (string, int) { return g.At(x, y).Content, g.At(x, y).Width }) {
				h.Matches = append(h.Matches, domain.Match{Line: y, From: cells[0], To: cells[1]})
			}
		}
		if len(h.Matches) == 0 || slices.ContainsFunc(h.Matches, func(a domain.Match) bool { return pickedTwice(h.Matches, a) }) {
			continue // see TestFoundNextIsStuckOnAnEmoji
		}
		c := newLines(t, height, g)
		c.keys("g/" + query)
		c.key(tea.Key{Code: tea.KeyEnter})
		b := c.m.backend.(*linesBackend)
		b.histories[len(b.histories)-1] <- h
		c.settle()
		seen := map[domain.Place]bool{}
		for range h.Matches {
			c.keys("n")
			i, found := slices.BinarySearchFunc(h.Matches, c.m.copyMode.at, func(a domain.Match, at domain.Place) int { return byPlace(domain.Place{Line: a.Line, X: a.From}, at) })
			if !found || c.m.copyMode.matchCount(c.m) != fmt.Sprintf("%d of %d", i+1, len(h.Matches)) {
				t.Fatalf("seed %d: n for %q is at %v, which says %q, of %v", seed, query, c.m.copyMode.at, c.m.copyMode.matchCount(c.m), h.Matches)
			}
			seen[c.m.copyMode.at] = true
		}
		if len(seen) != len(h.Matches) {
			t.Fatalf("seed %d: n came by %d of %d matches of %q in %q", seed, len(seen), len(h.Matches), query, rows)
		}
		at := c.m.copyMode.at
		c.keys("nN")
		if got := c.m.copyMode.at; got != at {
			t.Fatalf("seed %d: n and N go from %v to %v", seed, at, got)
		}
	}
}

func pickedTwice(matches []domain.Match, a domain.Match) bool {
	n := 0
	for _, b := range matches {
		if a.Line == b.Line && a.From == b.From {
			n++
		}
	}
	return n > 1
}
