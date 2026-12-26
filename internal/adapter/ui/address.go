package ui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/input"
)

// lookUpAddress runs once each time the list of keys opens, as the machine may
// have changed networks since, and drawing the list must not ask the OS.
func (m *Model) lookUpAddress() {
	m.address = ""
	if m.ownAddress != nil {
		m.address = m.ownAddress()
	}
}

// copyAddress copies what the list of keys showed.
func (m *Model) copyAddress() tea.Cmd {
	if m.address == "" {
		m.notice = "no IP address to copy: this machine is not on a network"
		return nil
	}
	m.info = "copied " + m.address
	if m.machine.Elsewhere {
		m.info += ", the IP of the machine in front of you, not of " + m.machine.Name
	}
	return m.clipboard.copy(m.address)
}

// bindingHelp describes a binding in the list of keys.
func (m Model) bindingHelp(b input.Binding) string {
	if b.Action == input.ActionCopyAddress && m.address != "" {
		return "copy " + m.address
	}
	return b.Help
}
