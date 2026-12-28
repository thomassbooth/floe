package ui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/thomassbooth/floe/internal/domain"
)

// barStep is how much the status bar says of the windows and pages.
type barStep struct {
	// names is how wide the names of minimized windows may be. Without any, their
	// numbers are in italics.
	names int
	// dots has a dot for each window of the other pages, in place of its number.
	dots bool
	// tight takes the gaps down to one space.
	tight bool
	// focusOnly has dots for the windows of the page on screen too, but for the one
	// with focus.
	focusOnly bool
}

// barSteps is how the bar gives way as the terminal narrows. Names go four cells at
// a time, so that they stay as they are while what is beside them grows by one.
var barSteps = []barStep{
	{names: 20},
	{names: 20, dots: true},
	{names: 16, dots: true},
	{names: 12, dots: true},
	{names: 8, dots: true},
	numbersOnly,
}

// The rest of the bar gives way before it is any less than numbersOnly.
var (
	numbersOnly = barStep{dots: true}
	tightest    = []barStep{{dots: true, tight: true}, {dots: true, tight: true, focusOnly: true}}
)

const (
	pageLine    = "│"
	windowDot   = "·"
	noticedDot  = "•"
	pageLineGap = 2
)

type barPart struct {
	text  string
	style lipgloss.Style
}

type barTab struct {
	span
	window domain.WindowView
}

type barPage struct {
	span
	page domain.PageID
}

// barPages is the part of the status bar about windows and pages, laid out at one
// step. Its spans count from its own start.
type barPages struct {
	parts []barPart
	width int
	tabs  []barTab
	pages []barPage
}

func (b *barPages) add(text string, style lipgloss.Style) span {
	x0 := b.width
	b.parts = append(b.parts, barPart{text, style})
	b.width += ansi.StringWidth(text)
	return span{x0, b.width}
}

func (b barPages) render() string {
	var out strings.Builder
	for _, p := range b.parts {
		out.WriteString(p.style.Render(p.text))
	}
	return out.String()
}

// layPages lays out the page on screen, then the others in their order.
func (m Model) layPages(step barStep) barPages {
	windows := slices.Clone(m.snap.Windows)
	other := func(w domain.WindowView) int {
		if w.Page == m.snap.Page {
			return 0
		}
		return 1
	}
	slices.SortFunc(windows, func(a, b domain.WindowView) int {
		return cmp.Or(cmp.Compare(other(a), other(b)), cmp.Compare(a.Page, b.Page), cmp.Compare(a.ID, b.ID))
	})

	var out barPages
	bar := m.barStyle()
	dim, line := bar.Foreground(m.theme.BarDim), bar.Foreground(m.theme.Border)
	gap := pageLineGap
	if step.tight {
		gap = 1
	}
	space := strings.Repeat(" ", gap)
	for i, w := range windows {
		here := w.Page == m.snap.Page
		if i > 0 && windows[i-1].Page != w.Page {
			out.add(space, bar)
			out.add(pageLine, line)
			at := out.add(space, bar)
			out.pages = append(out.pages, barPage{span: at, page: w.Page})
		} else if i > 0 && here && !step.focusOnly {
			out.add(space, bar)
		} else if i > 0 && !here && !step.dots {
			out.add(" ", bar)
		}
		switch {
		case !here:
			if step.dots {
				out.addDot(m, w, dim)
			} else {
				at := out.add(strconv.Itoa(int(w.ID)), m.noticed(w, dim))
				out.tabs = append(out.tabs, barTab{span: at, window: w})
			}
			// All between the lines is the page, but for the numbers.
			out.pages[len(out.pages)-1].x1 = out.width + gap
		case step.focusOnly && !w.Focused:
			out.tabs = append(out.tabs, barTab{span: out.addDot(m, w, bar), window: w})
		default:
			at := out.addTab(m, w, step)
			// Each has half the gap beside it.
			at.x0, at.x1 = at.x0-gap/2, at.x1+gap/2
			out.tabs = append(out.tabs, barTab{span: at, window: w})
		}
	}
	return out
}

func (b *barPages) addDot(m Model, w domain.WindowView, base lipgloss.Style) span {
	if needsYou(w) || w.Bell {
		return b.add(noticedDot, m.noticed(w, base))
	}
	return b.add(windowDot, base)
}

// addTab adds a window of the page on screen: its number, and its name too if it is
// minimized, as nothing else on the screen has that.
func (b *barPages) addTab(m Model, w domain.WindowView, step barStep) span {
	bar := m.barStyle()
	style := bar
	if w.Focused {
		style = bar.Foreground(m.theme.Accent).Bold(true)
	}
	style = m.noticed(w, style)
	number := strconv.Itoa(int(w.ID))
	if !w.Minimized {
		return b.add(number, style)
	}
	if step.names == 0 {
		return b.add(number, style.Italic(true))
	}
	at := b.add(number, style)
	if name := cutName(windowName(w), step.names); name != "" {
		at.x1 = b.add(" "+name, style.Bold(false)).x1
	}
	if look := m.tabMarker(w); look.marker != "" {
		b.add(" ", bar)
		at.x1 = b.add(look.marker, bar.Foreground(look.color).Bold(look.bold)).x1
	}
	return at
}

// needsYou is for the windows that the bar's count of agents is about.
func needsYou(w domain.WindowView) bool {
	return w.Agent.Active() && agentRank(w.Agent) <= rankQuiet
}

// noticed colors the number of a window that wants someone, on whichever page it is.
func (m Model) noticed(w domain.WindowView, base lipgloss.Style) lipgloss.Style {
	switch {
	case needsYou(w):
		return base.Foreground(m.theme.Warn).Bold(true)
	case w.Bell:
		return base.Foreground(m.theme.Error).Bold(true)
	}
	return base
}

// cutName cuts off the end of a name, with no space before the mark.
func cutName(name string, width int) string {
	if ansi.StringWidth(name) <= width {
		return name
	}
	return strings.TrimRight(ansi.Truncate(name, width-1, ""), " ") + "…"
}

// fitPages returns the first of the steps that fits room, or else the last.
func (m Model) fitPages(room int, steps ...barStep) (barPages, bool) {
	var b barPages
	for _, step := range steps {
		if b = m.layPages(step); b.width <= room {
			return b, true
		}
	}
	return b, false
}

// pageDelta is how many pages along another page is from the one on screen.
func (m Model) pageDelta(to domain.PageID) int {
	var pages []domain.PageID
	for _, w := range m.snap.Windows {
		pages = append(pages, w.Page)
	}
	slices.Sort(pages)
	pages = slices.Compact(pages)
	at, there := slices.Index(pages, to), slices.Index(pages, m.snap.Page)
	if at < 0 || there < 0 {
		return 0
	}
	return at - there
}
