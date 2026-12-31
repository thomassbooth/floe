package e2e

import (
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"charm.land/cvt"

	"github.com/thomassbooth/floe/internal/domain"
)

// textIn shows lines in a fresh shell of its own window, which starts at column
// 1 of row 1, with the prompt under them.
func textIn(t *testing.T, tm *term, lines ...string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "text")
	if err := os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tm.typeLine("clear; cat " + file)
	tm.waitUntil("the prompt under the text", func(string) bool {
		rows := tm.lines()
		for y := 2; y < len(rows); y++ {
			if strings.HasPrefix(rows[y], "│$ ") && strings.HasPrefix(rows[y-1], "│"+lines[len(lines)-1]) {
				return true
			}
		}
		return false
	})
}

// numbered is l1 to ln, each on its own line.
func numbered(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = fmt.Sprintf("l%d", i+1)
	}
	return out
}

func copyTerm(t *testing.T, w, h int, lines ...string) *term {
	t.Helper()
	tm := launch(t, w, h)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	textIn(t, tm, lines...)
	return tm
}

func (tm *term) copyMode() {
	tm.t.Helper()
	tm.prefix("[")
	tm.waitFor("COPY")
}

func (tm *term) waitNoCopyMode() {
	tm.t.Helper()
	// The bar shows no COPY either while it waits for the key after the prefix.
	tm.waitUntil("copy mode to end", func(s string) bool { return !strings.Contains(s, "COPY") && !strings.Contains(s, "then a key") })
}

func (tm *term) cursorAt() (at domain.Point) {
	tm.Look(func(emu *cvt.Emulator) { at.X, at.Y = emu.CursorPosition().X, emu.CursorPosition().Y })
	return at
}

func (tm *term) waitCursor(x, y int) {
	tm.t.Helper()
	deadline := func(string) bool { return tm.cursorAt() == domain.Point{X: x, Y: y} }
	tm.waitUntil(fmt.Sprintf("the cursor at %d,%d", x, y), deadline)
}

// lit are the columns of a row that are highlighted.
func (tm *term) lit(y int) (from, to int) {
	from, to = -1, -1
	for x := range tm.width() {
		if sameColor(tm.bgAt(x, y), violet) {
			if from < 0 {
				from = x
			}
			to = x
		}
	}
	return from, to
}

func (tm *term) waitLit(y, from, to int) {
	tm.t.Helper()
	tm.waitUntil(fmt.Sprintf("columns %d to %d of row %d lit", from, to, y), func(string) bool {
		a, b := tm.lit(y)
		return a == from && b == to
	})
}

func TestCopyModeCopiesWithTheKeyboard(t *testing.T) {
	t.Parallel()
	tm := copyTerm(t, 100, 24, "alpha beta gamma", "delta epsilon")
	tm.waitCursor(3, 3)
	tm.copyMode()
	t.Logf("copy mode:\n%s", tm.screen())
	tm.waitCursor(3, 3) // it starts where the shell's was
	tm.send("kk0")
	tm.waitCursor(1, 1)
	tm.send("w")
	tm.waitCursor(7, 1)
	tm.send("vj")
	tm.waitCursor(7, 2)
	tm.waitLit(1, 7, 98)
	tm.waitLit(2, 1, 7)
	t.Logf("selected:\n%s", tm.screen())
	tm.send("y")
	tm.waitCopied("beta gamma\ndelta e")
	tm.waitFor("✓ copied 18 characters")
	tm.waitNoCopyMode()
	tm.waitLit(1, -1, -1)
	tm.typeLine("echo typed-$((1+1))")
	tm.waitFor("typed-2")
}

