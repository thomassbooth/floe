package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

type linkBackend struct {
	*fakeBackend
	url string
}

func (b *linkBackend) Grid(domain.PaneID, int) (domain.Grid, bool) {
	g := gridOf("my bank")
	g.Links = []domain.Link{{URL: b.url}}
	for i := range g.Cells {
		g.Cells[i].Link = 1
	}
	return g, true
}

func linkIn(t *testing.T, mark domain.SandboxMark, url string) (c *client, opened *string) {
	t.Helper()
	c, opened = newClient(t), new(string)
	b := &linkBackend{c.backend, url}
	c.m.backend, c.m.link = b, b
	c.m.openLink = func(url string) error { *opened = url; return nil }
	c.change(func(s *domain.Snapshot) { s.Windows[0].Sandbox = mark })
	c.waiting = nil // the next event, which never comes
	return c, opened
}

func TestALinkFromASandboxOpensOnlyOnceAllOfItWasShown(t *testing.T) {
	t.Parallel()
	const url = "https://example.com/?all=that-it-read"
	at := domain.Point{X: testWindow.X + 2, Y: testWindow.Y + 1}
	for mark, asks := range map[domain.SandboxMark]bool{
		domain.MarkNone: false, domain.MarkBare: false, domain.MarkSandboxed: true, domain.MarkGuest: true,
	} {
		for _, mod := range []tea.KeyMod{0, tea.ModCtrl} {
			c, opened := linkIn(t, mark, url)
			if got := c.screen().CellAt(at.X, at.Y).Link.URL; (got == "") != asks {
				t.Errorf("mark %d: the outer terminal is given the link %q", mark, got)
			}
			click := func() {
				c.press(at.X, at.Y, mod)
				c.release(at.X, at.Y, mod)
				c.settle()
			}
			click()
			if !asks {
				if *opened != url {
					t.Errorf("mark %d: a click opened %q", mark, *opened)
				}
				continue
			}
			if *opened != "" || !strings.Contains(c.text(), url) {
				t.Fatalf("mark %d: a click opened %q and shows:\n%s", mark, *opened, c.text())
			}
			c.typed("n")
			c.settle()
			if *opened != "" || c.m.overlay != nil {
				t.Errorf("mark %d: another key opened %q", mark, *opened)
			}
			c, opened = linkIn(t, mark, url)
			click()
			c.screen()
			c.typed("y")
			c.settle()
			if *opened != url || c.m.overlay != nil {
				t.Errorf("mark %d: after y it opened %q", mark, *opened)
			}
		}
	}
}

func TestTheEndOfALongLinkFromASandboxHasToBeSeen(t *testing.T) {
	t.Parallel()
	url := "https://example.com/" + strings.Repeat("a", 5000) + "-the-end"
	c, opened := linkIn(t, domain.MarkSandboxed, url)
	c.press(testWindow.X+2, testWindow.Y+1, tea.ModCtrl)
	c.screen()
	c.typed("y")
	c.settle()
	if *opened != "" || strings.Contains(c.text(), "the-end") || strings.Contains(c.text(), "open\n") {
		t.Fatalf("it opened %q before its end was shown:\n%s", *opened, c.text())
	}
	for range 200 {
		c.key(tea.Key{Code: tea.KeyDown})
	}
	if !strings.Contains(c.text(), "the-end") {
		t.Fatalf("its end does not show:\n%s", c.text())
	}
	c.typed("y")
	c.settle()
	if *opened != url {
		t.Errorf("it opened %q", *opened)
	}
}

// On no screen can a link be followed whose address did not all come into view.
func TestPropertyALinkIsFollowedOnlyOnceItsLastSignWasDrawn(t *testing.T) {
	t.Parallel()
	sizes := 0
	for w := minOverlayWidth; w <= 100; w += 3 {
		for h := 1; h <= 30; h++ {
			for _, long := range []int{0, 1, w - 9, w, 3 * w, 200} {
				c := openClient(t, Config{}, w, h)
				o := &linkQuestion{link: domain.Link{URL: "https://" + strings.Repeat("a", max(long, 0)) + "Z"}}
				if !c.m.openOverlay(o) {
					t.Fatalf("no room at %dx%d", w, h)
				}
				drawn := false
				for range 2*long + 20 {
					now := strings.Contains(c.text(), "Z")
					drawn = drawn || now
					if o.seen != drawn {
						t.Fatalf("at %dx%d with %d signs: taken as seen is %v, drawn is %v:\n%s", w, h, long, o.seen, drawn, c.text())
					}
					if drawn {
						break
					}
					o.key(&c.m, domain.Key{Code: domain.KeyDown})
				}
				if !drawn {
					t.Fatalf("at %dx%d the end of %d signs never shows:\n%s", w, h, long, c.text())
				}
				sizes++
			}
		}
	}
	t.Logf("%d screens", sizes)
}

func TestAnAddressIsShownWithoutSignsThatPassForOthers(t *testing.T) {
	t.Parallel()
	for url, want := range map[string]string{
		"https://a.b/c?d=%20e#f": "https://a.b/c?d=%20e#f",
		"https://\u0430pple.com": "https://%D0%B0pple.com",
		"https://a.b/\u202egpj":  "https://a.b/%E2%80%AEgpj",
		"file:///a b\x1b[2J":     "file:///a%20b%1B[2J",
	} {
		if got := plainAddress(url); got != want {
			t.Errorf("%q is shown as %q, want %q", url, got, want)
		}
	}
}
