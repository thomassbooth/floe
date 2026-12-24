package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// search looks for machines to suggest while the prompt p is open.
type search struct {
	p     *prompt
	found <-chan Suggestion
	stop  context.CancelFunc
}

type suggestedMsg struct {
	search *search
	Suggestion
}

func (m *Model) startSearch(p *prompt) tea.Cmd {
	ctx, stop := context.WithCancel(context.Background())
	p.suggested = &suggestions{textX: lipgloss.Width(p.label) + aroundLabel, picked: -1}
	m.search = &search{p: p, found: m.machines.Suggest(ctx), stop: stop}
	return m.search.wait
}

func (s *search) wait() tea.Msg {
	found, more := <-s.found
	if !more {
		return nil
	}
	return suggestedMsg{search: s, Suggestion: found}
}

func (m *Model) suggested(msg suggestedMsg) tea.Cmd {
	if msg.search != m.search {
		return nil
	}
	msg.search.p.suggested.add(msg.Suggestion)
	return msg.search.wait
}

// endSearch is for however the prompt was closed.
func (m *Model) endSearch() {
	if m.search != nil && m.overlay != overlay(m.search.p) {
		m.search.stop()
		m.search = nil
	}
}

// suggestions are what a prompt offers beside typing. One that is picked becomes
// the text, to be changed or entered like any other.
type suggestions struct {
	// textX is the column where the text of the prompt begins.
	textX int
	all   []Suggestion
	// typed is what the user typed, by which the others are left out, and stays
	// while one is picked. picked is that one among those that match, or -1.
	typed  string
	picked int
	top    int
}

// add keeps the order in which they came, and the one that is picked.
func (s *suggestions) add(one Suggestion) {
	var picked string
	if s.picked >= 0 {
		picked = s.matching()[s.picked].Address
	}
	s.all = append(s.all, one)
	s.picked = slices.IndexFunc(s.matching(), func(o Suggestion) bool { return o.Address == picked })
}

// withUser splits an address into who and where.
func withUser(address string) (user, host string) {
	address = strings.TrimPrefix(strings.TrimSpace(address), "ssh://")
	i := strings.LastIndex(address, "@")
	return address[:i+1], address[i+1:]
}

func (s *suggestions) matching() []Suggestion {
	_, host := withUser(s.typed)
	host = strings.ToLower(host)
	var out []Suggestion
	for _, one := range s.all {
		if _, at := withUser(one.Address); at != host && strings.Contains(strings.ToLower(at), host) {
			out = append(out, one)
		}
	}
	return out
}

// narrow is for when the user changed the text.
func (s *suggestions) narrow(text string) { s.typed, s.picked, s.top = text, -1, 0 }

// move picks the next one, or the one before, and returns the text for it. Past
// either end is what the user typed.
func (s *suggestions) move(by int) string {
	n := len(s.matching()) + 1
	return s.pick((s.picked+1+by+n)%n - 1)
}

func (s *suggestions) pick(i int) string {
	s.picked = i
	if i < 0 {
		return s.typed
	}
	user, _ := withUser(s.typed)
	return asUser(user, s.matching()[i].Address)
}

// asUser puts user, with its @, before the host of an address that has none.
func asUser(user, address string) string {
	if host, isURL := strings.CutPrefix(address, "ssh://"); isURL {
		return "ssh://" + user + host
	}
	return user + address
}

const (
	maxSuggested = 8
	// minSuggestedAt is how many rows above the prompt are enough to show any.
	minSuggestedAt = 6
	minSuggestedW  = 28
)

// box is where they are: above the prompt, with the addresses above its text, and
// clear of the edges, where windows have their borders. ok is false if there are
// none to show.
func (s *suggestions) box(m Model) (box listBox, from, to int, ok bool) {
	matching := s.matching()
	above := m.statusBarRow()
	if len(matching) == 0 || above < minSuggestedAt || m.width < minSuggestedW {
		return listBox{}, 0, 0, false
	}
	box = listBox{theme: m.theme, border: true, room: min(maxSuggested, max(above/2-2, 3))}
	if box.help = len(matching) > box.room; box.help {
		box.room--
	}
	from = max(min(s.top, max(s.picked, 0), len(matching)-box.room), s.picked-box.room+1, 0)
	to = min(from+box.room, len(matching))
	s.top = from

	addressW, fromW := s.widths()
	box.inner = min(1+addressW+2+fromW+1, m.width-4)
	h := to - from + 2
	if box.help {
		h++
	}
	x := max(min(s.textX-2, m.width-box.inner-3), 1)
	box.area = domain.Rect{X: x, Y: above - 1 - h, W: box.inner + 2, H: h}
	return box, from, to, true
}

// widths are of all, so that the box does not change while the user types.
func (s *suggestions) widths() (address, from int) {
	for _, one := range s.all {
		address = max(address, lipgloss.Width(one.Address))
		from = max(from, lipgloss.Width(one.From))
	}
	return address, from
}

func (s *suggestions) draw(m Model, scr uv.Screen) {
	box, from, to, ok := s.box(m)
	if !ok {
		return
	}
	t := m.theme
	_, fromW := s.widths()
	addressW := box.inner - fromW - 4
	matching := s.matching()
	var rows []string
	for i, one := range matching[from:to] {
		style := lipgloss.NewStyle().Background(t.BarBg).Foreground(t.BarFg)
		beside := style.Foreground(t.BarDim)
		if from+i == s.picked {
			style = lipgloss.NewStyle().Background(t.Accent).Foreground(t.BadgeFg).Bold(true)
			beside = style
		}
		pad := func(s string, w int) string {
			s = ansi.Truncate(s, w, "…")
			return s + strings.Repeat(" ", w-lipgloss.Width(s))
		}
		rows = append(rows, style.Render(" "+pad(one.Address, addressW)+"  ")+beside.Render(pad(one.From, fromW)+" "))
	}
	lines, _ := box.lines("", rows, fmt.Sprintf("+%d more", len(matching)-len(rows)))
	box.draw(scr, lines)
}

// at returns which one is drawn at p, or -1, and whether p is in the box.
func (s *suggestions) at(m Model, p domain.Point) (i int, inside bool) {
	box, from, to, ok := s.box(m)
	if !ok || !box.area.Contains(p.X, p.Y) {
		return -1, false
	}
	if i := from + p.Y - box.area.Y - 1; i >= from && i < to && p.X > box.area.X && p.X <= box.area.X+box.inner {
		return i, true
	}
	return -1, true
}
