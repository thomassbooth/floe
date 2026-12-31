package terminal

import (
	"math/rand/v2"
	"strings"
	"testing"

	"charm.land/cvt"
)

func TestRepeater(t *testing.T) {
	t.Parallel()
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
			emu := cvt.NewEmulator(w, h)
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
	t.Parallel()
	const output = "t─\x1b[3b"
	for cut := 1; cut < len(output); cut++ {
		emu := cvt.NewEmulator(12, 1)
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

// Writing in pieces shows what writing all at once does.
func TestRepeaterCutsOutputWhereItDoesNotShow(t *testing.T) {
	t.Parallel()
	parts := []string{
		"a", "hello world", " ", "\r\n", "\t", "\b", "─│┌", "世界", "e\u0301", "👩\u200d💻", "🇬🇧", "1\ufe0f\u20e3",
		"\x1b[31m", "\x1b[1;38;2;10;200;30m", "\x1b[0m", "\x1b[2;3H", "\x1b[K", "\x1b[2J", "\x1b[?1049h", "\x1b[?1049l",
		"\x1b]2;a title ✳ of some length\x07", "\x1b]8;;https://example.com/a/long/path\x1b\\", "\x1b]8;;\x1b\\",
		"\x1b(0", "\x1b(B", "\x1bP+q544e;524742\x1b\\", "\x1b7", "\x1b8", "\xff",
	}
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		var b strings.Builder
		for range 40 {
			b.WriteString(parts[rnd.IntN(len(parts))])
		}
		output := b.String()

		want, got := cvt.NewEmulator(20, 5), cvt.NewEmulator(20, 5)
		_, _ = want.WriteString(output)
		r := newRepeater(got)
		for rest := []byte(output); len(rest) > 0; {
			rest = r.write(rest)
		}
		if got.Render() != want.Render() || got.CursorPosition() != want.CursorPosition() || got.ScrollbackLen() != want.ScrollbackLen() {
			t.Fatalf("%q in pieces shows\n%q, want\n%q", output, got.Render(), want.Render())
		}
	}
}

// Output that begins a sequence by mistake is not kept back for long, and what
// comes after it shows as if it had been written at once.
func TestRepeaterLetsGoOfASequenceWithoutAnEnd(t *testing.T) {
	t.Parallel()
	output := "\x1b[" + strings.Repeat("12\n", 5000)
	want, got := cvt.NewEmulator(20, 5), cvt.NewEmulator(20, 5)
	r := newRepeater(got)
	write := func(s string) {
		_, _ = want.WriteString(s)
		for rest := []byte(s); len(rest) > 0; {
			rest = r.write(rest)
		}
	}
	write(output)
	if len(r.unfinished) > maxHeld+longPiece {
		t.Errorf("it keeps %d bytes", len(r.unfinished))
	}
	write("mend\x1b[31mred")
	if got.Render() != want.Render() || got.ScrollbackLen() != want.ScrollbackLen() {
		t.Errorf("it shows %q with %d lines above, want %q with %d", got.Render(), got.ScrollbackLen(), want.Render(), want.ScrollbackLen())
	}
}
