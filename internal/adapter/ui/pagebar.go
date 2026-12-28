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
	// squeeze is how much is taken off the gaps.
	squeeze int
	// focusOnly has dots for the windows of the page on screen too, but for the one
	// with focus.
	focusOnly bool
	// perPage has one dot for each other page, and perBar one for all of them and one
	// for the windows beside the focused one, so that any number of them fits.
	perPage, perBar bool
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
	tightest    = []barStep{
		{dots: true, squeeze: 1},
		{dots: true, squeeze: 1, focusOnly: true},
		{dots: true, squeeze: 2, focusOnly: true},
		{dots: true, squeeze: 2, focusOnly: true, perPage: true},
		{dots: true, squeeze: 2, focusOnly: true, perBar: true},
	}
	allSteps = slices.Concat(barSteps, tightest)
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
	// several is set for a dot that stands for more windows than this one.
	several bool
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

// layPages lays out the pages in their order, so that none moves when another comes
// on screen.
func (m Model) layPages(step barStep) barPages {
	windows := slices.Clone(m.snap.Windows)
	slices.SortFunc(windows, func(a, b domain.WindowView) int {
		return cmp.Or(cmp.Compare(a.Page, b.Page), cmp.Compare(a.ID, b.ID))
	})
	var pages [][]domain.WindowView
	for _, w := range windows {
		if n := len(pages); n > 0 && pages[n-1][0].Page == w.Page {
			pages[n-1] = append(pages[n-1], w)
		} else {
			pages = append(pages, []domain.WindowView{w})
		}
	}
	onScreen := func(page []domain.WindowView) bool { return page[0].Page == m.snap.Page }
	if at := slices.IndexFunc(pages, onScreen); step.perBar && at >= 0 && len(pages) > 1 {
		// One dot for all the others has no place among them, so it comes last. A
		// click goes to the next page, unless a window wants someone.
		others := slices.Concat(slices.Concat(pages[at+1:]...), slices.Concat(pages[:at]...))
		pages = [][]domain.WindowView{pages[at], others}
	}

	var out barPages
	bar := m.barStyle()
	gap := pageLineGap - step.squeeze
	space := strings.Repeat(" ", gap)
	for i, page := range pages {
		if i > 0 {
			out.add(space, bar)
			out.add(pageLine, bar.Foreground(m.theme.Border))
			out.add(space, bar)
		}
		switch {
		case !onScreen(page):
			// All between the lines is the page, but for the numbers.
			at := span{x0: max(out.width-gap, 0)}
			goes := out.addPage(m, page, step)
			at.x1 = out.width + gap
			out.pages = append(out.pages, barPage{span: at, page: goes})
		case step.focusOnly:
			out.addFocused(m, page, step)
		default:
			for i, w := range page {
				if i > 0 {
					out.add(space, bar)
				}
				at := out.addTab(m, w, step)
				// Each has half the gap beside it.
				at.x0, at.x1 = at.x0-gap/2, at.x1+gap/2
				out.tabs = append(out.tabs, barTab{span: at, window: w})
			}
		}
	}
	return out
}

// addFocused adds the page on screen as dots around the number of the focused window.
func (b *barPages) addFocused(m Model, here []domain.WindowView, step barStep) {
	bar := m.barStyle()
	if step.perBar {
		at := slices.IndexFunc(here, func(w domain.WindowView) bool { return w.Focused })
		if at >= 0 {
			b.tabs = append(b.tabs, barTab{span: b.addTab(m, here[at], step), window: here[at]})
			here = slices.Delete(slices.Clone(here), at, at+1)
		}
		if len(here) > 0 {
			w := mostUrgent(here)
			b.tabs = append(b.tabs, barTab{span: b.addDot(m, w, bar), window: w, several: len(here) > 1})
		}
		return
	}
	for _, w := range here {
		if w.Focused {
			b.tabs = append(b.tabs, barTab{span: b.addTab(m, w, step), window: w})
		} else {
			b.tabs = append(b.tabs, barTab{span: b.addDot(m, w, bar), window: w})
		}
	}
}

// addPage adds the windows of another page, or of several, and returns the page that a
// click on them goes to.
func (b *barPages) addPage(m Model, windows []domain.WindowView, step barStep) domain.PageID {
	dim := m.barStyle().Foreground(m.theme.BarDim)
	if step.perPage || step.perBar {
		w := mostUrgent(windows)
		b.addDot(m, w, dim)
		return w.Page
	}
	for i, w := range windows {
		if step.dots {
			b.addDot(m, w, dim)
			continue
		}
		if i > 0 {
			b.add(" ", dim)
		}
		at := b.add(strconv.Itoa(int(w.ID)), m.noticed(w, dim))
		b.tabs = append(b.tabs, barTab{span: at, window: w})
	}
	return windows[0].Page
}

// mostUrgent is the window that one dot for them all is about.
func mostUrgent(windows []domain.WindowView) domain.WindowView {
	for _, wants := range []func(domain.WindowView) bool{needsYou, rang} {
		if i := slices.IndexFunc(windows, wants); i >= 0 {
			return windows[i]
		}
	}
	return windows[0]
}

func (b *barPages) addDot(m Model, w domain.WindowView, base lipgloss.Style) span {
	if needsYou(w) || rang(w) {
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

// rang leaves out the focused window, whose bell someone sees.
func rang(w domain.WindowView) bool { return w.Bell && !w.Focused }

// noticed colors the number of a window that wants someone, on whichever page it is.
func (m Model) noticed(w domain.WindowView, base lipgloss.Style) lipgloss.Style {
	switch {
	case needsYou(w):
		return base.Foreground(m.theme.Warn).Bold(true)
	case rang(w):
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
