package service

import (
	"slices"
	"strings"
	"testing"
)

// lineByLine is within as it is meant, on lines: where the lines of a prompt come first, and
// what comes after them.
func lineByLine(own, lines []string, plain string, drafted bool) ([]string, bool) {
	for i := 0; len(own) > 0 && i+len(own) <= len(lines); i++ {
		first := lines[i] == own[0] || drafted && strings.HasSuffix(lines[i], own[0])
		if first && slices.Equal(lines[i+1:i+len(own)], own[1:]) {
			return lines[i+len(own):], true
		}
	}
	return nil, len(own) > 0 && drafted && len(lines) == 1 && strings.HasSuffix(lines[0], plain)
}

// A prompt is found in a text, from any line of it on, just where going through it line by line
// finds it.
func TestAPromptIsFoundWhereItsLinesAre(t *testing.T) {
	t.Parallel()
	var texts []string
	for last := []string{""}; len(last[0]) < 6; {
		var next []string
		for _, text := range last {
			for _, c := range []string{"a", "b", " ", "\n"} {
				next = append(next, text+c)
			}
		}
		texts, last = append(texts, last...), next
	}
	found, wrong := 0, 0
	for _, typed := range texts {
		if len(typed) > 4 {
			break
		}
		own := textLines(typed)
		for _, drafted := range []bool{false, true} {
			p := &typedPrompt{text: typed, drafted: drafted, comparedText: compared(typed)}
			for _, text := range texts {
				asked, lines := compared(text), textLines(text)
				for from := 0; len(lines) > 0; lines = lines[1:] {
					rest, want := lineByLine(own, lines, p.plain, drafted)
					after, ok := p.within(asked, from)
					if ok != want || ok && strings.Count(asked.lined[after:], "\n") != len(rest)+min(1, len(asked.lined)-after) {
						if wrong++; wrong <= 5 {
							t.Errorf("%q, drafted %v, in %q from %d: found %v to %d, want %v with %q left", typed, drafted, text, from, ok, after, want, rest)
						}
					}
					if ok {
						found++
					}
					from += len(lines[0]) + 1
				}
			}
		}
	}
	if found < 1000 {
		t.Errorf("only %d were found", found)
	}
}
