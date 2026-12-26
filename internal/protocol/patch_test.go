package protocol

import (
	"math/rand/v2"
	"reflect"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func screenOf(w int, rows ...string) domain.Grid {
	g := domain.Grid{Size: domain.Size{W: w, H: len(rows)}}
	for _, row := range rows {
		for x := range w {
			c := domain.Cell{Content: " ", Width: 1}
			if x < len(row) {
				c.Content = row[x : x+1]
			}
			g.Cells = append(g.Cells, c)
		}
	}
	return g
}

// sentCells is how many cells the patch from old to next carries. It fails the
// test unless the patch makes next of old after crossing the wire.
func sentCells(t *testing.T, old, next domain.Grid) int {
	t.Helper()
	was := append([]domain.Cell(nil), old.Cells...)
	sent := ScreenUpdate{Pane: 1, Patch: Diff(old, next)}
	got, err := roundTrip(t, sent).(ScreenUpdate).Patch.Apply(old)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, next) {
		t.Fatalf("patched to\n%+v\nwant\n%+v", got, next)
	}
	if len(was) > 0 && !reflect.DeepEqual(old.Cells, was) {
		t.Fatal("patching changed the old screen, which may still be in use")
	}
	n := 0
	for _, s := range sent.Patch.Spans {
		n += len(s.Cells)
	}
	return n
}

func TestAPatchCarriesOnlyWhatChanged(t *testing.T) {
	old := screenOf(8, "one", "two", "three", "four", "> ")
	for _, tc := range []struct {
		name string
		next domain.Grid
		want int
	}{
		{"nothing", screenOf(8, "one", "two", "three", "four", "> "), 0},
		{"a letter", screenOf(8, "one", "two", "three", "four", "> a"), 1},
		{"a line scrolled in", screenOf(8, "two", "three", "four", "> ", "new"), 3},
		{"lines scrolled in above a prompt", screenOf(8, "two", "three", "four", "five", "> "), 5},
		{"another size", screenOf(4, "one"), 4},
	} {
		if got := sentCells(t, old, tc.next); got != tc.want {
			t.Errorf("%s: sent %d cells, want %d", tc.name, got, tc.want)
		}
	}
}

func TestPatchesMakeAnyScreenOfAnyOther(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	links := [][]domain.Link{nil, {{URL: "https://a.example"}}, {{URL: "https://b.example"}, {URL: "https://a.example", ID: "x"}}}
	random := func(size domain.Size) domain.Grid {
		g := domain.Grid{Size: size, Top: rnd.IntN(9), Cursor: domain.Point{X: rnd.IntN(5), Y: rnd.IntN(5)}, CursorVisible: rnd.IntN(2) == 0, Links: links[rnd.IntN(len(links))]}
		for range size.W * size.H {
			c := domain.Cell{Content: string(rune('a' + rnd.IntN(2))), Width: 1, Link: rnd.IntN(len(g.Links) + 1)}
			if rnd.IntN(4) == 0 {
				c.Style.Fg = domain.IndexedColor(uint8(rnd.IntN(3)))
			}
			g.Cells = append(g.Cells, c)
		}
		return g
	}
	for range 500 {
		size := domain.Size{W: 1 + rnd.IntN(3), H: 1 + rnd.IntN(5)}
		old := random(size)
		if rnd.IntN(8) == 0 {
			size = domain.Size{W: rnd.IntN(4), H: rnd.IntN(4)}
		}
		sentCells(t, old, random(size))
	}
}

func TestAPatchThatDoesNotFitIsRefused(t *testing.T) {
	old := screenOf(2, "ab", "cd")
	cell := []domain.Cell{{Content: "x", Width: 1}}
	for name, p := range map[string]Patch{
		"another size":       {Size: domain.Size{W: 3, H: 2}},
		"moved too far":      {Size: old.Size, Up: 3},
		"moved down":         {Size: old.Size, Up: -1},
		"past the end":       {Size: old.Size, Spans: []Span{{At: 4, Cells: cell}}},
		"before the start":   {Size: old.Size, Spans: []Span{{At: -1, Cells: cell}}},
		"a link of none":     {Size: old.Size, Spans: []Span{{Cells: []domain.Cell{{Content: "x", Width: 1, Link: 1}}}}},
		"no screen to patch": {Size: domain.Size{W: 1, H: 1}},
	} {
		if g, err := p.Apply(old); err == nil {
			t.Errorf("%s: made %+v", name, g)
		}
	}

	good, err := Diff(domain.Grid{}, old).GobEncode()
	if err != nil {
		t.Fatal(err)
	}
	for cut := range good {
		if err := new(Patch).GobDecode(good[:cut]); err == nil {
			t.Errorf("decoded the first %d of %d bytes", cut, len(good))
		}
	}
	if err := new(Patch).GobDecode(append(good, 0)); err == nil {
		t.Error("decoded trailing bytes")
	}
}
