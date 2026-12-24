package ui

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

const (
	columnGap = 4
	// maxColumnGap is what the columns get where there is room to spare.
	maxColumnGap = 8
	keysMargin   = 4
)

type whichKeyGroup struct {
	name    string
	entries []hint
	keyW    int // width of the widest key column
	width   int // width of the whole section
}

// drawWhichKey shows every binding after the prefix key, across the bottom of
// the screen.
func (m Model) drawWhichKey(scr uv.Screen) {
	bottom := m.statusBarRow()
	groups := m.whichKeyGroups()
	if len(groups) == 0 || bottom < 1 {
		return
	}
	panel := panelStyle(m.theme)
	heading := panel.Foreground(m.theme.BarDim)
	key := panel.Foreground(m.theme.Accent).Bold(true)

	margin := keysMargin
	if columnsWidth(packWhichKey(groups, m.width-2*margin)) > m.width-2*margin {
		margin = 1
	}
	columns := packWhichKey(groups, m.width-2*margin)
	gap := columnGap
	if n := len(columns) - 1; n > 0 {
		gap += min((m.width-2*margin-columnsWidth(columns))/n, maxColumnGap-columnGap)
	}

	height := 0
	for _, col := range columns {
		height = max(height, columnHeight(col))
	}
	// Blank lines, below the headings and around it all, are for tall screens.
	roomy := height+len(columns[0])+2+minWindowsLeft <= bottom
	rows := make([][]string, len(columns))
	height = 0
	for i, col := range columns {
		for j, g := range col {
			if j > 0 {
				rows[i] = append(rows[i], "")
			}
			rows[i] = append(rows[i], heading.Render(g.name))
			if roomy {
				rows[i] = append(rows[i], "")
			}
			for _, e := range g.entries {
				rows[i] = append(rows[i], key.Render(pad(joinKeys(e.keys), g.keyW))+panel.Render("  "+e.help))
			}
		}
		height = max(height, len(rows[i]))
	}

	var lines []string
	if roomy {
		lines = append(lines, "")
	}
	for r := range height {
		line := panel.Render(strings.Repeat(" ", margin))
		for i, col := range rows {
			var cell string
			if r < len(col) {
				cell = col[r]
			}
			line += cell
			if i < len(rows)-1 {
				line += panel.Render(strings.Repeat(" ", max(columns[i][0].width+gap-lipgloss.Width(cell), 0)))
			}
		}
		lines = append(lines, line)
	}
	if roomy {
		lines = append(lines, "")
	}
	lines = lines[:min(len(lines), bottom)]
	for i, l := range lines {
		l = ansi.Truncate(l, m.width, "…")
		l += panel.Render(strings.Repeat(" ", max(m.width-lipgloss.Width(l), 0)))
		uv.NewStyledString(l).Draw(scr, uv.Rect(0, bottom-len(lines)+i, m.width, 1))
	}
}

// minWindowsLeft is how much of the windows shows above blank lines.
const minWindowsLeft = 4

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
