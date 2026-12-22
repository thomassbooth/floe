package terminal

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/vt"
)

func TestRepeater(t *testing.T) {
	const w, h = 12, 3
	for _, tc := range []struct {
		name, output, want string
	}{
		{"ascii", "ab\x1b[3b", "abbbb"},
		{"line", "t─\x1b[3b", "t────"},
		{"wide", "t世\x1b[2b", "t世世世"},
		{"no count", "─\x1b[b", "──"},
		{"count of zero", "─\x1b[0b", "──"},
		{"text after", "─\x1b[2bx", "───x"},
		{"several", "─\x1b[2b=\x1b[2b", "───==="},
		{"wraps at the edge", "abcdefghijk─\x1b[3b", "abcdefghijk─\n───"},
		{"line drawing", "\x1b(0tq\x1b[3b", "├────"},
		{"only the base of a cluster", "e\u0301\x1b[2b", "e\u0301ee"},
		{"nothing before", "\x1b[3bx", "x"},
		{"after a color", "─\x1b[31m\x1b[3bx", "─x"},
		{"after a new line", "─\r\n\x1b[3bx", "─\nx"},
		{"after a repeat", "─\x1b[2b\x1b[2bx", "───x"},
		{"huge count", "─\x1b[999999999b", strings.TrimSuffix(strings.Repeat(strings.Repeat("─", w)+"\n", h-1), "\n") + "\n─"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			emu := vt.NewEmulator(w, h)
			r := newRepeater(emu)
			for rest := []byte(tc.output); len(rest) > 0; {
				rest = r.write(rest)
			}
			rows := strings.Split(emu.String(), "\n")
			for i, row := range rows {
				rows[i] = strings.TrimRight(row, " \r")
			}
			if got := strings.TrimRight(strings.Join(rows, "\n"), "\n"); got != tc.want {
				t.Errorf("%q shows %q, want %q", tc.output, got, tc.want)
			}
		})
	}
}

// A read can end anywhere, even inside a character or the sequence.
func TestRepeaterAcrossReads(t *testing.T) {
	const output = "t─\x1b[3b"
	for cut := 1; cut < len(output); cut++ {
		emu := vt.NewEmulator(12, 1)
		r := newRepeater(emu)
		for _, read := range []string{output[:cut], output[cut:]} {
			for rest := []byte(read); len(rest) > 0; {
				rest = r.write(rest)
			}
		}
		if got := strings.TrimRight(emu.String(), " \r\n"); got != "t────" {
			t.Errorf("cut at byte %d shows %q", cut, got)
		}
	}
}
