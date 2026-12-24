package ui

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
)

// sidebarBlock is lines that show or hide together, such as an entry.
type sidebarBlock struct {
	lines []string
	to    sidebarTarget
	// gap puts a blank line before the block.
	gap bool
	// agents is how many "+N more" has to count when the block is left out: one
	// for an agent, and for a heading those folded away under it.
	agents int
}

func (b sidebarBlock) entry() bool { return b.to.window != 0 }

// oneMachineLayout lists the sessions of the machine on the screen, for when
// there is no other.
func (m Model) oneMachineLayout() sidebarView {
	t := m.theme
	height := m.statusBarRow()
	panel := lipgloss.NewStyle().Background(t.SidebarBg).Foreground(t.SidebarFg)
	blank := panel.Render(strings.Repeat(" ", sidebarWidth))
	v := sidebarView{rows: map[int]sidebarTarget{}}

	now := m.now()
	var blocks []sidebarBlock
	head, focused := -1, -1
	for _, g := range m.sessionGroups(m.view) {
		to := sidebarTarget{on: m.view, session: g.id}
		v.sessions = append(v.sessions, to)
		if g.front {
			head = len(blocks)
		}
		windows, away := m.unfolded(m.view, g)
		// Sessions with nothing below them go together.
		gap := len(blocks) > 0 && (len(windows) > 0 || blocks[len(blocks)-1].entry())
		blocks = append(blocks, sidebarBlock{lines: []string{m.sessionHeading(m.view, g)}, to: to, gap: gap, agents: away})
		for _, w := range windows {
			if w.Focused {
				focused = len(blocks)
			}
			to.window = w.ID
			blocks = append(blocks, sidebarBlock{lines: m.sidebarEntry(w, now), to: to, gap: true, agents: 1})
		}
	}
	if focused < 0 {
		focused = head
	}

	// When the blocks do not all fit, the last line counts the entries left
	// out and the focused entry stays in view, with its session's heading.
	// Blocks above it go first: whole sessions, then the session's own
	// entries. Below it, an entry shows whole or not at all, so none loses
	// lines without saying so; only the focused entry may be cut.
	shown := make([]bool, len(blocks))
	for i := range shown {
		shown[i] = true
	}
	need := func(to int) int {
		n, first := 0, true
		for i := 0; i <= to; i++ {
			if !shown[i] {
				continue
			}
			if !first && blocks[i].gap {
				n++
			}
			first = false
			n += len(blocks[i].lines)
		}
		return n
	}
	for range sidebarPadTop {
		v.lines = append(v.lines, blank)
	}
	// On a low screen the agents matter more, and the status bar has the name.
	if m.machineHeaded() {
		v.lines = append(v.lines, m.machineHeading(), blank)
	}
	room, limit := height-len(v.lines), height
	if need(len(blocks)-1) > room {
		room--
		limit--
		for i := 0; i < focused && need(focused) > room; i++ {
			if i == head {
				continue
			}
			shown[i] = false
			for !blocks[i].entry() && i+1 < focused && blocks[i+1].entry() && blocks[i+1].to.session == blocks[i].to.session {
				i++
				shown[i] = false
			}
		}
	}
	// fits is the rows a block needs to show at all.
	fits := func(i int) int {
		if i == focused {
			return 1
		}
		return len(blocks[i].lines)
	}
	hidden, full, first := 0, false, true
	for i, b := range blocks {
		gap := !first && b.gap
		// A block needs room past its gap, and a heading room for its first
		// agent too. Once a block is left out, those after it go as well: an
		// agent shown without its session's heading would seem to be in the
		// session above.
		rows := fits(i)
		if gap {
			rows++
		}
		if !b.entry() {
			next := i + 1
			for next < len(blocks) && !shown[next] {
				next++
			}
			if next < len(blocks) && blocks[next].entry() {
				rows += fits(next)
				if blocks[next].gap {
					rows++
				}
			}
		}
		full = full || len(v.lines)+rows > limit
		if !shown[i] || full {
			hidden += b.agents
			continue
		}
		first = false
		if gap {
			v.lines = append(v.lines, blank)
		}
		for _, l := range b.lines {
			if len(v.lines) >= limit {
				break
			}
			v.rows[len(v.lines)] = b.to
			v.lines = append(v.lines, l)
		}
	}
	v.lines = v.lines[:min(len(v.lines), max(height, 0))]
	for len(v.lines) < height {
		v.lines = append(v.lines, blank)
	}
	if hidden > 0 && height > 0 {
		more := panel.Foreground(t.BarDim).Render(fmt.Sprintf(" +%d more", hidden))
		v.lines[height-1] = fill(more, "", panel)
		delete(v.rows, height-1)
	}
	return v
}

// machineHeaded reports whether the sidebar names the machine, on the first line
// below sidebarPadTop.
func (m Model) machineHeaded() bool {
	return m.machine.Name != "" && m.statusBarRow() >= sidebarMinHeading
}
