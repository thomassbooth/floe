package domain

import (
	"slices"
	"testing"
)

func TestFinder(t *testing.T) {
	// The second cell of 宽 is there, as in a grid.
	row := []Cell{{" ", 1, Style{}, 0}, {"A", 1, Style{}, 0}, {"宽", 2, Style{}, 0}, {}, {"É", 1, Style{}, 0}, {"a", 1, Style{}, 0}, {"a", 1, Style{}, 0}, {"a", 1, Style{}, 0}, {"", 1, Style{}, 0}, {" ", 1, Style{}, 0}}
	for query, want := range map[string][][2]int{
		"a":   {{1, 1}, {5, 5}, {6, 6}, {7, 7}},
		"A":   {{1, 1}},
		"a宽é": {{1, 4}},
		"宽":   {{2, 3}},
		"aa":  {{5, 6}},
		" a":  {{0, 1}},
		"a ":  nil,
		"":    nil,
	} {
		got := NewFinder(query).In(len(row), func(x int) (string, int) { return row[x].Content, row[x].Width })
		if !slices.Equal(got, want) {
			t.Errorf("%q is at %v, want %v", query, got, want)
		}
	}
}
