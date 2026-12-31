package e2e

import "testing"

// TestAFloeThatIsNotOursIsLeftAlone has the same with the newer one there before the
// question.
func TestAYesPutsNoOlderFloeOverANewerOne(t *testing.T) {
	t.Parallel()
	oldest, middle, newest := buildRelease(t, "v1.0.0"), buildRelease(t, "v1.1.0"), buildRelease(t, "v1.2.0")
	m := newFarMachine(t, "")
	m.hasOwn(oldest)
	tm := m.open(options{w: 120, binary: middle})
	tm.waitFor("Update floe on workbox from v1.0.0 to v1.1.0?")
	tm.waitFor("Go ahead? [y/N]")

	// Meanwhile someone updates it from another laptop.
	other := m.open(options{binary: newest})
	other.waitFor("Update floe on workbox from v1.0.0 to v1.2.0?")
	other.waitFor("Go ahead? [y/N]")
	other.typeLine("y")
	m.gets(newest)
	other.waitPrompts(1)
	other.prefix("d")
	other.waitExit()

	tm.typeLine("y")
	tm.waitFor("floe on workbox is v1.2.0, which is newer than this one, v1.1.0.")
	t.Logf("refused:\n%s", tm.screen())
	tm.waitExit()
	m.owns(newest)
}

func TestAYesStopsNoProgramsTheQuestionDidNotTellOf(t *testing.T) {
	t.Parallel()
	older, floe := buildRelease(t, "v1.0.0"), buildRelease(t, "v1.1.0")
	m := newFarMachine(t, "")
	m.hasOwn(older)
	old := m.open(options{binary: older})
	old.waitPrompts(1)
	before := serverPID(t, m.run)

	tm := m.openHere(options{w: 120, binary: floe}, "workbox")
	tm.openList()
	tm.row("workbox", "other floe")
	tm.asks("workbox", "Update floe on workbox from v1.0.0 to v1.1.0?")
	tm.waitFor("No programs are running in floe there.")

	old.typeLine("sleep 1000")
	old.waitFor(" 1 sleep ")
	tm.send("y")
	m.gets(floe)
	tm.waitFor("Restart floe on workbox, to go from v1.0.0 to v1.1.0?")
	tm.waitFor("More programs run there by now, so none was stopped.")
	tm.waitFor("This stops the program running in floe there.")
	t.Logf("asking again:\n%s", tm.screen())
	if serverPID(t, m.run) != before {
		t.Fatal("the question said that no programs run there, and the yes to it stopped one")
	}

	tm.send("y")
	tm.waitBar("  workbox  1 ")
	tm.waitFor(" 1 sh ")
	if serverPID(t, m.run) == before {
		t.Error("the old server still runs")
	}
}
