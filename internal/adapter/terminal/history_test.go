package terminal

import (
	"fmt"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func quietPane(size domain.Size) *pane {
	return newPane(size, "sh", "", domain.Program{}, func(domain.NoticeKind, string) {}, func() {})
}

func (p *pane) print(output string) {
	for rest := []byte(output); len(rest) > 0; {
		rest = p.show(rest)
	}
}

func topRow(p *pane, top int) (row string, g domain.Grid) {
	g, _ = p.view(top)
	return strings.SplitN(rows(g), "\n", 2)[0], g
}

// Lines keep their numbers whatever takes them off the screen, and however
// many have left the history since.
func TestLinesAreNumberedForGood(t *testing.T) {
	const height = 5
	p := quietPane(domain.Size{W: 20, H: height})
	at := func(line int, want string) {
		t.Helper()
		if row, g := topRow(p, line); row != want || g.Top != line {
			t.Fatalf("line %d is %q, from line %d, want %q", line, row, g.Top, want)
		}
	}
	state := func(dropped, liveTop int) {
		t.Helper()
		if st := p.state(); st.Dropped != dropped || st.LiveTop() != liveTop {
			t.Fatalf("state = %+v, want %d dropped and the screen at %d", st, dropped, liveTop)
		}
	}
	var out strings.Builder
	const lines = scrollbackLines + 500
	for i := range lines {
		fmt.Fprintf(&out, "line-%d\r\n", i)
	}
	p.print(out.String())
	first := lines - height + 1 // the cursor is on an empty row
	state(first-scrollbackLines, first)
	at(first-10, fmt.Sprintf("line-%d", first-10))

	// Lines pushed out of the history give the oldest one.
	if row, g := topRow(p, 3); g.Top != first-scrollbackLines || row != fmt.Sprintf("line-%d", g.Top) {
		t.Fatalf("a line that is gone gives %q, line %d", row, g.Top)
	}

	p.resize(domain.Size{W: 20, H: 2})
	first += 3
	state(first-scrollbackLines, first)
	at(first-10, fmt.Sprintf("line-%d", first-10))

	// A full-screen program leaves the numbers alone.
	p.print("\x1b[?1049h\x1b[2J" + strings.Repeat("x\r\n", 50) + "\x1b[?1049l")
	state(first-scrollbackLines, first)

	p.print("\x1b[H\x1b[3J")
	state(first, first)
	p.print("a\r\nb\r\nc\r\nd")
	state(first, first+2)
	at(first+1, "b")
}

func TestAViewOfTheLiveScreensFirstLineStaysThere(t *testing.T) {
	p := quietPane(domain.Size{W: 20, H: 2})
	p.print("a\r\nb\r\nc")
	line := p.state().LiveTop()
	if _, g := topRow(p, line); !g.CursorVisible {
		t.Error("the live screen has no cursor")
	}
	p.print("\r\nd\r\ne")
	if row, g := topRow(p, line); row != "b" || g.CursorVisible {
		t.Errorf("it shows %q, cursor %v", row, g.CursorVisible)
	}
	if row, _ := topRow(p, domain.Live); row != "d" {
		t.Errorf("the live screen starts with %q", row)
	}
}

func TestTextRunsFromPlaceToPlace(t *testing.T) {
	p := quietPane(domain.Size{W: 12, H: 2})
	p.print("one two  \r\n\r\n  a宽b\r\nlast row")
	place := func(line, x int) domain.Place { return domain.Place{Line: line, X: x} }
	for _, tc := range []struct {
		name     string
		from, to domain.Place
		lines    bool
		want     string
	}{
		{"a word", place(0, 4), place(0, 6), false, "two"},
		{"to the end of a row", place(0, 4), place(0, 11), false, "two"},
		{"blanks before text", place(2, 0), place(2, 2), false, "  a"},
		{"over an empty row and into the screen", place(0, 4), place(3, 3), false, "two\n\n  a宽b\nlast"},
		{"backwards", place(3, 3), place(0, 4), false, "two\n\n  a宽b\nlast"},
		{"the left half of a wide character", place(2, 0), place(2, 3), false, "  a宽"},
		{"the right half of a wide character", place(2, 4), place(2, 5), false, "宽b"},
		{"whole rows", place(2, 4), place(3, 0), true, "  a宽b\nlast row"},
		{"past both ends", place(-5, 3), place(99, 0), false, "one two\n\n  a宽b\nlast row"},
		{"past the last column", place(3, 5), place(3, 99), false, "row"},
		{"only lines that are not there", place(50, 0), place(60, 0), false, ""},
	} {
		if got := p.text(tc.from, tc.to, tc.lines); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// The numbers in the text show whether a line was lost or came twice while the
// program went on printing.
func TestTextOfAPaneThatKeepsPrinting(t *testing.T) {
	p := quietPane(domain.Size{W: 20, H: 5})
	lines := func(from, to int) string {
		var b strings.Builder
		for i := from; i < to; i++ {
			fmt.Fprintf(&b, "%d\r\n", i)
		}
		return b.String()
	}
	const printed = scrollbackLines / 2
	p.print(lines(0, printed))
	done := make(chan struct{})
	go func() {
		defer close(done)
		p.print(lines(printed, scrollbackLines))
	}()
	got := strings.Split(p.text(domain.Place{}, domain.Place{Line: printed - 1}, true), "\n")
	<-done
	if len(got) != printed {
		t.Fatalf("got %d lines, want %d", len(got), printed)
	}
	for i, line := range got {
		if line != fmt.Sprint(i) {
			t.Fatalf("line %d is %q", i, line)
		}
	}
}
