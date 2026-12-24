package ui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/thomassbooth/floe/internal/domain"
)

const columnGap = 4

type whichKeyGroup struct {
	name    string
	entries []hint
	keyW    int // width of the widest key column
	width   int // width of the whole section
}

// drawWhichKey shows every binding after the prefix key in a panel at the
// bottom right of area.
func (m Model) drawWhichKey(scr uv.Screen, area domain.Rect) {
	// Stay off the outermost cells, where window frames usually are.
	area = area.Inset(1)
	area.W--
	t := m.theme
	panel := lipgloss.NewStyle().Background(t.BarBg).Foreground(t.BarFg)
	heading := panel.Foreground(t.Accent).Bold(true)
	key := panel.Bold(true)
	dim := panel.Foreground(t.BarDim)

	groups := m.whichKeyGroups()
	if len(groups) == 0 {
		return
	}
	footer := m.keys.Keymap().Prefix.String() + " again sends it · esc cancel"
	if lipgloss.Width(footer)+4 > area.W {
		footer = "esc cancel"
	}

	columns := packWhichKey(groups, area.W-4)
	inner := max(columnsWidth(columns), lipgloss.Width(footer))

	pad := func(s string, w int) string { return s + strings.Repeat(" ", max(w-lipgloss.Width(s), 0)) }
	cell := func(g whichKeyGroup, row int) string {
		if row == 0 {
			return heading.Render(pad(g.name, g.width))
		}
		e := g.entries[row-1]
		return key.Render(pad(joinKeys(e.keys), g.keyW)) + panel.Render("  ") + panel.Render(pad(e.help, g.width-g.keyW-2))
	}

	var lines [][]string
	height := 0
	for _, col := range columns {
		var l []string
		for i, g := range col {
			if i > 0 {
				l = append(l, panel.Render(strings.Repeat(" ", g.width)))
			}
			for r := range len(g.entries) + 1 {
				l = append(l, cell(g, r))
			}
		}
		lines = append(lines, l)
		height = max(height, len(l))
	}
	var rows []string
	for r := range height {
		var line strings.Builder
		for i, l := range lines {
			if i > 0 {
				line.WriteString(panel.Render(strings.Repeat(" ", columnGap)))
			}
			if r < len(l) {
				line.WriteString(l[r])
			} else {
				line.WriteString(panel.Render(strings.Repeat(" ", columns[i][0].width)))
			}
		}
		rows = append(rows, line.String())
	}
	rows = append(rows, "", dim.Render(footer))

	for i, r := range rows {
		rows[i] = panel.Render(" ") + r + panel.Render(strings.Repeat(" ", max(inner-lipgloss.Width(r), 0))+" ")
	}
	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.Accent).
		BorderBackground(t.BarBg).
		Render(strings.Join(rows, "\n"))

	w, h := lipgloss.Width(box), lipgloss.Height(box)
	x := max(area.Right()-w-1, area.X)
	y := max(area.Bottom()-h, area.Y)
	uv.NewStyledString(box).Draw(scr, uv.Rect(x, y, min(w, area.W), min(h, area.H)))
}

// packWhichKey splits the sections, in order, into columns that fit room,
// picking the fewest rows and then the most columns. When nothing fits,
// they all stack in one column.
func packWhichKey(groups []whichKeyGroup, room int) [][]whichKeyGroup {
	var best [][]whichKeyGroup
	bestH := 0
	// Bit i of split ends a column after section i.
	for split := range 1 << (len(groups) - 1) {
		var columns [][]whichKeyGroup
		start := 0
		for i := range groups {
			if i == len(groups)-1 || split&(1<<i) != 0 {
				columns = append(columns, alignColumn(groups[start:i+1]))
				start = i + 1
			}
		}
		if columnsWidth(columns) > room {
			continue
		}
		h := 0
		for _, col := range columns {
			h = max(h, columnHeight(col))
		}
		if best == nil || h < bestH || h == bestH && len(columns) > len(best) {
			best, bestH = columns, h
		}
	}
	if best == nil {
		return [][]whichKeyGroup{alignColumn(groups)}
	}
	return best
}

// alignColumn gives a column's sections a shared key column and width, so
// their text lines up.
func alignColumn(col []whichKeyGroup) []whichKeyGroup {
	col = slices.Clone(col)
	keyW, width := 0, 0
	for _, g := range col {
		keyW = max(keyW, g.keyW)
	}
	for i := range col {
		g := &col[i]
		g.width += keyW - g.keyW
		g.keyW = keyW
		width = max(width, g.width)
	}
	for i := range col {
		col[i].width = width
	}
	return col
}

func columnHeight(col []whichKeyGroup) int {
	h := len(col) - 1
	for _, g := range col {
		h += len(g.entries) + 1
	}
	return h
}

func columnsWidth(columns [][]whichKeyGroup) int {
	w := -columnGap
	for _, col := range columns {
		w += col[0].width + columnGap
	}
	return w
}

func (m Model) whichKeyGroups() []whichKeyGroup {
	var groups []whichKeyGroup
	index := map[string]int{}
	bindings := slices.Clone(m.keys.Keymap().Bindings)
	for i := range bindings {
		bindings[i].Help = m.bindingHelp(bindings[i])
	}
	for _, h := range hintList(bindings, false) {
		i, ok := index[h.group]
		if !ok {
			i = len(groups)
			index[h.group] = i
			groups = append(groups, whichKeyGroup{name: h.group})
		}
		groups[i].entries = append(groups[i].entries, h)
	}
	for i := range groups {
		g := &groups[i]
		helpW := 0
		for _, e := range g.entries {
			g.keyW = max(g.keyW, lipgloss.Width(joinKeys(e.keys)))
			helpW = max(helpW, lipgloss.Width(e.help))
		}
		g.width = max(lipgloss.Width(g.name), g.keyW+2+helpW)
	}
	return groups
}
