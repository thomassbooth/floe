package e2e

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// writeConfig appends "sidebar off" to text, so windows start at the left
// edge as most tests expect while text keeps its line numbers.
func writeConfig(t *testing.T, config, text string) {
	t.Helper()
	writeConfigAsIs(t, config, text+"sidebar off\n")
}

func writeConfigAsIs(t *testing.T, config, text string) {
	t.Helper()
	dir := filepath.Join(config, "floe")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "floe.conf"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// frames returns every distinct screen seen until done reports true.
func (tm *term) frames(desc string, done func(screen string) bool) []string {
	tm.t.Helper()
	var seen []string
	deadline := time.Now().Add(10 * time.Second)
	for {
		s := tm.screen()
		if len(seen) == 0 || seen[len(seen)-1] != s {
			seen = append(seen, s)
		}
		if done(s) {
			return seen
		}
		if time.Now().After(deadline) {
			tm.t.Fatalf("timed out waiting for %s. Screen:\n%s", desc, s)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func topRightCorner(screen string) int {
	first, _, _ := strings.Cut(screen, "\n")
	return column(first, "╮")
}

func splitLayoutDone(screen string) bool {
	first, _, _ := strings.Cut(screen, "\n")
	return strings.HasPrefix(first, "╭─ 1 sh ") && column(first, "┬─ 2 sh ") == 50
}

func TestSplitAnimatesWindowsIntoPlace(t *testing.T) {
	config := t.TempDir()
	writeConfig(t, config, "animations on\n")
	tm := launchWith(t, options{w: 100, h: 30, config: config, animate: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	start := topRightCorner(tm.screen())

	tm.prefix("|")
	// Keys typed while windows move go to the new window right away.
	tm.typeLine("echo typed-while-moving")
	seen := tm.frames("the split to settle", splitLayoutDone)
	// Settled, its right border is the one it shares with window 2.
	last, _, _ := strings.Cut(seen[len(seen)-1], "\n")
	end := column(last, "┬")

	var between []int
	for _, s := range seen {
		if c := topRightCorner(s); c > end && c < start {
			between = append(between, c)
		}
	}
	t.Logf("window 1's right edge went %d → %v → %d over %d frames", start, between, end, len(seen))
	t.Logf("a frame on the way:\n%s", seen[len(seen)/2])
	if len(slices.Compact(between)) < 2 {
		t.Fatalf("window 1 should shrink through several widths, not jump from %d to %d", start, end)
	}

	tm.waitFor("typed-while-moving")
	for _, l := range tm.lines() {
		if strings.Contains(l, "typed-while-moving") && column(l, "typed-while-moving") < 50 {
			t.Fatalf("typing during the animation landed in the wrong window: %q", l)
		}
	}
}

func TestAnimationsOffMovesWindowsAtOnce(t *testing.T) {
	config := t.TempDir()
	writeConfig(t, config, "# No motion, please.\nanimations off\n")
	tm := launchWith(t, options{w: 100, h: 30, config: config, animate: true})
	tm.waitFor(" 1 sh ")
	tm.prefix("|")
	seen := tm.frames("window 2", func(s string) bool { return strings.Contains(s, " 2 sh ") })
	if last := seen[len(seen)-1]; !splitLayoutDone(last) {
		t.Fatalf("the split should show in its final layout at once:\n%s", last)
	}
}

func TestBrokenConfigSaysWhichLine(t *testing.T) {
	t.Parallel()
	config := t.TempDir()
	writeConfig(t, config, "animations on\nanimation off\n")
	tm := launchWith(t, options{w: 120, h: 30, config: config, animate: true})
	tm.waitFor(`floe.conf line 2: unknown setting "animation"`)
	t.Logf("screen:\n%s", tm.screen())
}

// titleRow finds the focused window by its buttons, as dragging to the left
// takes its name off the screen.
func titleRow(screen string) int {
	return slices.IndexFunc(strings.Split(screen, "\n"), func(l string) bool { return strings.Contains(l, "− □ ×") })
}

func TestDroppedWindowGlidesIntoItsSnapZone(t *testing.T) {
	config := t.TempDir()
	writeConfig(t, config, "animations on\n")
	tm := launchWith(t, options{w: 100, h: 30, config: config, animate: true})
	tm.waitFor(" 1 sh ")
	tm.prefix("c")
	tm.waitCell(25, 7, "╭")
	tm.arrange()

	// Drag window 2 by its title to the middle of the left edge. It follows
	// the mouse exactly, with no animation lagging behind.
	tm.press(40, 7)
	tm.moveTo(20, 10)
	tm.waitUntil("window 2 to follow the mouse", func(s string) bool { return titleRow(s) == 10 })
	tm.moveTo(0, 14)
	tm.waitCell(0, 0, "╔")
	tm.waitUntil("window 2 to be there", func(s string) bool { return titleRow(s) == 14 })
	dropped := titleRow(tm.screen())
	tm.release(0, 14)

	seen := tm.frames("window 2 to fill the left half", func(s string) bool {
		first, _, _ := strings.Cut(s, "\n")
		return strings.HasPrefix(first, "╭┄ 2 sh ") && column(first, "┬") == 50
	})
	var between []int
	for _, s := range seen {
		if r := titleRow(s); r > 0 && r < dropped {
			between = append(between, r)
		}
	}
	t.Logf("window 2's title went from row %d → %v → 0", dropped, slices.Compact(between))
	if len(slices.Compact(between)) < 2 {
		t.Fatalf("window 2 should glide up into the zone, not jump from row %d", dropped)
	}
}

func TestTheScreenIsDrawnNoMoreOftenThanFPSSays(t *testing.T) {
	t.Parallel()
	config := t.TempDir()
	writeConfig(t, config, "animations off\nfps 2\n")
	tm := launchWith(t, options{w: 100, h: 30, config: config, animate: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	began := time.Now()
	tm.typeLine(`i=0; while [ $i -lt 60 ]; do echo "n$i."; sleep 0.02; i=$((i+1)); done; echo all-$((1+1))`)
	number, drawn := regexp.MustCompile(`n\d+\.`), make(map[string]bool)
	for _, s := range tm.frames("the count to end", func(s string) bool { return strings.Contains(s, "all-2") }) {
		if n := number.FindAllString(s, -1); n != nil {
			drawn[n[len(n)-1]] = true
		}
	}
	// By the clock, so that a slow machine may draw as often as it has time for.
	took := time.Since(began)
	if most := int(2*took.Seconds()) + 2; len(drawn) > most {
		t.Errorf("%d of the numbers were drawn in %v, want no more than %d", len(drawn), took, most)
	}
}
