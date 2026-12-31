package ui

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// receiptDay is taskDay with the tasks in a job that has a receipt worth reading, and the
// Jobs tab open.
func receiptDay(t *testing.T, w, h int) (*client, domain.Job) {
	t.Helper()
	c, tasks := taskDay(t, w, h)
	for i := range tasks {
		tasks[i].State, tasks[i].Begun = domain.TaskDone, tasks[i].Given
	}
	ran := domain.CheckRun{Ended: sidebarNow, Took: 12300 * time.Millisecond, Exited: true, Output: "/state/checks/a.log"}
	failed := ran
	failed.Code = 2
	tasks[1].Check, tasks[1].Run = "sh -c 'true'"+strings.Repeat(" ", 120)+"its last run: passed, in 1s", failed
	tasks[0].Check, tasks[0].Run, tasks[0].Tries = "go test ./api/... -run 'TestExport|TestImport' -count=1 -race", ran, 1
	job := domain.Job{
		ID: 1, Name: "export", Goal: "Export it", Tasks: tasks, Frozen: []string{"e2e/**", "a/very/long/path/of/a/folder/that/does/not/fit/on/one/line/of/a/narrow/window/**"},
		Authors: domain.Authors{Criteria: domain.ByUser, Frozen: domain.ByUser},
		Criteria: []domain.Criterion{
			{CriterionSpec: domain.CriterionSpec{Name: "endpoint", Says: "GET /export returns the report as CSV", Check: "make test-export", Before: domain.BeforeFails},
				State: domain.CheckOver, Trial: failed, Run: ran},
			{CriterionSpec: domain.CriterionSpec{Name: "tests", Check: "make test"}, State: domain.CheckFailed, Failure: domain.CheckFailure{How: "with exit code 2"}, Run: failed},
		},
		Answers: []domain.Answered{{At: sidebarNow, Task: "api", Asker: "server", By: "lead", Items: []domain.AnsweredItem{
			{Text: "Which format?", Options: []string{"1. CSV", "2. JSON"}, Answer: "1. CSV"},
		}}},
	}
	c.event(domain.JobsChanged{Jobs: []domain.Job{job}})
	c.prefix('w')
	c.key(tea.Key{Code: tea.KeyTab})
	return c, job
}

func TestTheJobsTabShowsTheReceiptOfAJob(t *testing.T) {
	t.Parallel()
	c, _ := receiptDay(t, 160, 50)
	if text := c.text(); !strings.Contains(text, "r receipt") || strings.Contains(text, "Receipt of") {
		t.Fatalf("the list:\n%s", text)
	}
	c.key(tea.Key{Code: 'r', Text: "r"})
	text := c.text()
	for _, want := range []string{
		"Agents   Jobs", "Receipt of export", "by floe alone, from exit codes, what changed on disk and its own records",
		`"endpoint": passed`, "says: GET /export returns the report as CSV", "before the work: failed with exit code 2, in 12.3s, at " + sidebarNow.Local().Format("2006-01-02 15:04") + ", as it had to",
		`"tests": failed with exit code 2`, "check: go test ./api/... -run 'TestExport|TestImport' -count=1 -race",
		// The end of a line that someone made long has a mark, and cannot pass for a line of floe's.
		"  check: sh -c 'true'\n", "… its last run: passed, in 1s\n",
		"Set by the user: criteria, frozen paths", "question: Which format?", "choices: 1. CSV; 2. JSON", "answer: 1. CSV",
		"All that a check printed: floe job output export [CRITERION] [--before], or --task TASK", "r tasks", "esc close",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in:\n%s", want, text)
		}
	}
	// It is the receipt alone, and r goes back to the tasks.
	if strings.Contains(text, "Its task:") || strings.Contains(text, "r receipt") {
		t.Errorf("the list still shows:\n%s", text)
	}
	c.key(tea.Key{Code: 'r', Text: "r"})
	if text := c.text(); !strings.Contains(text, "r receipt") || strings.Contains(text, "Receipt of") {
		t.Errorf("back at the list:\n%s", text)
	}
	c.key(tea.Key{Code: 'r', Text: "r"})
	c.key(tea.Key{Code: tea.KeyEscape})
	if text := c.text(); strings.Contains(text, "Receipt of") {
		t.Errorf("after esc:\n%s", text)
	}
}

