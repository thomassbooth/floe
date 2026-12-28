package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestTheAddressIsLookedUpEachTimeTheKeysAreListed(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	now := "192.168.1.20"
	c.m.ownAddress = func() string { return now }
	prefix := tea.Key{Code: 'b', Mod: tea.ModCtrl}
	copyIt := tea.Key{Code: 'i', Text: "i"}

	c.key(prefix)
	c.key(copyIt)
	if c.m.info != "copied 192.168.1.20" {
		t.Errorf("info %q", c.m.info)
	}
	now = "10.0.0.7"
	c.key(prefix)
	c.key(copyIt)
	if c.m.info != "copied 10.0.0.7" {
		t.Errorf("info %q", c.m.info)
	}
	now = ""
	c.key(prefix)
	c.key(copyIt)
	if c.m.info != "" || !strings.HasPrefix(c.m.notice, "no IP address") {
		t.Errorf("info %q, notice %q", c.m.info, c.m.notice)
	}
}

func TestOnAnotherMachineTheCopySaysWhoseAddressItIs(t *testing.T) {
	t.Parallel()
	c := farClient(t, "workbox", 120, 30)
	c.m.ownAddress = func() string { return "192.168.1.20" }
	c.key(tea.Key{Code: 'b', Mod: tea.ModCtrl})
	c.key(tea.Key{Code: 'i', Text: "i"})
	if !strings.HasSuffix(c.m.info, "not of workbox") {
		t.Errorf("info %q", c.m.info)
	}
}
