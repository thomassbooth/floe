package ui

import tea "charm.land/bubbletea/v2"

// copying sends one text at a time to the clipboard. Bubble Tea runs commands
// all at once, so of two quick copies the first could otherwise come last and
// stay.
type copying struct {
	busy bool
	// next is what was copied since, of which only the last counts.
	next *string
}

type copiedMsg struct{}

func (c *copying) copy(text string) tea.Cmd {
	if c.busy {
		c.next = &text
		return nil
	}
	c.busy = true
	return tea.Sequence(tea.SetClipboard(text), func() tea.Msg { return copiedMsg{} })
}

func (c *copying) copied() tea.Cmd {
	c.busy = false
	if c.next == nil {
		return nil
	}
	text := *c.next
	c.next = nil
	return c.copy(text)
}
