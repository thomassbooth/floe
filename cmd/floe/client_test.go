package main

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestAnInterruptDoesNotEndTheClient(t *testing.T) {
	if got := uninterrupted(nil, tea.InterruptMsg{}); got != nil {
		t.Errorf("an interrupt goes on as %v", got)
	}
	if got := uninterrupted(nil, tea.QuitMsg{}); got != (tea.QuitMsg{}) {
		t.Errorf("quitting goes on as %v", got)
	}
}