func TestCopyModeMoves(t *testing.T) {
	t.Parallel()
	lines := numbered(60)
	lines[49] = "one  two(three) four" // l50, with the prompt 11 rows under it
	lines[50] = ""
	lines[51] = "  日本 語"
	tm := copyTerm(t, 80, 25, lines...)
	// The window has 22 rows: l40 is on row 1, l50 on row 11, the prompt on 22.
	tm.copyMode()
	tm.waitCursor(3, 22)
	tm.send(strings.Repeat("k", 11))
	tm.waitCursor(3, 11)
	for _, step := range []struct {
		keys string
		x, y int
	}{
		{"0", 1, 11},
		{"h", 1, 11}, // no further
		{"w", 6, 11},
		{"w", 9, 11}, // the bracket
		{"e", 14, 11},
		{"b", 10, 11},
		{"ww", 17, 11},
		{"$", 20, 11},
		{"l", 20, 11},
		{"w", 1, 12}, // the blank line
		{"w", 3, 13},
		{"l", 5, 13}, // over all of 日
		{"h", 3, 13},
		{"e", 5, 13},
		{"e", 8, 13},
		{"w", 1, 14},
		{"b", 8, 13},
		{"bb", 1, 12},
		{"b", 17, 11},
		{"j", 1, 12},
		{"k", 17, 11}, // the column is kept over a shorter line
		{"$jj", 8, 13},
		{"\x1b[A\x1b[A", 20, 11}, // and so is the end of the line
		{"\x1b[D", 19, 11},
		{"\x1b[H", 1, 11},
		{"\x1b[F", 20, 11},
		{"G", 1, 22},
		{"j", 1, 22}, // there is nothing below
	} {
		tm.send(step.keys)
		deadline := fmt.Sprintf("%q to go to %d,%d", step.keys, step.x, step.y)
		tm.waitUntil(deadline, func(string) bool { return tm.cursorAt() == domain.Point{X: step.x, Y: step.y} })
	}
}

func TestCopyModeScrollsThroughTheHistory(t *testing.T) {
	t.Parallel()
	tm := copyTerm(t, 80, 25, numbered(200)...)
	row := func(y int) string { return strings.TrimRight(strings.Trim(tm.lines()[y], "│"), " ") }
	shows := func(keys, top string, x, y int) {
		t.Helper()
		tm.send(keys)
		tm.waitUntil(fmt.Sprintf("%q to show %s on top with the cursor at %d,%d", keys, top, x, y), func(string) bool {
			return row(1) == top && tm.cursorAt() == domain.Point{X: x, Y: y}
		})
	}
	tm.copyMode()
	shows("", "l180", 3, 22)
	shows("\x15", "l169", 3, 22) // ctrl+u
	shows("\x04", "l180", 1, 22) // ctrl+d
	shows("\x1b[5~", "l158", 3, 22)
	shows("\x1b[6~", "l180", 1, 22)
	shows(strings.Repeat("k", 21), "l180", 3, 1)
	shows("k", "l179", 3, 1)
	if !strings.Contains(tm.lines()[24], "COPY") || !strings.Contains(tm.lines()[23], "↑ 1 ") {
		t.Errorf("one line up:\n%s", tm.screen())
	}
	shows("kk", "l177", 3, 1)
	shows("jjj", "l177", 3, 4)
	shows("G", "l180", 1, 22)

	// More than the screen, from the first line to the prompt.
	tm.send("g")
	tm.waitUntil("the start of the history", func(string) bool { return tm.cursorAt() == domain.Point{X: 1, Y: 1} && row(1) != "l180" })
	t.Logf("the top:\n%s", tm.screen())
	tm.send("G" + strings.Repeat("k", 200) + "V")
	tm.waitUntil("a selected line", func(string) bool { _, to := tm.lit(1); return to == 78 })
	first := row(1)
	tm.send("Gk")
	tm.waitUntil("the end", func(string) bool { return row(21) == "l200" && tm.cursorAt().Y == 21 })
	tm.waitLit(1, 1, 78)
	tm.waitLit(21, 1, 78)
	tm.waitLit(22, -1, -1)
	tm.send("\r")
	want := strings.Join(numbered(200), "\n")
	if first != "l1" {
		t.Fatalf("200 lines up is %q", first)
	}
	tm.waitCopied(want)
	tm.waitFor(fmt.Sprintf("✓ copied %d characters", len(want)))
	tm.waitUntil("the newest output again", func(s string) bool { return row(22) == "$" && !strings.Contains(s, "↑ ") })
}

