package domain

import (
	"slices"
	"testing"
)

func TestNeighborDoesNotDependOnTheOrderOfWindows(t *testing.T) {
	// Three windows right of window 1, beside it for 10, 11 and 12 rows. The last
	// two count as equal, and the lower rank of them wins.
	placements := []Placement{
		{Window: 1, Frame: Rect{W: 20, H: 40}},
		{Window: 2, Frame: Rect{X: 20, W: 20, H: 10}},
		{Window: 3, Frame: Rect{X: 20, Y: 10, W: 20, H: 11}},
		{Window: 4, Frame: Rect{X: 20, Y: 21, W: 20, H: 12}},
	}
	rank := func(id WindowID) int { return int(id) }
	for range 2 {
		if got, ok := Neighbor(placements, 1, Right, rank); !ok || got != 3 {
			t.Errorf("with %v the neighbor is window %d, want 3", placements, got)
		}
		slices.Reverse(placements)
	}
}
