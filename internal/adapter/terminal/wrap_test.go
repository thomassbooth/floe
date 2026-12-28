package terminal

import (
	"strings"
	"testing"

	"charm.land/cvt"
	uv "github.com/charmbracelet/ultraviolet"
)

func TestTextWrapsAtTheMargin(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		w, h         int
		output, want string
		cursor       uv.Position
		history      int
	}{
		{"narrow", 6, 3, "abcdefgh", "abcdef\ngh", uv.Pos(2, 1), 0},
		{"narrow, up to the margin", 6, 3, "abcdef", "abcdef", uv.Pos(5, 0), 0},
		{"narrow, no autowrap", 6, 3, "\x1b[?7labcdefgh", "abcdeh", uv.Pos(5, 0), 0},
		{"wide, up to the margin", 6, 3, "あいう", "あいう", uv.Pos(4, 0), 0},
		{"wide, ending at the margin", 6, 3, "あいうえ", "あいう\nえ", uv.Pos(2, 1), 0},
		{"wide, one column left over", 7, 3, "あいうえ", "あいう\nえ", uv.Pos(2, 1), 0},
		{"wide after narrow", 6, 3, "xあいうえ", "xあい\nうえ", uv.Pos(4, 1), 0},
		{"narrow after wide", 6, 3, "あいうx", "あいう\nx", uv.Pos(1, 1), 0},
		{"wide after a full narrow row", 6, 3, "abcdefあ", "abcdef\nあ", uv.Pos(2, 1), 0},
		{"color at the margin", 6, 3, "あいう\x1b[31mえ", "あいう\nえ", uv.Pos(2, 1), 0},
		{"new line at the margin", 6, 3, "あいう\r\nえ", "あいう\nえ", uv.Pos(2, 1), 0},
		{"back to the start at the margin", 6, 3, "あいう\rえ", "えいう", uv.Pos(2, 0), 0},
		{"emoji of several characters", 5, 3, "👩\u200d💻👩\u200d💻👩\u200d💻", "👩\u200d💻👩\u200d💻\n👩\u200d💻", uv.Pos(2, 1), 0},
		{"repeated", 6, 3, "あ\x1b[3b", "あああ\nあ", uv.Pos(2, 1), 0},
		{"at the bottom, ending at the margin", 6, 2, "1\r\nあいうえ", "あいう\nえ", uv.Pos(2, 1), 1},
		{"at the bottom, one column left over", 7, 2, "1\r\nあいうえ", "あいう\nえ", uv.Pos(2, 1), 1},
		{"no autowrap, ending at the margin", 6, 3, "\x1b[?7lあいうえ", "あいえ", uv.Pos(5, 0), 0},
		{"no autowrap, one column left over", 7, 3, "\x1b[?7labcdeあいう", "abcdeう", uv.Pos(6, 0), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// All at once, and as if each byte were a read of its own. A
			// cluster of several characters does not survive the latter.
			reads := [][]string{{tc.output}}
			if !strings.Contains(tc.output, "\u200d") {
				var bytes []string
				for i := range len(tc.output) {
					bytes = append(bytes, tc.output[i:i+1])
				}
				reads = append(reads, bytes)
			}
			for _, reads := range reads {
				emu := cvt.NewEmulator(tc.w, tc.h)
				r := newRepeater(emu)
				for _, read := range reads {
					for rest := []byte(read); len(rest) > 0; {
						rest = r.write(rest)
					}
				}
				rows := strings.Split(emu.String(), "\n")
				for i, row := range rows {
					rows[i] = strings.TrimRight(row, " \r")
				}
				if got := strings.TrimRight(strings.Join(rows, "\n"), "\n"); got != tc.want {
					t.Errorf("in %d reads: shows\n%s\nwant\n%s", len(reads), got, tc.want)
				}
				if got := emu.CursorPosition(); got != tc.cursor {
					t.Errorf("in %d reads: cursor at %v, want %v", len(reads), got, tc.cursor)
				}
				if got := emu.ScrollbackLen(); got != tc.history {
					t.Errorf("in %d reads: %d lines of history, want %d", len(reads), got, tc.history)
				}
			}
		})
	}
}
