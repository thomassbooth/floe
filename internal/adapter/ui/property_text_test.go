package ui

import (
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// propTokens has what matters to text that is fitted to a width: narrow and wide
// characters, one with a combining mark, an emoji, one of two code points, and
// where a line may break.
var propTokens = []string{"a", "b", " ", "-", "/", "日", "e\u0301", "👍", "🇩🇪"}

func propText(r *rand.Rand, most int) string {
	var b strings.Builder
	for range r.IntN(most + 1) {
		b.WriteString(propTokens[r.IntN(len(propTokens))])
	}
	return b.String()
}

// propName is a name as the server has it: not empty, and with no space around it.
func propName(r *rand.Rand, most int) string {
	return "n" + strings.TrimSpace(propText(r, most))
}

// propEveryText calls do with every text of up to so many tokens, the shortest first.
func propEveryText(most int, do func(string)) {
	texts := []string{""}
	for range most + 1 {
		var longer []string
		for _, s := range texts {
			do(s)
			for _, tok := range propTokens {
				longer = append(longer, s+tok)
			}
		}
		texts = longer
	}
}

// propSeeds is how many random cases a property tries. PROPERTY_TIMES multiplies it.
func propSeeds(n uint64) uint64 {
	times, err := strconv.ParseUint(os.Getenv("PROPERTY_TIMES"), 10, 32)
	if err != nil {
		return n
	}
	return n * times
}

// propFails counts the failures of a property and prints only the first few.
type propFails struct {
	t *testing.T
	n int
}

func (f *propFails) add(format string, args ...any) {
	f.t.Helper()
	if f.n++; f.n <= 4 {
		f.t.Errorf(format, args...)
	}
}

func (f *propFails) done(of int) {
	f.t.Helper()
	if f.n > 0 {
		f.t.Errorf("%d of %d failed", f.n, of)
	}
}

func TestPropertyAShortenedNameFitsAndKeepsBothEnds(t *testing.T) {
	t.Parallel()
	fails, n := propFails{t: t}, 0
	propEveryText(4, func(s string) {
		s = "x" + s + "y"
		for w := range 9 {
			n++
			got, whole := shorten(s, w), ansi.StringWidth(s)
			gotW := ansi.StringWidth(got)
			head, tail, cut := strings.Cut(got, "…")
			switch {
			case whole <= w && got != s:
				fails.add("shorten(%q, %d) = %q, though it fits", s, w, got)
			case gotW > w && ansi.StringWidth(ansi.TruncateLeft(s, whole-(w-1-(w-1)/2), "")) > w-1-(w-1)/2:
				// TestFoundAShortenedNameIsWiderThanItsRoom: the end starts in the middle of
				// a wide character.
			case gotW > w:
				fails.add("shorten(%q, %d) = %q is %d wide", s, w, got, gotW)
			case whole > w && w > 0 && (!cut || !strings.HasPrefix(s, head) || !strings.HasSuffix(s, tail)):
				fails.add("shorten(%q, %d) = %q is not its two ends", s, w, got)
			case whole > w && w >= 5 && (head == "" || tail == ""):
				fails.add("shorten(%q, %d) = %q lost an end", s, w, got)
			case whole > w && gotW < w-2:
				// Only a wide character at either side of the cut may leave a cell.
				fails.add("shorten(%q, %d) = %q is only %d wide", s, w, got, gotW)
			}
		}
	})
	fails.done(n)
}

func TestPropertyPaddedTextIsAsWideAsAsked(t *testing.T) {
	t.Parallel()
	fails, n := propFails{t: t}, 0
	base := lipgloss.NewStyle()
	propEveryText(4, func(s string) {
		for w := range 8 {
			n++
			for name, got := range map[string]string{"pad": pad(s, w), "zoomPad": zoomPad(s, w, base)} {
				if ansi.StringWidth(got) != w {
					fails.add("%s(%q, %d) = %q is %d wide", name, s, w, got, ansi.StringWidth(got))
				}
			}
			if w == 0 {
				continue // the steps of the bar ask for at least 8
			}
			got := cutName(s, w)
			if ansi.StringWidth(got) > w || strings.HasSuffix(got, " …") {
				fails.add("cutName(%q, %d) = %q", s, w, got)
			}
		}
	})
	fails.done(n)
}

func TestTextWrapsBetweenWordsAndAfterHyphensInThem(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"pg_dump --clean", []string{"pg_dump", "--clean"}}, // no dashes by themselves
		{"up volume-10:/data", []string{"up volume-", "10:/data"}},
		{"0123456789  ab", []string{"0123456789", "ab"}},
		{"0123456789abc", []string{"0123456789", "abc"}},
		{"    indented", []string{"    indent", "ed"}},
		{"a\n\nb", []string{"a", "", "b"}},
	} {
		if got := wrapped(tc.text, 10); !slices.Equal(got, tc.want) {
			t.Errorf("%q: %q, want %q", tc.text, got, tc.want)
		}
	}
}

// Wrapping may only drop the spaces where it breaks a line.
func TestPropertyWrappedTextKeepsEveryCharacter(t *testing.T) {
	t.Parallel()
	fails, n := propFails{t: t}, 0
	bare := strings.NewReplacer(" ", "", "\n", "")
	check := func(s string, w int) {
		n++
		lines := wrapped(s, w)
		if got := strings.Join(lines, ""); bare.Replace(got) != bare.Replace(s) {
			fails.add("wrapped(%q, %d) = %q lost some of it", s, w, lines)
		}
		for i, l := range lines {
			if ansi.StringWidth(l) > w || strings.HasPrefix(l, "\u0301") {
				fails.add("wrapped(%q, %d) = %q: line %d is too wide, or begins within a character", s, w, lines, i)
				break
			}
		}
	}
	propEveryText(4, func(s string) {
		for w := 2; w <= 6; w++ {
			check(s, w)
		}
	})
	for seed := range propSeeds(3000) {
		r := rand.New(rand.NewPCG(seed, 1))
		check(propText(r, 25)+"\n"+propText(r, 25), 2+r.IntN(20))
	}
	fails.done(n)
}
