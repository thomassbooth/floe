package domain

import (
	"strings"
	"testing"
)

// textGrid lays out one rune per cell, and "世" over two.
func textGrid(w int, rows ...string) Grid {
	g := Grid{Size: Size{W: w, H: len(rows)}}
	for _, row := range rows {
		n := 0
		for _, r := range row {
			if r == '世' {
				g.Cells = append(g.Cells, Cell{Content: "世", Width: 2}, Cell{})
				n += 2
				continue
			}
			g.Cells = append(g.Cells, Cell{Content: string(r), Width: 1})
			n++
		}
		for ; n < w; n++ {
			g.Cells = append(g.Cells, Cell{Content: " ", Width: 1})
		}
	}
	return g
}

func TestLinkAtFindsAPlainURL(t *testing.T) {
	for text, want := range map[string]string{
		"at http://localhost:5173/ now":        "http://localhost:5173/",
		"see https://a.example/b.":             "https://a.example/b",
		"HTTPS://A.EXAMPLE":                    "HTTPS://A.EXAMPLE",
		"(https://a.example/b)":                "https://a.example/b",
		"[docs](https://a.example/b), and":     "https://a.example/b",
		"https://a.example/b_(c)":              "https://a.example/b_(c)",
		"http://[::1]:5173/":                   "http://[::1]:5173/",
		`{"url":"https://a.example/?b=c#d"}`:   "https://a.example/?b=c#d",
		"'https://a.example'":                  "https://a.example",
		"<https://a.example>":                  "https://a.example",
		"**https://a.example**":                "https://a.example",
		"│https://a.example/b│":                "https://a.example/b",
		"https://a.example/é":                  "https://a.example/é",
		"https://a.example/世/b":                "https://a.example/世/b",
		"https://a.example/web/http://b.c":     "https://a.example/web/http://b.c",
		"http:// https://a.example":            "https://a.example",
		"http://localhost:<port> is a pattern": "http://localhost",
	} {
		g := textGrid(60, text)
		found := ""
		cells := 0
		for x := range g.Size.W {
			link, ok := g.LinkAt(x, 0)
			if !ok {
				continue
			}
			if link.URL != want {
				t.Errorf("%s: cell %d has %q, want %q", text, x, link.URL, want)
			}
			found = link.URL
			cells++
		}
		width := len([]rune(want)) + strings.Count(want, "世")
		if found != want || cells != width {
			t.Errorf("%s: found %q on %d cells, want %q on %d", text, found, cells, want, width)
		}
	}
}

func TestLinkAtFindsNoURL(t *testing.T) {
	for _, text := range []string{
		"example.com", "http://", "https://.", "http:///a", "file:///etc/passwd", "javascript:alert(1)", "",
	} {
		g := textGrid(40, text)
		for x := -1; x <= g.Size.W; x++ {
			if link, ok := g.LinkAt(x, 0); ok {
				t.Errorf("%s: cell %d has %q", text, x, link.URL)
			}
		}
	}
}

func TestLinkAtTellsURLsApart(t *testing.T) {
	g := textGrid(40, "http://a.example,x http://b.example")
	for x, want := range map[int]string{0: "http://a.example,x", 18: "", 19: "http://b.example", 34: "http://b.example"} {
		if link, _ := g.LinkAt(x, 0); link.URL != want {
			t.Errorf("cell %d has %q, want %q", x, link.URL, want)
		}
	}
}

func TestLinkAtFollowsAWrappedURL(t *testing.T) {
	g := textGrid(10, "x http://a", ".example/b", "cd/e. next")
	for _, p := range []Point{{X: 2}, {X: 9}, {Y: 1}, {X: 3, Y: 2}} {
		if link, _ := g.LinkAt(p.X, p.Y); link.URL != "http://a.example/bcd/e" {
			t.Errorf("%v has %q", p, link.URL)
		}
	}
	if link, ok := g.LinkAt(6, 2); ok {
		t.Errorf("the text after it has %q", link.URL)
	}
}

func TestLinkAtKeepsURLsOnLinesOfTheirOwnApart(t *testing.T) {
	g := textGrid(10, "http://a.b", "http://c.d")
	for y, want := range []string{"http://a.b", "http://c.d"} {
		if link, _ := g.LinkAt(4, y); link.URL != want {
			t.Errorf("row %d has %q, want %q", y, link.URL, want)
		}
	}
}

func TestLinkAtPrefersTheLinkAProgramMarked(t *testing.T) {
	g := textGrid(20, "http://a.example")
	g.Links = []Link{{URL: "https://marked.example"}}
	g.Cells[3].Link = 1
	if link, _ := g.LinkAt(3, 0); link.URL != "https://marked.example" {
		t.Errorf("got %q", link.URL)
	}
}
