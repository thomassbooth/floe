package main

import (
	"strings"

	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/domain"
)

// readAgent prints the text on a window's screen, as floe read does, but
// taking the window without -t too.
func readAgent(args []string) error {
	return readWindow("agent read", args, true)
}

// screenText is the text of a pane's screen, and with scrollback its
// history above it, a line per row without trailing blanks. It reports
// false if the pane has gone.
func screenText(client *remote.Client, pane domain.PaneID, scrollback bool) ([]string, bool) {
	screen, ok := client.Grid(pane, 0)
	if !ok {
		return nil, false
	}
	if !scrollback {
		return trimLines(gridLines(screen)), true
	}
	state, ok := client.State(pane)
	if !ok {
		return nil, false
	}
	// The server hands out a screen's worth at a time, scrolled up into
	// the history: read from the oldest down, a screen's height at a time.
	history, height := state.Scrollback, max(screen.Size.H, 1)
	var out []string
	for top := 0; top < history; {
		scroll := history - top
		g, ok := client.Grid(pane, scroll)
		if !ok {
			return nil, false
		}
		rows := gridLines(g)
		out = append(out, rows[:min(len(rows), scroll, height)]...)
		top += min(scroll, height)
	}
	return trimLines(append(out, gridLines(screen)...)), true
}

// gridLines is the text of each row of a grid, without trailing spaces.
func gridLines(g domain.Grid) []string {
	lines := make([]string, g.Size.H)
	for y := range g.Size.H {
		var b strings.Builder
		for x := range g.Size.W {
			c := g.At(x, y)
			switch {
			case c.Width == 0:
				// The second half of a wide character.
			case c.Content == "":
				b.WriteByte(' ')
			default:
				b.WriteString(c.Content)
			}
		}
		lines[y] = strings.TrimRight(b.String(), " ")
	}
	return lines
}

// trimLines drops the blank lines at the end, below the last text.
func trimLines(lines []string) []string {
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
