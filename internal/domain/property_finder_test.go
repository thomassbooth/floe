package domain

import (
	"strings"
	"testing"
	"unicode"
)

// In rows of plain characters, one to a cell, a Finder finds what strings.Index does
// from match to match.
func TestPropertyFinderFindsWhatStringsDoes(t *testing.T) {
	t.Parallel()
	const signs = "aAbé É"
	alphabet := []rune(signs)
	var texts []string
	var more func(s string, n int)
	more = func(s string, n int) {
		texts = append(texts, s)
		if n > 0 {
			for _, r := range alphabet {
				more(s+string(r), n-1)
			}
		}
	}
	more("", 4)
	for _, row := range texts {
		cells := []rune(row)
		for _, query := range texts {
			if len([]rune(query)) > 2 || query == "" {
				continue
			}
			text := strings.TrimRight(row, " ")
			if !strings.ContainsFunc(query, unicode.IsUpper) {
				text = strings.ToLower(text)
			}
			var want [][2]int
			runes, n := []rune(text), len([]rune(query))
			for x := 0; x+n <= len(runes); {
				if string(runes[x:x+n]) == query {
					want = append(want, [2]int{x, x + n - 1})
					x += n
				} else {
					x++
				}
			}
			got := NewFinder(query).In(len(cells), func(x int) (string, int) { return string(cells[x]), 1 })
			if len(got) != len(want) {
				t.Fatalf("%q in %q is at %v, want %v", query, row, got, want)
			}
			for i := range got {
				if got[i] != want[i] {
					t.Fatalf("%q in %q is at %v, want %v", query, row, got, want)
				}
			}
		}
	}
}
