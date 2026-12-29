package e2e

import (
	"fmt"
	"image/color"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/theme"
)

// marked are the columns of a row that a search highlights: those of the match
// with the cursor, and the others.
func (tm *term) marked(th theme.Theme, y int) (current, others []int) {
	for x := range tm.emu.Width() {
		switch bg := tm.bgAt(x, y); {
		case sameColor(bg, th.Warn):
			current = append(current, x)
		case sameColor(bg, th.MatchBg):
			others = append(others, x)
		}
	}
	return current, others
}

func (tm *term) waitMarked(name string, y int, current, others []int) {
	tm.t.Helper()
	th, _ := theme.Lookup(name)
	tm.waitUntil(fmt.Sprintf("row %d to have the match at %v and others at %v", y, current, others), func(string) bool {
		a, b := tm.marked(th, y)
		return fmt.Sprint(a, b) == fmt.Sprint(current, others)
	})
}

func columns(from, to int) []int {
	var out []int
	for x := from; x <= to; x++ {
		out = append(out, x)
	}
	return out
}

func (tm *term) waitCount(count string) {
	tm.t.Helper()
	tm.waitUntil("the count "+count, func(string) bool { return strings.Contains(tm.statusLine(), " "+count+" ") })
}

func TestSearchFromThePrefix(t *testing.T) {
	t.Parallel()
	lines := numbered(100)
	lines[9], lines[49], lines[97] = "an Error here", "error, error", "no ERRORS"
	tm := copyTerm(t, 100, 25, lines...)
	tm.prefix("/")
	tm.waitFor("Search up")
	t.Logf("the prompt:\n%s", tm.screen())
	tm.send("err")
	tm.waitCount("4 of 4")
	tm.waitMarked("violet", 19, columns(4, 6), nil)
	t.Logf("typed:\n%s", tm.screen())
	tm.send("\r")
	tm.waitFor("COPY")
	tm.waitCount("4 of 4")
	tm.waitCursor(4, 19)
	t.Logf("kept:\n%s", tm.screen())
	tm.send("n")
	tm.waitCount("3 of 4")
	tm.waitUntil("both matches of l50", func(string) bool { return strings.HasPrefix(tm.lines()[tm.cursorAt().Y], "│error, error") })
	y := tm.cursorAt().Y
	tm.waitMarked("violet", y, columns(8, 10), columns(1, 3))
	if y < 5 || y > 18 {
		t.Errorf("the match is on row %d, with little around it", y)
	}
	tm.send("nn")
	tm.waitCount("1 of 4")
	tm.waitFor("│an Error here")
	tm.send("n") // round to the newest
	tm.waitCount("4 of 4")
	tm.send("N")
	tm.waitCount("1 of 4")

	// With a capital, only that.
	tm.send("/Err")
	tm.waitCount("1 of 1")
	tm.send("x")
	tm.waitFor("✗ no matches")
	t.Logf("nothing found:\n%s", tm.screen())
	tm.send("\x1b")
	tm.waitCount("1 of 4")
	tm.send("\x1b")
	tm.waitNoCopyMode()
	tm.typeLine("echo typed-$((1+1))")
	tm.waitFor("typed-2")
}

// Everything is typed at once, before the server can have searched.
func TestTypingAheadOfASearch(t *testing.T) {
	t.Parallel()
	for name, delay := range map[string]time.Duration{"here": 0, "over a slow connection": 50 * time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			lines := numbered(200)
			lines[29], lines[59] = "first needle", "second needle"
			tm := copyTerm(t, 80, 25, lines...)
			if delay > 0 {
				tm.prefix("d")
				tm.waitExit()
				tm = launchWith(t, options{w: 80, h: 25, runtime: slowLink(t, tm.runtime(), delay)})
				tm.waitFor("l200")
				tm.waitPrompts(1)
			}
			tm.copyMode()
			tm.send("?needle\rn0ve?econd\ryecho typed-$((1+1))\r")
			tm.waitCopied("first needle\n" + strings.Join(numbered(59)[30:], "\n") + "\nse")
			tm.waitFor("typed-2")
			tm.waitNoCopyMode()
		})
	}
}

