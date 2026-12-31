package terminal

import (
	"context"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

type printedSign struct {
	text       string
	from, last int
}

// printedSigns are characters that a program can print and the cells that each takes.
var printedSigns = []struct {
	text  string
	width int
}{
	{"a", 1}, {"E", 1}, {"e\u0301", 1}, {"é", 1}, {",", 1}, {"世", 2}, {"👩\u200d👩\u200d👧", 2}, {"🇩🇪", 2}, {"👍🏽", 2}, {" ", 1}, {" ", 1}, {"\u3000", 2},
}

// printedPane has lines of such characters on its screen and in its history, colored
// here and there.
func printedPane(r *rand.Rand, w, h, count int) (*pane, [][]printedSign) {
	p := quietPane(domain.Size{W: w, H: h})
	var out strings.Builder
	lines := make([][]printedSign, count)
	for y := range lines {
		if y > 0 {
			out.WriteString("\r\n")
		}
		for x, left := 0, r.IntN(w+1); left > 0; left-- {
			s := printedSigns[r.IntN(len(printedSigns))]
			if x+s.width > w {
				break
			}
			if r.IntN(5) == 0 {
				out.WriteString([]string{"\x1b[31m", "\x1b[0m", "\x1b[1m", "\x1b[44m"}[r.IntN(4)])
			}
			out.WriteString(s.text)
			lines[y] = append(lines[y], printedSign{s.text, x, x + s.width - 1})
			x += s.width
		}
	}
	// As one write, since what the emulator does with a character that two writes
	// cut is not what this is about.
	_, _ = p.emu.WriteString(out.String())
	return p, lines
}

// The text between two places is the characters that were printed there, each whole
// and once, wherever they are in the history.
func TestPropertyTextIsWhatWasPrinted(t *testing.T) {
	t.Parallel()
	const w, count = 9, 7
	for seed := range uint64(120) {
		r := rand.New(rand.NewPCG(seed, 9))
		p, lines := printedPane(r, w, 1+r.IntN(count), count)
		for range 60 {
			from, to := r.IntN(w*count), r.IntN(w*count)
			whole := r.IntN(4) == 0
			lo, hi := min(from, to), max(from, to)
			var want []string
			for y := lo / w; y <= hi/w; y++ {
				row := ""
				for _, c := range lines[y] {
					if whole || y*w+c.last >= lo && y*w+c.from <= hi {
						row += c.text
					}
				}
				want = append(want, strings.TrimRight(row, " "))
			}
			at := func(i int) domain.Place { return domain.Place{Line: i / w, X: i % w} }
			if got := p.text(at(from), at(to), whole); got != strings.Join(want, "\n") {
				t.Fatalf("seed %d: from %v to %v, whole %v: %q, want %q", seed, at(from), at(to), whole, got, want)
			}
		}
	}
}

// The server finds in the history just what a client highlights on the screen.
func TestPropertyASearchFindsWhatTheScreenHighlights(t *testing.T) {
	t.Parallel()
	const w, count = 9, 7
	queries := []string{"a", "e", "E", "é", "世", "a世", " ", "a ", "\u3000", "👩", "🇩", "aa", ",a", "\u0301"}
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 10))
		h := 1 + r.IntN(count)
		p, _ := printedPane(r, w, h, count)
		for _, query := range queries {
			finder := domain.NewFinder(query)
			var want []domain.Match
			for line := range count {
				g, _ := p.view(line)
				y := line - g.Top
				for _, cells := range finder.In(w, func(x int) (string, int) { return g.At(x, y).Content, g.At(x, y).Width }) {
					want = append(want, domain.Match{Line: line, From: cells[0], To: cells[1]})
				}
			}
			if got, more := p.search(context.Background(), query); !slices.Equal(got, want) || more {
				t.Fatalf("seed %d: %q is at %v, and the screens show it at %v", seed, query, got, want)
			}
		}
	}
}