// printsOnCue has the shell print count lines, one after the other, once the
// function it returns is called.
func printsOnCue(t *testing.T, tm *term, count int) (cue func()) {
	t.Helper()
	start := filepath.Join(t.TempDir(), "go")
	tm.typeLine(fmt.Sprintf("clear; seq 1001 1060; (while [ ! -e %s ]; do sleep 0.02; done; for i in $(seq 1 %d); do echo tick-$i; done) & echo ready", start, count))
	tm.waitFor("│ready ")
	return func() {
		if err := os.WriteFile(start, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCopyModeHoldsTheTextWhileTheProgramPrints(t *testing.T) {
	t.Parallel()
	for name, up := range map[string]string{"from the newest output": "", "from the history": "\x15\x15"} {
		t.Run(name, func(t *testing.T) {
			tm := launch(t, 80, 25)
			tm.waitFor(" 1 sh ")
			tm.waitPrompts(1)
			cue := printsOnCue(t, tm, 300)
			tm.copyMode()
			tm.send(up + strings.Repeat("k", 10) + "0")
			tm.waitUntil("the cursor on a line of numbers", func(string) bool {
				at := tm.cursorAt()
				return at.X == 1 && at.Y > 0 && at.Y < 14 && strings.HasPrefix(tm.lines()[at.Y], "│10")
			})
			tm.send("vjj$")
			tm.waitUntil("the selection", func(string) bool { return tm.cursorAt().X == 4 })
			before, at := tm.lines()[1:22], tm.cursorAt()
			want := strings.TrimRight(strings.Trim(before[at.Y-1], "│"), " ")
			cue()
			tm.waitUntil("300 more lines below", func(s string) bool { return strings.Contains(s, "↑ 3") && strings.Contains(s, "COPY") })
			after := tm.lines()[1:22]
			if fmt.Sprint(after) != fmt.Sprint(before) {
				t.Errorf("the text moved, from\n%s\nto\n%s", strings.Join(before, "\n"), strings.Join(after, "\n"))
			}
			tm.waitCursor(at.X, at.Y)
			tm.waitLit(at.Y-1, 1, 78)
			tm.send("y")
			tm.waitUntil("three lines on the clipboard", func(string) bool {
				got := strings.Split(tm.copied(), "\n")
				return len(got) == 3 && got[2] == want
			})
			tm.waitFor("tick-300") // back at the newest output
		})
	}
}

func TestLeavingCopyModeCopiesNothing(t *testing.T) {
	t.Parallel()
	for name, key := range map[string]string{"esc": "\x1b", "q": "q", "the badge": ""} {
		t.Run(name, func(t *testing.T) {
			tm := copyTerm(t, 80, 25, numbered(60)...)
			tm.copyMode()
			tm.send("gvj")
			tm.waitUntil("the selection", func(string) bool { from, _ := tm.lit(1); return from == 1 })
			if key == "" {
				tm.click(column(tm.lines()[24], "COPY"), 24)
			} else {
				tm.send(key)
			}
			tm.waitNoCopyMode()
			tm.waitUntil("the prompt", func(string) bool { return strings.HasPrefix(tm.lines()[22], "│$ ") })
			tm.waitCursor(3, 22)
			tm.waitLit(1, -1, -1)
			if got := tm.copied(); got != "" {
				t.Errorf("copied %q", got)
			}
			tm.typeLine("echo typed-$((1+1))")
			tm.waitFor("typed-2")
		})
	}
}

func TestCopyModeSaysWhenThereIsNothingToCopy(t *testing.T) {
	t.Parallel()
	tm := copyTerm(t, 100, 24, "some text", "", "more")
	tm.copyMode()
	tm.send("y")
	tm.waitFor("✗ nothing is selected: press v and move first")
	tm.send("kkVy") // the blank line
	tm.waitFor("✗ nothing copied: there is no text there")
	tm.send("x")
	tm.waitUntil("the shell to have the keys", func(string) bool { return strings.HasPrefix(tm.lines()[4], "│$ x") })
}

func TestSelectingAgainEndsOrChangesTheSelection(t *testing.T) {
	t.Parallel()
	tm := copyTerm(t, 80, 24, "alpha beta", "gamma")
	tm.copyMode()
	tm.send("kk0wv")
	tm.waitLit(1, 7, 7)
	tm.send("e")
	tm.waitLit(1, 7, 10)
	tm.send("V")
	tm.waitLit(1, 1, 78)
	tm.send("v")
	tm.waitLit(1, 7, 10)
	tm.send("v")
	tm.waitLit(1, -1, -1)
	tm.send("bv0") // backwards
	tm.waitLit(1, 1, 7)
	tm.send("y")
	tm.waitCopied("alpha b")
}

func TestCopyModeTakesWideCharactersWhole(t *testing.T) {
	t.Parallel()
	tm := copyTerm(t, 80, 24, "日本語a語 end")
	tm.copyMode()
	tm.send("k0lv")
	tm.waitCursor(3, 1)
	tm.waitLit(1, 3, 3) // the test's terminal only colors the left half
	tm.send("ll")
	tm.waitCursor(7, 1)
	if got := tm.lines()[1]; !strings.HasPrefix(got, "│日本語a語 end") {
		t.Errorf("the selection changed the text: %q", got)
	}
	tm.send("hy")
	tm.waitCopied("本語")
	tm.waitFor("✓ copied 2 characters")
}

func TestThePrefixWorksInCopyMode(t *testing.T) {
	t.Parallel()
	tm := centeredWindowNormal(t) // window 2 is 50x14 at (25, 7)
	textIn2 := "echo some-$((1+1))"
	tm.typeLine(textIn2)
	tm.waitFor("some-2")
	tm.copyMode()
	tm.waitCursor(28, 10)
	tm.send("k0v")
	tm.waitCursor(26, 9)

	tm.prefix("\x02") // which would go to the program
	tm.prefix("z")
	tm.waitCell(0, 0, "╭")
	tm.waitCursor(1, 2)
	tm.waitFor("COPY")
	tm.prefix("[") // it is on already
	tm.prefix("t")
	tm.waitFor("enter keep")
	tm.send("\x1b")
	tm.waitUntil("the themes to close", func(s string) bool { return !strings.Contains(s, "enter keep") })
	tm.waitFor("COPY")
	tm.send("$y")
	tm.waitCopied("some-2")

	tm.copyMode()
	tm.prefix("A")
	tm.waitFor("ARRANGE")
	tm.leaveArrange()
	if strings.Contains(tm.screen(), "COPY") {
		t.Errorf("copy mode came back after arranging:\n%s", tm.screen())
	}
}

func TestCopyModeEndsWhenAnotherWindowGetsTheKeys(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]func(tm *term){
		"with the keyboard": func(tm *term) { tm.prefix("l") },
		"with a click":      func(tm *term) { tm.click(60, 5) },
	} {
		t.Run(name, func(t *testing.T) {
			tm := copyTerm(t, 80, 25, numbered(60)...)
			tm.prefix("|")
			tm.waitFor(" 2 sh ")
			tm.waitPrompts(2)
			tm.prefix("h")
			tm.waitCursor(3, 22)
			tm.copyMode()
			tm.send("\x15")
			tm.waitFor("↑ 11")
			leave(tm)
			tm.typeLine("echo typed-$((1+1))")
			tm.waitFor("typed-2")
			// The text being read stays, as a window scrolled with the wheel does.
			tm.waitFor("↑ 11")
		})
	}
}

func TestCopyModeEndsWithTheWindow(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	start := filepath.Join(t.TempDir(), "go")
	tm.typeLine(fmt.Sprintf("while [ ! -e %s ]; do sleep 0.02; done; exit", start))
	tm.copyMode()
	tm.send("v")
	if err := os.WriteFile(start, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	tm.waitUntil("window 2 to close", func(s string) bool { return !strings.Contains(s, " 2 sh ") })
	tm.waitNoCopyMode()
	tm.typeLine("echo typed-$((1+1))")
	tm.waitFor("typed-2")
}

func TestCopyModeEndsWithAnotherSession(t *testing.T) {
	t.Parallel()
	tm := copyTerm(t, 80, 24, "text")
	tm.mustFloe("new", "-d", "-s", "bb")
	tm.copyMode()
	tm.prefix(")")
	tm.waitBadge("bb")
	tm.waitNoCopyMode()
	tm.prefix("(")
	tm.waitBadge("1")
	if strings.Contains(tm.screen(), "COPY") {
		t.Errorf("copy mode came back:\n%s", tm.screen())
	}
}

func TestCopyModeKeepsItsTextWhenResized(t *testing.T) {
	t.Parallel()
	tm := copyTerm(t, 80, 25, numbered(60)...)
	tm.copyMode()
	tm.send("kkk0v$")
	tm.waitLit(19, 1, 3)
	for _, size := range [][2]int{{80, 10}, {30, 12}, {100, 30}, {12, 6}, {80, 24}} {
		tm.resize(size[0], size[1])
		tm.waitUntil(fmt.Sprintf("l58 selected at %v", size), func(string) bool {
			lines := tm.lines()
			at := tm.cursorAt()
			if len(lines) != size[1] || !strings.HasSuffix(lines[0], "╮") || at.X != 3 || at.Y < 1 || at.Y > size[1]-3 {
				return false
			}
			from, to := tm.lit(at.Y)
			return strings.HasPrefix(lines[at.Y], "│l58") && from == 1 && to == 3
		})
		t.Logf("%v:\n%s", size, tm.screen())
	}
	tm.send("y")
	tm.waitCopied("l58")
}

// With no room to see what they do, the keys must not go on moving a cursor.
func TestCopyModeEndsInATerminalTooSmallForIt(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.copyMode()
	tm.resize(5, 24)
	tm.waitUntil("copy mode to end", func(string) bool { return strings.Contains(tm.lines()[23], "✗") })
	tm.resize(80, 24)
	tm.waitFor("− □ ×")
	if strings.Contains(tm.screen(), "COPY") {
		t.Fatalf("copy mode is still on:\n%s", tm.screen())
	}
	tm.typeLine("echo typed-$((1+1))")
	tm.waitFor("typed-2")
}

func TestTheMouseInCopyMode(t *testing.T) {
	t.Parallel()
	tm := copyTerm(t, 80, 25, append(numbered(60), "alpha beta")...)
	tm.copyMode()
	tm.send("v0")
	tm.waitLit(22, 1, 3)
	tm.click(7, 21) // on beta
	tm.waitCursor(7, 21)
	tm.waitLit(22, -1, -1)
	tm.send("vey")
	tm.waitCopied("beta")

	tm.copyMode()
	tm.drag(1, 21, 5, 21)
	tm.waitCopied("alpha")
	tm.waitFor("✓ copied 5 characters")
	tm.send("0") // the message goes, and copy mode is still on
	tm.waitFor("COPY")

	for range 10 {
		tm.wheel(20, 10, true)
	}
	tm.waitFor("↑ 30")
	tm.waitCursor(1, 22) // the cursor comes along, to stay in sight
	for range 11 {
		tm.wheel(20, 10, false)
	}
	tm.waitUntil("the bottom", func(s string) bool { return !strings.Contains(s, "↑ ") })
	tm.waitFor("COPY")
}

func TestPastingInCopyModeReachesNoProgram(t *testing.T) {
	t.Parallel()
	tm := copyTerm(t, 80, 24, "text")
	tm.copyMode()
	tm.send("\x1b[200~leaked\x1b[201~")
	tm.waitFor("✗ nothing pasted, as the window is in copy mode")
	tm.send("q")
	tm.waitNoCopyMode()
	tm.typeLine("echo typed-$((1+1))")
	tm.waitFor("typed-2")
	if strings.Contains(tm.screen(), "leaked") {
		t.Errorf("the paste reached the shell:\n%s", tm.screen())
	}
}

func TestCopyModeCoversTheScreenOfAFullScreenProgram(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("seq 1 200 | less")
	tm.waitUntil("less to show the start", func(string) bool { return strings.HasPrefix(tm.lines()[1], "│1 ") })
	tm.copyMode()
	tm.send("g")
	tm.waitCursor(1, 1)
	tm.wheel(20, 10, false) // which would send arrows to less
	tm.send("Vj\x1b[5~")    // no history to go to
	tm.waitCursor(1, 1)
	tm.send("jy")
	tm.waitCopied("1\n2")
	tm.waitNoCopyMode()
	if !strings.HasPrefix(tm.lines()[1], "│1 ") {
		t.Errorf("less got keys:\n%s", tm.screen())
	}
}

func TestCopyModeEndsWhenTheProgramChangesScreens(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ first, then string }{
		"to the full screen":   {"", `\033[?1049h`},
		"from the full screen": {`\033[?1049h`, `\033[?1049l`},
	} {
		t.Run(name, func(t *testing.T) {
			tm := launch(t, 100, 24)
			tm.waitFor(" 1 sh ")
			tm.waitPrompts(1)
			start := filepath.Join(t.TempDir(), "go")
			tm.typeLine(fmt.Sprintf(`printf '%s'; echo re''ady; while [ ! -e %s ]; do sleep 0.02; done; printf '%s'`, tt.first, start, tt.then))
			tm.waitFor("ready")
			tm.copyMode()
			if err := os.WriteFile(start, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			tm.waitFor("✗ copy mode ended, as the program changed to another screen")
			tm.typeLine("clear; echo typed-$((1+1))")
			tm.waitFor("typed-2")
			tm.waitNoCopyMode()
		})
	}
}

func TestCustomCopyModeBinding(t *testing.T) {
	t.Parallel()
	config := t.TempDir()
	writeKeybinds(t, config, "prefix ctrl+u\nbind u copy-mode\nbind --copy space select-lines\nbind --copy c copy\nunbind --copy q\n")
	tm := launchWith(t, options{w: 100, h: 24, config: config})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	textIn(t, tm, "some text")
	tm.send("\x15u")
	tm.waitFor("COPY")
	tm.send("kq ") // q does nothing now
	tm.waitFor("c copy ·")
	tm.send("c")
	tm.waitCopied("some text")
}

func TestCopyModeBesideTheSidebarInALightTheme(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 120, h: 25, sidebar: true, background: color.White})
	tm.waitFor(" 1 sh ")
	tm.accentIs("the light theme", latte)
	tm.waitPrompts(1)
	// One program does it all and stays: floe drops the agent, and its sidebar, whenever
	// it sees the shell in front, as it is between two commands.
	tm.typeLine(`sh -c '` + binary + ` agent report working --kind claude; clear; echo al""pha beta; exec cat'`)
	tm.waitUntil("the sidebar", func(string) bool { x, _, ok := tm.locate("alpha beta"); return ok && x > 10 })
	x, y := tm.find("alpha beta")
	tm.copyMode()
	tm.click(x+6, y)
	tm.waitCursor(x+6, y)
	tm.send("ve")
	tm.waitCursor(x+9, y)
	tm.waitUntil("beta in the accent", func(string) bool {
		return !sameColor(tm.bgAt(x+5, y), latte) && sameColor(tm.bgAt(x+6, y), latte) &&
			sameColor(tm.bgAt(x+9, y), latte) && !sameColor(tm.bgAt(x+10, y), latte)
	})
	t.Logf("beside the sidebar:\n%s", tm.screen())
	tm.send("y")
	tm.waitCopied("beta")
}

func TestCopyModeOnAnotherMachine(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	tm := m.openHere(options{w: 120, h: 25}, "workbox")
	tm.openList()
	tm.row("workbox", "connected")
	tm.send("j\r")
	tm.waitBar("  workbox  1 ")
	tm.waitPrompts(1)
	textIn(t, tm, numbered(60)...)
	tm.copyMode()
	tm.send("g")
	tm.waitUntil("the top", func(string) bool { return tm.cursorAt().Y == 1 })
	tm.send("GkVkky")
	tm.waitCopied("l58\nl59\nl60")

	tm.copyMode()
	tm.send("\x15V")
	tm.waitFor("↑ 11")
	tm.choose(hereName())
	tm.waitBar("  1   1  ")
	tm.waitNoCopyMode()
	tm.says("typed")

	// Lost and back, what is selected is still there to copy.
	tm.choose("workbox")
	tm.waitBar("  workbox  1 ")
	tm.waitFor("↑ 11")
	tm.copyMode()
	tm.send("H" + strings.Repeat("k", 4) + "V")
	at := tm.cursorAt()
	m.write("off", "")
	m.signal(syscall.SIGKILL)
	tm.waitFor(" workbox disconnected ")
	tm.send("kj\x15\x04")
	tm.send("y")
	tm.waitFor("✗ nothing copied, as the server does not answer")
	t.Logf("disconnected, from %v:\n%s", at, tm.screen())
	m.remove("off")
	tm.waitUntil("it to be back", func(s string) bool { return !strings.Contains(s, "disconnected") })
	tm.send("\x1b")
	tm.waitNoCopyMode()
	tm.says("back")
}

// Holding a key down on a slow connection must not pile up or lose its place.
func TestCopyModeOverASlowConnection(t *testing.T) {
	t.Parallel()
	near := copyTerm(t, 80, 25, numbered(200)...)
	near.prefix("d")
	near.waitExit()
	far := launchWith(t, options{w: 80, h: 25, runtime: slowLink(t, near.runtime(), 50*time.Millisecond)})
	far.waitFor("l200")
	far.waitPrompts(1)
	far.copyMode()
	far.send(strings.Repeat("k", 30))
	far.waitUntil("l171 at the top with the cursor", func(string) bool {
		return strings.HasPrefix(far.lines()[1], "│l171 ") && far.cursorAt() == domain.Point{X: 3, Y: 1}
	})
	far.send("vjy")
	far.typeLine("echo typed-$((1+1))") // at once, before the text is here
	far.waitCopied("71\nl17")
	far.waitFor("typed-2")
}

// The status bar names only the keys of use at the moment, and none cut off.
func TestCopyModeHintsFollowWhatTheUserDoes(t *testing.T) {
	t.Parallel()
	tm := copyTerm(t, 100, 24, "alpha", "beta", "alpha")
	ends := func(want string) {
		t.Helper()
		tm.waitUntil("the hints "+want, func(string) bool { return strings.HasSuffix(strings.TrimRight(tm.statusLine(), " "), want) })
		t.Logf("%s", tm.statusLine())
	}
	tm.copyMode()
	ends("COPY  hjkl move · v select · / search · esc leave")
	tm.send("v")
	ends("COPY  y copy · hjkl extend · esc leave")
	tm.send("v?alpha\r")
	ends("COPY  2 of 2   n next · N previous · v select · esc leave")
	tm.send("v")
	ends("COPY  2 of 2   y copy · n next · N previous · esc leave")
	tm.send("v")
	tm.resize(62, 24)
	ends("COPY  2 of 2   n next · N previous · esc leave")
	tm.resize(40, 24)
	ends("COPY  2 of 2   esc leave")
	tm.send("?nothere\r")
	ends("COPY  no matches   esc leave")
	tm.resize(100, 24)
	ends("COPY  no matches   hjkl move · v select · / search · esc leave")
}
