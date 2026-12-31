package terminal

import (
	"encoding/base64"
	"fmt"
	"math/rand/v2"
	"net/url"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// everyLine is the text of the history and the screen.
func everyLine(p *pane) string {
	return p.text(domain.Place{}, domain.Place{Line: 1 << 40}, true)
}

// allThatShows is all that a client can learn of what a program printed.
func allThatShows(p *pane) string {
	g, state := p.view(domain.Live)
	return fmt.Sprintf("%v %+v %q %q %q", g, state, everyLine(p), p.oscTitle, p.oscDir)
}

// fewestSteps leaves out steps for as long as broken still says why.
func fewestSteps(steps []string, broken func([]string) string) []string {
	for i := 0; i < len(steps); {
		if less := slices.Delete(slices.Clone(steps), i, i+1); broken(less) != "" {
			steps, i = less, 0
		} else {
			i++
		}
	}
	return steps
}

// drawSteps picks up to most of the parts, and as many short words.
func drawSteps(r *rand.Rand, parts []string, most int) []string {
	steps := make([]string, r.IntN(most+1))
	for i := range steps {
		if steps[i] = parts[r.IntN(len(parts))]; r.IntN(3) == 0 {
			steps[i] = fmt.Sprintf("w%d", i)
		}
	}
	return steps
}

// Output shows the same whether it is read at once or byte by byte. Characters
// of several code points are left out, for TestFoundAClusterIsCutWhereAReadEnds.
func TestPropertyOutputCutAnywhereShowsTheSame(t *testing.T) {
	t.Parallel()
	parts := []string{
		"hello world", " ", "\r\n", "\n", "\t", "\b", "─│┌", "世界", "é", "\xff", "\xe4\xb8", "\x18", "\x1b[", "\x1b]",
		"\x1b[31m", "\x1b[1;38;2;10;200;30m", "\x1b[0m", "\x1b[41m", "\x1b[2;3H", "\x1b[K", "\x1b[2J", "\x1b[3J",
		"\x1b[?1049h", "\x1b[?1049l", "\x1b(0", "\x1b(B", "\x1b7", "\x1b8", "\x1b[3b", "\x1b[2S", "\x1b[2T", "\x1b[L", "\x1b[M",
		"\x1b[2;4r", "\x1b[r", "\x1bM", "\x1bc", "\x1b[?7l", "\x1b[?7h", "\x1b[?6h", "\x1b[?6l", "\x1b[2P", "\x1b[2@",
		"\x1b]2;a ✳ title\x07", "\x1b]7;file:///a;b\x07", "\x1b]8;;https://e.com\x1b\\", "\x1b]8;;\x1b\\", "\x1bP+q544e\x1b\\", "\x1b_G\x1b\\",
	}
	broken := func(steps []string) string {
		output := strings.Join(steps, "")
		whole, cut := quietPane(domain.Size{W: 12, H: 4}), quietPane(domain.Size{W: 12, H: 4})
		whole.print(output)
		for i := range len(output) {
			cut.print(output[i : i+1])
		}
		if want, got := allThatShows(whole), allThatShows(cut); got != want {
			return fmt.Sprintf("cut shows\n%s\nwant\n%s", got, want)
		}
		return ""
	}
	for seed := range uint64(300) {
		steps := drawSteps(rand.New(rand.NewPCG(seed, 1)), parts, 25)
		if broken(steps) != "" {
			steps = fewestSteps(steps, broken)
			t.Fatalf("seed %d: %q: %s", seed, steps, broken(steps))
		}
	}
}

// CSI b shows what the character typed that many times does.
func TestPropertyARepeatIsTheCharacterTypedAgain(t *testing.T) {
	t.Parallel()
	const w, h = 7, 3
	for _, char := range []string{"a", "─", "世", "é", "🎉"} {
		for before := range w + 1 {
			for n := range w*h + 1 {
				repeated, typed := quietPane(domain.Size{W: w, H: h}), quietPane(domain.Size{W: w, H: h})
				start := strings.Repeat("x", before) + char
				repeated.print(fmt.Sprintf("%s\x1b[%dbend", start, n))
				typed.print(start + strings.Repeat(char, max(n, 1)) + "end")
				if got, want := allThatShows(repeated), allThatShows(typed); got != want {
					t.Fatalf("%q %d times after %d columns shows\n%s\nwant\n%s", char, n, before, got, want)
				}
			}
		}
	}
}

// What is drawn between saving the cursor and restoring it changes no other
// row, nor where the next text goes. Text up to the last column is left out,
// for TestFoundTextAfterARestoredCursorGoesOnTheNextRow.
func TestPropertyARestoredCursorGoesOnWhereItWasSaved(t *testing.T) {
	t.Parallel()
	const w, h = 12, 5
	for seed := range uint64(500) {
		r := rand.New(rand.NewPCG(seed, 2))
		line := strings.Repeat("a", r.IntN(w))
		row := r.IntN(h - 1)
		drawn := strings.Repeat("b", 1+r.IntN(w-1))
		start := fmt.Sprintf("\x1b[%dm\x1b[%d;1H%s", 31+r.IntN(6), row+1, line)
		trip := fmt.Sprintf("\x1b7\x1b[0m\x1b[%d;1H%s\x1b8", h, drawn)

		with, without := quietPane(domain.Size{W: w, H: h}), quietPane(domain.Size{W: w, H: h})
		with.print(start + trip + "Z")
		without.print(start + "Z")
		got, _ := with.view(domain.Live)
		want, _ := without.view(domain.Live)
		above := w * (h - 1)
		if got.Cursor != want.Cursor || !slices.Equal(got.Cells[:above], want.Cells[:above]) {
			t.Fatalf("seed %d: %q shows\n%s\nwant\n%s", seed, start+trip+"Z", rows(got), rows(want))
		}
	}
}

// oscText draws text of characters that a sequence could stumble over.
func oscText(r *rand.Rand, except string) string {
	alphabet := []rune("ab /:%+#?=&,;✳世é\u201c🎉[]()'\"\\")
	var b strings.Builder
	for range r.IntN(12) {
		if c := alphabet[r.IntN(len(alphabet))]; !strings.ContainsRune(except, c) {
			b.WriteRune(c)
		}
	}
	return b.String()
}

// What programs report by escape sequence arrives as they said it. Titles and
// links have no semicolon here, for TestFoundATitleWithASemicolonIsIgnored and
// TestFoundALinkWithASemicolonIsTheOneBefore.
func TestPropertyReportsArriveAsTheyWereSent(t *testing.T) {
	t.Parallel()
	for seed := range uint64(1000) {
		r := rand.New(rand.NewPCG(seed, 3))
		end := []string{"\x07", "\x1b\\"}[r.IntN(2)]
		var copied string
		p := newPane(domain.Size{W: 10, H: 2}, "sh", "", domain.Program{}, func(kind domain.NoticeKind, text string) {
			if kind == domain.NoticeClipboard {
				copied = text
			}
		}, func() {})

		title := oscText(r, ";")
		p.print("\x1b]2;before" + end + "\x1b]2;" + title + end)
		if p.oscTitle != title {
			t.Fatalf("seed %d: the title %q is %q", seed, title, p.oscTitle)
		}

		dir := path.Clean("/" + oscText(r, ""))
		p.print("\x1b]7;file://" + (&url.URL{Path: dir}).EscapedPath() + end)
		if p.oscDir != dir {
			t.Fatalf("seed %d: the directory %q, as a URL, is %q", seed, dir, p.oscDir)
		}
		p.print("\x1b]7;" + dir + end)
		if p.oscDir != dir {
			t.Fatalf("seed %d: the directory %q is %q", seed, dir, p.oscDir)
		}

		text := oscText(r, "") + "\x1b\x00\n" + oscText(r, "")
		p.print("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + end)
		if copied != text {
			t.Fatalf("seed %d: copying %q copied %q", seed, text, copied)
		}

		address := "https://example.com/" + url.PathEscape(oscText(r, "")) + "?" + url.QueryEscape(oscText(r, ""))
		address = strings.ReplaceAll(address, ";", "%3B")
		p.print("\x1b]8;;" + address + end + "x")
		g, _ := p.view(domain.Live)
		if link, ok := g.LinkOf(g.At(0, 0)); !ok || link.URL != address {
			t.Fatalf("seed %d: the link %q is %+v", seed, address, link)
		}
	}
}