func TestSearchFindsWideCharacters(t *testing.T) {
	t.Parallel()
	tm := copyTerm(t, 80, 24, "日本語a語 end", "再び日本語")
	tm.copyMode()
	tm.send("g/本語")
	tm.waitCount("1 of 2")
	// The test's terminal only colors the left halves.
	tm.waitMarked("violet", 1, []int{3, 5}, nil)
	tm.waitMarked("violet", 2, nil, []int{7, 9})
	tm.send("\rn")
	tm.waitCount("2 of 2")
	tm.waitCursor(7, 2)
	tm.send("ve")
	tm.send("y")
	tm.waitCopied("本語")
	if got := tm.lines(); !strings.HasPrefix(got[1], "│日本語a語 end") || !strings.HasPrefix(got[2], "│再び日本語 ") {
		t.Errorf("the highlight changed the text:\n%s", tm.screen())
	}
}

func TestSearchExtendsASelection(t *testing.T) {
	t.Parallel()
	tm := copyTerm(t, 80, 24, "alpha beta gamma", "delta beta end")
	tm.copyMode()
	tm.send("kk0v/beta\rn")
	tm.waitCount("2 of 2")
	tm.waitLit(1, 1, 78) // the match on the way is selected too
	tm.waitLit(2, 1, 6)
	tm.waitMarked("violet", 2, columns(7, 10), nil)
	tm.send("y")
	tm.waitCopied("alpha beta gamma\ndelta b")
}

func TestMatchesStayAndGrowWhileTheProgramPrints(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 25)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	cue := printsOnCue(t, tm, 300)
	tm.copyMode()
	tm.send("?1042\r")
	tm.waitCount("1 of 1")
	cue()
	tm.waitUntil("300 more lines below", func(s string) bool { return strings.Contains(s, "↑ 3") })
	tm.waitCount("1 of 1")
	if after := tm.lines()[tm.cursorAt().Y]; !strings.HasPrefix(after, "│1042 ") {
		t.Errorf("the cursor is on %q", after)
	}
	tm.send("/tick-\r")
	tm.waitUntil("the first tick", func(string) bool { return strings.Contains(tm.lines()[tm.cursorAt().Y], "tick-1 ") })
}

// New text is highlighted and counted while the cursor stays where it is.
func TestNewMatchesAreCounted(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("clear; echo needle; read x; printf 'two needles\\nneedle\\n'; read x")
	tm.waitUntil("the text", func(string) bool { return strings.HasPrefix(tm.lines()[1], "│needle") })
	tm.copyMode()
	tm.send("?needle\r")
	tm.waitCount("1 of 1")
	tm.mustFloe("send-keys", "-t", "1:1", "enter")
	tm.waitUntil("three matches", func(string) bool { return strings.Contains(tm.statusLine(), "1 of 3") })
	tm.waitMarked("violet", 3, nil, columns(5, 10))
}

func TestSearchInSmallTerminals(t *testing.T) {
	t.Parallel()
	lines := numbered(60)
	lines[29] = "a needle in it"
	tm := copyTerm(t, 80, 25, lines...)
	tm.copyMode()
	tm.send("?needle")
	for _, size := range [][2]int{{80, 25}, {40, 12}, {24, 6}, {14, 5}, {100, 30}} {
		tm.resize(size[0], size[1])
		tm.waitUntil(fmt.Sprintf("the match and the prompt at %v", size), func(s string) bool {
			rows := tm.lines()
			return len(rows) == size[1] && strings.HasSuffix(rows[0], "╮") && strings.Contains(s, "│a needle") && strings.Contains(rows[size[1]-1], "needle")
		})
		t.Logf("%v:\n%s", size, tm.screen())
	}
	tm.send("\r")
	for _, size := range [][2]int{{40, 12}, {24, 6}} {
		tm.resize(size[0], size[1])
		tm.waitUntil(fmt.Sprintf("the count at %v", size), func(string) bool {
			rows := tm.lines()
			return len(rows) == size[1] && strings.Contains(rows[size[1]-1], "COPY  1 of 1")
		})
		t.Logf("kept, %v:\n%s", size, tm.screen())
	}
	tm.send("?x")
	tm.waitUntil("the search to come to nothing", func(string) bool {
		row := tm.lines()[5]
		return strings.HasPrefix(row, "x ") && strings.Contains(row, "✗ no matches")
	})
	tm.resize(5, 24)
	tm.waitUntil("copy mode to end", func(string) bool { return strings.Contains(tm.lines()[23], "✗") })
	tm.resize(80, 24)
	tm.waitFor("− □ ×")
	tm.typeLine("echo typed-$((1+1))")
	tm.waitFor("typed-2")
}