func TestAReceiptWrapsAtSpacesAndScrollsInANarrowWindow(t *testing.T) {
	t.Parallel()
	c, _ := receiptDay(t, 52, 22)
	c.key(tea.Key{Code: 'r', Text: "r"})
	first := c.text()
	// Its title and its keys are there on every page.
	paged := regexp.MustCompile(`Receipt of export, lines (\d+) to (\d+) of (\d+)\n(?s:.*)space b page   r tasks   esc close`)
	if !strings.Contains(first, "Receipt of export, lines 1 to ") {
		t.Fatalf("the first page:\n%s", first)
	}
	// Every line is read by paging on, and none of the receipt is cut.
	var all []string
	seen, last := first, ""
	for range 20 {
		at := paged.FindStringSubmatch(seen)
		if at == nil {
			t.Fatalf("a page without its title or its keys:\n%s", seen)
		}
		for _, l := range strings.Split(seen, "\n") {
			// The status bar is below it.
			if l = strings.TrimSpace(l); strings.HasPrefix(l, "shop ") || strings.HasPrefix(l, "Receipt of") || slices.Contains(all, l) {
				continue
			}
			if strings.HasSuffix(l, "…") {
				t.Errorf("a line is cut: %q", l)
			}
			all = append(all, l)
		}
		if last = at[2]; last == at[3] {
			break
		}
		c.key(tea.Key{Code: tea.KeySpace, Text: " "})
		seen = c.text()
	}
	if at := paged.FindStringSubmatch(seen); at == nil || at[2] != at[3] {
		t.Errorf("it does not end:\n%s", seen)
	}
	// Lines break at spaces, so a flag keeps its hyphen. Only a word that is longer than a
	// line is cut, where the line ends. Each further row has a mark.
	lines := strings.Join(all, "\n")
	spaced, joined := strings.ReplaceAll(lines, "\n… ", " "), strings.ReplaceAll(lines, "\n… ", "")
	for _, want := range []string{
		"check: go test ./api/... -run 'TestExport|TestImport' -count=1 -race", "before the work: failed with exit code 2, in 12.3s, at " + sidebarNow.Local().Format("2006-01-02 15:04") + ", as it had to",
		`task "api": "server" asked, "lead" answered`, "floe job output export [CRITERION] [--before], or --task TASK",
	} {
		if !strings.Contains(spaced, want) {
			t.Errorf("no %q in all of it:\n%s", want, lines)
		}
	}
	if !strings.Contains(joined, "a/very/long/path/of/a/folder/that/does/not/fit/on/one/line/of/a/narrow/window/**") || strings.Contains(lines, "-\n") {
		t.Errorf("a long word, or a hyphen:\n%s", lines)
	}
	for range 20 {
		c.key(tea.Key{Code: 'b', Text: "b"})
	}
	if back := c.text(); back != first {
		t.Errorf("back at the top:\n%s\nwant:\n%s", back, first)
	}
	c.key(tea.Key{Code: 'j', Text: "j"})
	if down := c.text(); !strings.Contains(down, "Receipt of export, lines 2 to ") {
		t.Errorf("a line down:\n%s", down)
	}
}

func TestWordsAreWrappedAtSpacesOnly(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"git cat-file -e a:b":      "git cat-file|-e a:b",
		"a  b":                     "a  b",
		"one\ntwo three four five": "one|two three|four five",
		"abcdefghijklmnopqrstuvwx": "abcdefghijkl|mnopqrstuvwx",
		"x abcdefghijklmnopq yz":   "x|abcdefghijkl|mnopq yz",
		"":                         "",
	} {
		if got := strings.Join(wrapWords(text, 12), "|"); got != want {
			t.Errorf("%q wraps as %q, want %q", text, got, want)
		}
	}
}
