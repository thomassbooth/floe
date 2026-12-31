package jobfile

import (
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"
)

type fileWriter struct{ r *rand.Rand }

func (w fileWriter) pick(from ...string) string { return from[w.r.IntN(len(from))] }

// words has what YAML could take for something else than text.
func (w fileWriter) words(lines bool) string {
	parts := []string{"a", "b ", " #1", " # ", ": ", ":", "'", `"`, "- ", "[", "]", ",", "{", "}", "é", "😀", "  ", "yes", "1.0", "null", "~", `\`, "*", "&", "!", "%", "@", "|", ">", "---", "? "}
	if lines {
		parts = append(parts, "\n", "\n\n", "\n ")
	}
	for {
		s := ""
		for range 1 + w.r.IntN(5) {
			s += w.pick(parts...)
		}
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
}

var manyNewLines = regexp.MustCompile(`\n+`)

// value writes a text in one of the ways of YAML that keep all of it, for lines below
// an indent.
func (w fileWriter) value(text, indent string) string {
	switch w.r.IntN(3) {
	case 0:
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(text) + `"`
	case 1:
		if !strings.Contains(text, "\n ") && !strings.Contains(text, " \n") {
			// One new line is a space, and each after it a new line.
			text = strings.ReplaceAll(text, "'", "''")
			return "'" + manyNewLines.ReplaceAllStringFunc(text, func(s string) string { return s + "\n" + indent }) + "'"
		}
	}
	return w.pick("|", "|-", "|+", "| # note") + "\n" + indent + strings.ReplaceAll(text, "\n", "\n"+indent)
}

// docs/jobs.md has a text with ": " or " #" in it put in quotes or on lines of its own, and
// then nothing of it may be lost. The plain ones are for TestAPlainTextIsWholeOrRefused.
func TestAnyTextInQuotesOrBelowABarIsReadWhole(t *testing.T) {
	t.Parallel()
	for seed := range uint64(1500) {
		w := fileWriter{rand.New(rand.NewPCG(seed, 1))}
		goal, prompt, check, decision := w.words(true), w.words(true), w.words(true), w.words(true)
		file := fmt.Sprintf("job: a\ngoal: %s\nleader: b\ndecisions:\n  - %s\ntasks:\n  c:\n    agent: d\n    prompt: %s\n    check: %s\n",
			w.value(goal, "  "), w.value(decision, "    "), w.value(prompt, "      "), w.value(check, "      "))
		if w.r.IntN(4) == 0 {
			file = strings.ReplaceAll(file, "\n", "\r\n")
		}
		spec, err := Read(strings.NewReader(file))
		if err != nil {
			t.Fatalf("seed %d: %q: %v", seed, file, err)
		}
		got := []string{spec.Goal, spec.Decisions[0], spec.Tasks[0].Prompt, spec.Tasks[0].Check}
		if want := []string{goal, decision, prompt, check}; !slices.Equal(got, want) {
			t.Fatalf("seed %d: %q\nreads as %q\nwant     %q", seed, file, got, want)
		}
	}
}

// "floe refuses `prompt: Fix issue #12` rather than lose the number, but it does take `# 12`
// for a comment." A text on more than one line and one that begins with & or "! " lose some of it all
// the same: TestFound... has those, so here are none.
func TestAPlainTextIsWholeOrRefused(t *testing.T) {
	t.Parallel()
	comment := regexp.MustCompile(` #( |#|$)`)
	read := 0
	for seed := range uint64(6000) {
		w := fileWriter{rand.New(rand.NewPCG(seed, 2))}
		text := w.words(false)
		if strings.HasPrefix(text, "! ") || strings.ContainsAny(text[:1], `&'"|>`) {
			continue // the last four are no plain texts
		}
		file, at := "job: a\nleader: b\ngoal: "+text+"\n", 0
		if w.r.IntN(2) == 0 {
			file, at = "job: a\nleader: b\ngoal: c\ndecisions:\n  - "+text+"\n  - d\n", 1
		}
		spec, err := Read(strings.NewReader(file))
		if err != nil {
			continue
		}
		read++
		got := append([]string{spec.Goal}, spec.Decisions...)[at]
		// What follows the first " # " is a comment, whatever is in it.
		want := text
		if i := comment.FindStringIndex(text); i != nil {
			want = strings.TrimSpace(text[:i[0]])
		}
		if got != want {
			t.Fatalf("seed %d: %q reads as %q", seed, file, got)
		}
	}
	if read < 1000 {
		t.Errorf("only %d of the texts were read at all", read)
	}
}

// "Quotes and backslashes keep an argument together, as in a shell."
func TestWordsQuotedForAShellComeBack(t *testing.T) {
	t.Parallel()
	for seed := range uint64(5000) {
		w := fileWriter{rand.New(rand.NewPCG(seed, 3))}
		var want, line []string
		for range 1 + w.r.IntN(4) {
			said, written := "", ""
			for range w.r.IntN(4) {
				part := ""
				for range 1 + w.r.IntN(3) {
					part += w.pick("a", "é", " ", "'", `"`, `\`, "$", "`", "~", "|", "\t", "#", "*", "&&")
				}
				said += part
				switch w.r.IntN(3) {
				case 0:
					written += "'" + strings.ReplaceAll(part, "'", `'\''`) + "'"
				case 1:
					written += `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(part) + `"`
				default:
					for _, r := range part {
						written += `\` + string(r)
					}
				}
				written += w.pick("", "", "\\\n") // which joins two lines
			}
			if said == "" {
				written += w.pick("''", `""`)
			}
			want, line = append(want, said), append(line, written)
		}
		text := w.pick("", " ") + strings.Join(line, w.pick(" ", "\t ", "\n")) + w.pick("", "\n")
		if got, err := splitCommand(text); err != nil || !slices.Equal(got, want) {
			t.Fatalf("seed %d: %q has the words %q, %v, want %q", seed, text, got, err, want)
		}
	}
}
