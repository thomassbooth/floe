package e2e

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const threeTasks = `job: NAME
goal: People can download any report
tasks:
  parser:
    agent: WORKER
    prompt: Read the tables
  writer:
    agent: WORKER
    prompt: Write the rows
  docs:
    agent: WORKER
    prompt: Say how
`

// quietAgent writes a script that plays an agent which shows nothing of what it is told.
func quietAgent(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "quiet-agent")
	writeProgram(t, path, `stty -echo
"$FLOE_BIN" agent report idle --kind fake
echo "agent ready"
while IFS= read -r line; do :; done
`)
	return path
}

func (tm *term) applyJob(name, text, worker string) {
	tm.t.Helper()
	if r := tm.floe("", "job", "apply", jobFile(tm.t, text, "NAME", name, "WORKER", worker)); r.code != 0 {
		tm.t.Fatalf("apply: %+v", r)
	}
}

// waitTiled waits for the three windows of a job, numbered from first on, to share a
// screen of 120 by 30: one in the left half and two in the right.
func (tm *term) waitTiled(first int) {
	tm.t.Helper()
	for i, tile := range []struct {
		x, y int
		name string
	}{{0, 0, "parser"}, {60, 0, "writer"}, {60, 14, "docs"}} {
		// With room for the mark of its agent between the two.
		title := regexp.MustCompile(fmt.Sprintf(`^.. %d (\S )?%s `, first+i, tile.name))
		tm.waitUntil(fmt.Sprintf("window %d at (%d,%d)", first+i, tile.x, tile.y), func(string) bool {
			line := []rune(tm.lines()[tile.y])
			return len(line) > tile.x && title.MatchString(string(line[tile.x:]))
		})
	}
	tm.waitCell(60, 0, "┬")
	tm.waitCell(60, 14, "├")
	tm.waitUntil("the three to be ready", func(s string) bool { return strings.Count(s, "agent ready") == 3 })
}

func TestJobPageHasTheAgentsTiledAndLeavesTheUsersPageAlone(t *testing.T) {
	t.Parallel()
	tm := launch(t, 120, 30)
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitPrompts(2)
	tm.typeLine("clear; echo mine-$((40+2))")
	tm.waitFor("mine-42")
	tm.waitPrompts(2)
	tm.waitPages("1  2")
	before := tm.lines()

	tm.applyJob("export", threeTasks, quietAgent(t))
	tm.waitPages("1  2  │  3 4 5")
	if now := tm.lines(); strings.Join(now[:29], "\n") != strings.Join(before[:29], "\n") {
		t.Errorf("the user's page was\n%s\nand is\n%s", strings.Join(before, "\n"), strings.Join(now, "\n"))
	}
	if !tm.hasFocus(2) {
		t.Errorf("window 2 should have kept focus:\n%s", tm.screen())
	}
	tm.typeLine("echo still-$((40+2))")
	tm.waitFor("still-42")

	tm.prefix(">")
	tm.waitPages("1 2  │  3  4  5")
	tm.waitTiled(3)
	t.Logf("the job's page:\n%s", tm.screen())
	if !tm.hasFocus(3) {
		t.Errorf("the first of the job's windows should have focus:\n%s", tm.screen())
	}

	// Another job, applied while this page is on screen, leaves it as it is too.
	tm.applyJob("import", threeTasks, quietAgent(t))
	tm.waitPages("1 2  │  3  4  5  │  6 7 8")
	tm.waitTiled(3)
	tm.prefix(">")
	tm.waitPages("1 2  │  3 4 5  │  6  7  8")
	tm.waitTiled(6)
}

func TestJobPageIsNotThatOfTheLeader(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitPrompts(1)
	tm.applyJob("export", strings.Replace(threeTasks, "tasks:", "leader: WORKER\ntasks:", 1), quietAgent(t))
	tm.waitPages("1  2  │  3 4 5")
	tm.prefix("=")
	tm.waitFor("─ 2 export ")
	tm.waitCell(50, 0, "┬")
	tm.waitCell(50, 15, "│")
	tm.mustFloe("focus-window", "-t", "docs")
	tm.waitUntil("the page of docs", func(string) bool { return strings.Contains(tm.statusLine(), "1 2  │  3  4  5") })
}

func TestJobPageTakesTasksAddedLaterAlsoAfterARestart(t *testing.T) {
	t.Parallel()
	o := options{w: 120, h: 30, state: t.TempDir(), runtime: runtimeDir(t)}
	tm := launchWith(t, o)
	tm.waitPrompts(1)
	worker := quietAgent(t)
	two, _, _ := strings.Cut(threeTasks, "  docs:")
	tm.applyJob("export", two, worker)
	tm.waitPages("1  │  2 3")
	tm.killServer()
	tm.waitExit()

	again := launchWith(t, o)
	again.waitPages("1  │  2 3")
	more := two + "  docs:\n    agent: WORKER\n    prompt: Say how\n"
	again.applyJob("export", more, worker)
	again.waitPages("1  │  2 3 4")
	again.prefix(">")
	again.waitCell(60, 0, "┬")
	again.waitCell(60, 14, "├")
}

// pagesOf returns the page of each window by its target, as floe lists them.
func (tm *term) pagesOf() map[string]int {
	tm.t.Helper()
	var listed []struct {
		Target string
		Page   int
	}
	if err := json.Unmarshal([]byte(tm.mustFloe("agent", "list", "--all", "--json")), &listed); err != nil {
		tm.t.Fatal(err)
	}
	pages := map[string]int{}
	for _, w := range listed {
		pages[w.Target] = w.Page
	}
	return pages
}

func TestPagesFromTheCommandLine(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitPrompts(1)
	var opened struct{ Page int }
	if err := json.Unmarshal([]byte(tm.mustFloe("new-window", "--new-page", "--no-focus", "--json")), &opened); err != nil {
		t.Fatal(err)
	}
	tm.waitPages("1  │  2")
	if p := tm.pagesOf(); p["1:1"] != 1 || p["1:2"] != 2 || opened.Page != 2 {
		t.Fatalf("the pages are %v, and the window opened on %d", p, opened.Page)
	}
	tm.mustFloe("next-page")
	tm.waitUntil("window 2 to have focus", func(string) bool { return tm.hasFocus(2) })
	tm.mustFloe("prev-page")
	tm.waitUntil("window 1 to have focus", func(string) bool { return tm.hasFocus(1) })
	tm.waitPages("1  │  2")
	tm.mustFloe("new-window", "--new-page")
	tm.waitPages("1  │  2  │  3")
	tm.mustFloe("move-to-page", "-t", "1:2", "1")
	tm.waitPages("1 2  │  3")
	if r := tm.floeIn(1, "move-to-page", "3"); r.code != 0 {
		t.Fatalf("from window 1: %+v", r)
	}
	tm.waitPages("2  │  1  3")
	tm.mustFloe("to-next-page", "-t", "1:2")
	tm.waitPages("1  2  3")
	tm.mustFloe("to-new-page", "-t", "1:2")
	tm.waitPages("1  3  │  2")

	tm.mustFloe("new", "-d", "-s", "work")
	tm.expectExit(1, "1:2 and work:1 are in different sessions", "move-to-page", "-t", "1:2", "work:1")
	tm.expectExit(2, "WINDOW", "move-to-page")
	tm.expectExit(2, "flag provided but not defined: -new-page", "split-right", "--new-page")
}
