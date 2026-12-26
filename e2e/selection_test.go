package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// printed runs clear and then has line on the first row, which starts at
// column 1.
func printed(t *testing.T, line string) *term {
	t.Helper()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	file := filepath.Join(t.TempDir(), "text")
	if err := os.WriteFile(file, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tm.typeLine("clear; cat " + file)
	tm.waitFor("│" + line)
	tm.waitUntil("the prompt", func(string) bool { return strings.HasPrefix(tm.lines()[2], "│$ ") })
	return tm
}

func (tm *term) highlighted(x int) bool { return sameColor(tm.bgAt(x, 1), violet) }

func TestSelectingWideCharactersKeepsThemOnTheScreen(t *testing.T) {
	t.Parallel()
	// The characters start at columns 1, 3, 5, then a at 7 and 語 at 8.
	const line = "日本語a語 end"
	for _, tt := range []struct {
		name     string
		from, to int
		want     string
		lit      []int
	}{
		{"whole characters", 1, 6, "日本語", []int{1, 3, 5}},
		{"from the right half of one to the left half of another", 4, 8, "本語a語", []int{3, 5, 7, 8}},
		{"backwards", 8, 4, "本語a語", []int{3, 5, 7, 8}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tm := printed(t, line)
			tm.drag(tt.from, 1, tt.to, 1)
			tm.waitCopied(tt.want)
			tm.waitFor(fmt.Sprintf("✓ copied %d characters", len([]rune(tt.want))))
			if got := tm.lines()[1]; !strings.HasPrefix(got, "│"+line) {
				t.Errorf("the selection changed the text on the screen: %q", got)
			}
			var lit []int
			for _, x := range []int{1, 3, 5, 7, 8, 10, 11} {
				if tm.highlighted(x) {
					lit = append(lit, x)
				}
			}
			if fmt.Sprint(lit) != fmt.Sprint(tt.lit) {
				t.Errorf("highlighted columns %v, want %v", lit, tt.lit)
			}
		})
	}
}

func TestDoubleClickSelectsAWordOfWideCharacters(t *testing.T) {
	t.Parallel()
	for _, x := range []int{5, 6, 7, 8} { // both halves of 日 and 本
		tm := printed(t, "one 日本語.txt two")
		tm.click(x, 1)
		tm.click(x, 1)
		tm.waitCopied("日本語.txt")
	}
}

func TestDraggingAfterADoubleClickSelectsWholeWords(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		to   int
		want string
	}{
		{"a slip within the word", 9, "second"},
		{"on into the next word", 14, "second third"},
		{"back into the word before", 3, "first second"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tm := printed(t, "first second third fourth")
			tm.click(8, 1)
			tm.drag(8, 1, tt.to, 1)
			tm.waitFor("✓ copied")
			if got := tm.copied(); got != tt.want {
				t.Fatalf("copied %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSelectionInHistoryOutlivesNewOutput(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	start := filepath.Join(t.TempDir(), "go")
	tm.typeLine(fmt.Sprintf("clear; seq 1001 1060; (while [ ! -e %s ]; do sleep 0.02; done; for i in $(seq 1 20); do echo tick-$i; sleep 0.02; done) & echo ready", start))
	tm.waitFor("│ready ")
	for range 5 {
		tm.wheel(20, 10, true)
	}
	tm.waitFor("↑ 15")
	line := strings.TrimRight(strings.Trim(tm.lines()[5], "│"), " ")

	tm.press(1, 5)
	tm.moveTo(3, 5)
	tm.waitUntil("the highlight", func(string) bool { return sameColor(tm.bgAt(2, 5), violet) })
	if err := os.WriteFile(start, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	tm.waitFor("↑ 35")
	if !sameColor(tm.bgAt(2, 5), violet) {
		t.Fatalf("new output dropped the selection:\n%s", tm.screen())
	}
	tm.moveTo(4, 5)
	tm.release(4, 5)
	tm.waitCopied(line)
}
