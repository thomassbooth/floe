package e2e

import (
	"slices"
	"strings"
	"testing"
)

// clickArrow folds or unfolds the heading that starts with name.
func (tm *term) clickArrow(name string) {
	tm.t.Helper()
	y := slices.IndexFunc(tm.sidebarWithArrows(), func(l string) bool {
		return strings.HasPrefix(l, "▾"+name) || strings.HasPrefix(l, "▸"+name)
	})
	if y < 0 {
		tm.t.Fatalf("no arrow before %q:\n%s", name, tm.screen())
	}
	tm.click(0, y)
}

func TestSessionsAndMachinesFoldInTheSidebar(t *testing.T) {
	m := newFarMachine(t, binary)
	m.workAndSecond()
	tm := m.openHere(options{w: 120, sidebar: true}, "workbox")
	tm.hosts("1:1", 1, "local", "working", "")
	tm.waitSidebar("▌• 1 local")
	tm.waitSidebar(" • 1 refactor")

	tm.clickArrow("second")
	tm.waitNoSidebar(" • 1 refactor")
	tm.waitSidebar("▸second                    • 1")
	t.Logf("a session folded:\n%s", tm.screen())
	// It comes out when it needs someone, and goes back.
	m.reports(3, "blocked", "Allow rm?")
	tm.waitSidebar(" ? 1 refactor")
	m.reports(3, "working", "")
	tm.waitNoSidebar(" ? 1 refactor")
	tm.waitNoSidebar(" • 1 refactor")
	tm.clickArrow("second")
	tm.waitSidebar(" • 1 refactor")

	tm.clickArrow("workbox")
	tm.waitNoSidebar(" second ")
	tm.waitSidebar(" ? 1 api")
	t.Logf("a machine folded:\n%s", tm.screen())
	// Folding goes nowhere.
	if !strings.HasPrefix(tm.statusLine(), " 1 ") {
		t.Errorf("it left:\n%s", tm.screen())
	}
	tm.clickArrow("workbox")
	tm.waitSidebar(" • 1 refactor")
}