func TestSearchCoversTheScreenOfAFullScreenProgram(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("seq 1 200; seq 1 200 | less")
	tm.waitUntil("less to show the start", func(string) bool { return strings.HasPrefix(tm.lines()[1], "│1 ") })
	tm.copyMode()
	tm.send("g/20\r")
	tm.waitCount("1 of 1")
	tm.waitCursor(1, 20)
	tm.send("n")
	tm.waitCount("1 of 1")
}

func TestSearchBesideTheSidebarInALightTheme(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 120, h: 25, sidebar: true, background: color.White})
	tm.waitFor(" 1 sh ")
	tm.accentIs("the light theme", latte)
	tm.waitPrompts(1)
	// One program does it all and stays: floe drops the agent, and its sidebar, whenever
	// it sees the shell in front, as it is between two commands.
	tm.typeLine(`sh -c '` + binary + ` agent report working --kind claude; clear; echo al""pha beta; echo al""pha; exec cat'`)
	tm.waitUntil("the sidebar", func(string) bool { x, _, ok := tm.locate("alpha beta"); return ok && x > 10 })
	x, y := tm.find("alpha beta")
	tm.prefix("/")
	tm.waitFor("Search up")
	tm.send("alpha")
	tm.waitCount("2 of 2")
	tm.waitMarked("catppuccin-latte", y, nil, columns(x, x+4))
	tm.waitMarked("catppuccin-latte", y+1, columns(x, x+4), nil)
	t.Logf("beside the sidebar:\n%s", tm.screen())
}

func TestCustomSearchBindings(t *testing.T) {
	t.Parallel()
	config := t.TempDir()
	writeKeybinds(t, config, "bind f search\nbind --copy s search-back\nbind --copy m next-match\n")
	tm := launchWith(t, options{w: 100, h: 24, config: config})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	textIn(t, tm, "one", "one")
	tm.prefix("f")
	tm.waitFor("Search up")
	tm.send("one\r")
	tm.waitCount("2 of 2")
	tm.send("m")
	tm.waitCount("1 of 2")
	tm.send("s")
	tm.waitFor("Search up")
}

func TestSearchOnAnotherMachine(t *testing.T) {
	t.Parallel()
	m := newFarMachine(t, binary)
	tm := m.openHere(options{w: 120, h: 25}, "workbox")
	tm.openList()
	tm.row("workbox", "connected")
	tm.send("j\r")
	tm.waitBar("  workbox  1 ")
	tm.waitPrompts(1)
	lines := numbered(60)
	lines[9], lines[54] = "far needle", "near needle"
	textIn(t, tm, lines...)
	tm.prefix("/")
	tm.waitFor("Search up")
	tm.send("needle\rn")
	tm.waitCount("1 of 2")
	tm.waitFor("│far needle")
	at := tm.cursorAt()

	m.write("off", "")
	m.signal(syscall.SIGKILL)
	tm.waitFor(" workbox disconnected ")
	tm.send("n")
	tm.waitFor("✗ no search, as the server does not answer")
	tm.send("/far")
	tm.waitFor("✗ lost the connection to the floe server")
	t.Logf("disconnected:\n%s", tm.screen())
	tm.send("\x1b")
	tm.waitUntil("the cursor to be back", func(string) bool { return tm.cursorAt() == at })
	m.remove("off")
	tm.waitUntil("it to be back", func(s string) bool { return !strings.Contains(s, "disconnected") })
	tm.send("\x1b")
	tm.waitNoCopyMode()
	tm.says("back")
}

// The cursor of the outer terminal is in the prompt while one types there.
func TestTheSearchPromptHasTheCursor(t *testing.T) {
	t.Parallel()
	tm := copyTerm(t, 80, 24, "text")
	tm.copyMode()
	tm.send("/te")
	tm.waitCount("1 of 1")
	tm.waitCursor(column(tm.lines()[23], " te")+3, 23)
	tm.send("\x7f\x7f")
	tm.waitUntil("no highlight", func(string) bool {
		th, _ := theme.Lookup("violet")
		current, others := tm.marked(th, 1)
		return len(current)+len(others) == 0
	})
	tm.send("\r") // nothing to look for: as escape
	tm.waitUntil("the cursor back at the prompt of the shell", func(string) bool { return tm.cursorAt() == domain.Point{X: 3, Y: 2} })
	tm.waitFor("COPY")
}
