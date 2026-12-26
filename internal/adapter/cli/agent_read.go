package cli

import (
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

func (a *App) readAgent(args []string) error {
	return a.readWindow("agent read", args, true)
}

// screenText is a pane's screen, with scrollback its history too, without
// trailing blanks. It reports false if the pane has gone.
func screenText(client Server, pane domain.PaneID, scrollback bool) ([]string, bool) {
	screen, ok := client.Grid(pane, domain.Live)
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
	// The server hands out a screen's worth at a time. What the program prints
	// meanwhile can push out the oldest lines before they are read.
	var out []string
	for next := state.Dropped; next < screen.Top; {
		g, ok := client.Grid(pane, next)
		if !ok || g.Size.H == 0 {
			return nil, false
		}
		rows := gridLines(g)
		out = append(out, rows[:min(len(rows), max(screen.Top-g.Top, 0))]...)
		next = g.Top + len(rows)
	}
	return trimLines(append(out, gridLines(screen)...)), true
}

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

func trimLines(lines []string) []string {
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
