package ui

import (
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// paged has windows 1 and 2 on page 1 and window 3 on page 2.
func paged(current domain.PageID, focused domain.WindowID) domain.Snapshot {
	s := snapOf(left, right, full)
	s.Page, s.Focused = current, focused
	for i, page := range []domain.PageID{1, 1, 2} {
		w := &s.Windows[i]
		w.Page, w.Title, w.Focused = page, []string{"first", "second", "third"}[i], w.ID == focused
	}
	return s
}

// windowsText is the screen without the bar, which has the windows of all pages.
func windowsText(c *client) string {
	lines := strings.Split(c.text(), "\n")
	return strings.Join(lines[:area.H], "\n")
}

func TestOnlyTheCurrentPageIsDrawn(t *testing.T) {
	t.Parallel()
	c := shown(t, paged(1, 1), true)
	if got := windowsText(c); !strings.Contains(got, "first") || !strings.Contains(got, "second") || strings.Contains(got, "third") {
		t.Fatalf("page 1:\n%s", got)
	}
	c.show(paged(2, 3))
	if c.m.anim != nil {
		t.Error("the windows of the other page should be there at once")
	}
	if got := windowsText(c); strings.Contains(got, "first") || strings.Contains(got, "second") || !strings.Contains(got, "third") {
		t.Fatalf("page 2:\n%s", got)
	}
}

func TestAPageWithAllMinimizedSaysHowToBringThemBack(t *testing.T) {
	t.Parallel()
	s := paged(2, 0)
	s.Windows[2].Minimized = true
	c := shown(t, s, false)
	if !c.m.allMinimized() {
		t.Fatal("windows on another page are not on screen")
	}
}

func TestCommandsThatTakeTheKeysToAnotherWindowOnPages(t *testing.T) {
	t.Parallel()
	other := paged(1, 1)
	other.Windows[2].Minimized = true
	one := snapOf(left, right)
	for _, tc := range []struct {
		name string
		snap domain.Snapshot
		cmd  domain.Command
		want bool
	}{
		{"the next page", paged(1, 1), domain.CyclePage{Delta: 1}, true},
		{"the next page of one", one, domain.CyclePage{Delta: 1}, false},
		{"moving the focused window", paged(1, 1), domain.MoveToPage{Page: domain.ToPage{New: true}}, true},
		{"moving the only window to a new page", snapOf(left), domain.MoveToPage{Page: domain.ToPage{New: true}}, false},
		{"moving a window to the next page of one", one, domain.MoveToPage{Page: domain.ToPage{Delta: 1}}, false},
		{"moving the last of a page, which the screen follows", paged(2, 3), domain.MoveToPage{Page: domain.ToPage{Delta: 1}}, false},
		{"moving another window", paged(1, 1), domain.MoveToPage{ID: 2, Page: domain.ToPage{New: true}}, false},
		{"bringing back what is minimized on another page", other, domain.RestoreMinimized{}, false},
		{"the next window of a page with one", paged(2, 3), domain.CycleFocus{Delta: 1}, false},
	} {
		c := shown(t, tc.snap, false)
		if got := c.m.takesFocusFrom(tc.snap.Windows[max(int(tc.snap.Focused), 1)-1], tc.cmd); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
