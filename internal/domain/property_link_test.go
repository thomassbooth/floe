package domain

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode"
)

// wrapText lays text out as a terminal w cells wide does, and says for each cell which
// character of the text it is of, or -1. It reports false if an address in it is cut
// where no one can tell that it goes on: a wide character that did not fit left a gap.
func wrapText(w int, text []rune) (g Grid, of []int, whole bool) {
	whole = true
	blank := func() {
		g.Cells, of = append(g.Cells, Cell{Content: " ", Width: 1}), append(of, -1)
	}
	for i, r := range text {
		if r != '世' {
			g.Cells, of = append(g.Cells, Cell{Content: string(r), Width: 1}), append(of, i)
			continue
		}
		if len(g.Cells)%w == w-1 {
			blank()
			whole = false
		}
		g.Cells, of = append(g.Cells, Cell{Content: "世", Width: 2}, Cell{}), append(of, i, i)
		if len(g.Cells)%w == 0 {
			// TestFoundAWebAddressGoesOnAfterAWideCharacterAtTheEdge has this one.
			whole = false
		}
	}
	for len(g.Cells)%w != 0 {
		blank()
	}
	g.Size = Size{W: w, H: len(g.Cells) / w}
	return g, of, whole
}

// Every cell of an address leads to all of it and nothing else does, whatever is around
// it and wherever it wraps.
func TestAWebAddressIsFoundWhole(t *testing.T) {
	t.Parallel()
	pick := func(r *rand.Rand, from []string) string { return from[r.IntN(len(from))] }
	before := []string{"", "x ", "(", "[t](", `"`, "<", "at:", "=", "世", "http ", "世 (a) "}
	after := []string{"", ".", ",", ")", ").", "]", `"`, "'", ">", "...", "?", "*", "**", "`", "│"}
	middle := []string{"a", "b/", "-", ".", "?q=", "&", "%20", "(c)", "[d]", "é", "世", "#", "(", "[", ",", "~", "'"}
	tried, failed := 0, 0
	for seed := range propertySeeds(4000) {
		r := rand.New(rand.NewPCG(seed, 3))
		url := pick(r, []string{"http://", "https://", "HTTP://"}) + pick(r, []string{"a.b", "localhost:80", "[::1]:8", "世.jp"})
		var path strings.Builder
		for range r.IntN(8) {
			path.WriteString(pick(r, middle))
		}
		// A quote ends an address, and what closes a bracket must have opened it.
		url += "/" + strings.ReplaceAll(path.String(), "'", "")
		url += "z" + strings.Repeat(")", strings.Count(url, "(")-strings.Count(url, ")"))
		if strings.Count(url, "[") != strings.Count(url, "]") || strings.Contains(url, "[(") {
			continue
		}
		lead := pick(r, before)
		text := []rune(lead + url + pick(r, after) + " z")
		from := len([]rune(lead))
		to := from + len([]rune(url))
		g, of, whole := wrapText(8+r.IntN(30), text)
		if !whole {
			continue
		}
		tried++
		for i, at := range of {
			want := ""
			if at >= from && at < to {
				want = url
			}
			if got, _ := g.LinkAt(i%g.Size.W, i/g.Size.W); got.URL != want {
				if failed++; failed <= 3 {
					t.Errorf("seed %d: cell %d of %q in rows of %d has %q, want %q", seed, i, string(text), g.Size.W, got.URL, want)
				}
				break
			}
		}
	}
	if failed > 0 || tried < 1000 {
		t.Errorf("%d of %d failed", failed, tried)
	}
}

// A key is written so that reading it gives the same one: every character and special
// key with all that can be held with it.
func TestEveryKeyIsReadAsItIsWritten(t *testing.T) {
	t.Parallel()
	codes := []rune{'+', '-', '|', 'a', 'A', 'é', 'É', 'ß', 'ω', '世', 'ǅ', 'İ', 'ı', '٣', '€', '\u00a0', '\u0301'}
	for r := range unicode.MaxLatin1 {
		codes = append(codes, r)
	}
	for r := range keyNames {
		codes = append(codes, r)
	}
	slices.Sort(codes)
	for _, r := range slices.Compact(codes) {
		_, named := keyNames[r]
		if !named && !unicode.IsPrint(r) {
			continue
		}
		for mod := range KeyMod(16) {
			// Key's comment says which of these there are: shift is part of a character
			// typed without ctrl, and with ctrl the key is the unshifted one.
			if !named && (mod&ModCtrl == 0 && mod&ModShift != 0 || mod&ModCtrl != 0 && unicode.IsUpper(r)) {
				continue
			}
			k := Key{Code: r, Mod: mod}
			if got, err := ParseKey(k.String()); err != nil || !got.Matches(k) {
				t.Errorf("%q with %04b is written %q, which is read as %+v, %v", r, mod, k, got, err)
			}
		}
	}
}

// A letter with shift can be written both ways.
func TestShiftIsReadTheSameHoweverItIsWritten(t *testing.T) {
	t.Parallel()
	for r := 'a'; r <= 'z'; r++ {
		for _, held := range []string{"", "ctrl+", "alt+", "super+", "ctrl+alt+", "alt+super+"} {
			lower, err := ParseKey(held + "shift+" + string(r))
			upper, err2 := ParseKey(held + strings.ToUpper(string(r)))
			if err != nil || err2 != nil || lower != upper {
				t.Errorf("%sshift+%c is %+v, and with a capital %+v", held, r, lower, upper)
			}
		}
	}
}
