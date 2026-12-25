package e2e

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const kana = "あいうえおかきくけこさしすせそたちつてとなにぬねのはひふへほまみむめもやゆよらりるれろわをん"

// rowsOf cuts text into rows after the given numbers of characters.
func rowsOf(text string, counts ...int) []string {
	chars := []rune(text)
	var rows []string
	for _, n := range counts {
		rows = append(rows, string(chars[:n]))
		chars = chars[n:]
	}
	return append(rows, string(chars))
}

// contentRows returns the rows inside a window that fills the screen.
func (tm *term) contentRows() []string {
	rows := tm.lines()
	for i, row := range rows {
		rows[i] = strings.TrimRight(strings.Trim(row, "│"), " ")
	}
	return rows
}

// waitRows waits until want are rows of the window, one below the other.
func (tm *term) waitRows(want []string) {
	tm.t.Helper()
	tm.waitUntil("the rows\n"+strings.Join(want, "\n")+"\n", func(string) bool {
		rows := tm.contentRows()
		for i := range rows {
			if len(rows)-i >= len(want) && slices.Equal(rows[i:i+len(want)], want) {
				return true
			}
		}
		return false
	})
}

func TestWideTextWrapsWithoutLosingCharacters(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		w, h       int
		start, end string
		text       string
		want       []string
	}{
		// The frame takes two columns, so windows are 38 and 39 wide.
		{name: "ends at the edge", w: 40, h: 12, text: kana, want: rowsOf(kana, 19, 19)},
		{name: "one column left over", w: 41, h: 12, text: kana, want: rowsOf(kana, 19, 19)},
		{name: "ends at the edge after a letter", w: 41, h: 12, text: "x" + kana, want: rowsOf("x"+kana, 20, 19)},
		{name: "one column left over after a letter", w: 40, h: 12, text: "x" + kana, want: rowsOf("x"+kana, 19, 19)},
		{name: "emoji", w: 40, h: 12, text: strings.Repeat("🎉", 25), want: rowsOf(strings.Repeat("🎉", 25), 19)},
		{name: "scrolls at the bottom", w: 40, h: 8, start: "1\n2\n3\n4\n5\n6\n7\n", text: "x" + kana, want: rowsOf("x"+kana, 19, 19)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tm := launch(t, tc.w, tc.h)
			tm.waitPrompts(1)
			file := filepath.Join(t.TempDir(), "t")
			if err := os.WriteFile(file, []byte(tc.start+tc.text+"\nend\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			tm.typeLine("clear; cat " + file)
			want := append(slices.Clone(tc.want), "end")
			tm.waitRows(want)
			if out := tm.mustFloe("read", "-t", "1:1"); !strings.Contains(out, strings.Join(want, "\n")) {
				t.Errorf("floe read says\n%s\nwant the rows\n%s", out, strings.Join(want, "\n"))
			}
		})
	}
}

func TestWideTextWrapsAsItIsTyped(t *testing.T) {
	t.Parallel()
	for _, w := range []int{40, 41} {
		tm := launch(t, w, 12)
		tm.waitPrompts(1)
		tm.typeLine("clear; stty -icanon; cat > /dev/null")
		tm.waitUntil("a clear screen", func(s string) bool { return !strings.Contains(s, "$") })
		// Each comes back in a write of its own.
		for _, c := range kana {
			tm.send(string(c))
			tm.waitFor(string(c))
		}
		tm.waitRows(rowsOf(kana, 19, 19))
	}
}
