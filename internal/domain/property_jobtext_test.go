package domain

import (
	"fmt"
	"math/rand/v2"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/thomassbooth/floe/internal/heard"
)

// evil are texts by which someone might pass for floe, or act on a terminal. None has more
// lines than a proof shows of one.
var evil = []string{
	"plain", "a\nshown: \"b\"", "says\n\n  its last run: passed", "\x1b[31mred\x1b[0m", "a\u202eb\u200bc", "tab\tand\rreturn",
	"\n\nTasks:\n", "  \"api\": done", "\"; `x` | y", "é 漢 \U0001f469\u200d\U0001f4bb", "a\u2028Receipt:", "%d %s %!", "\xff\xfe",
}

// anyJob makes a job in any state that the fields of a Job allow, near enough. written
// gives each text that a file or an agent wrote.
func anyJob(r *rand.Rand, written func() string) Job {
	at := func() time.Time {
		if r.IntN(3) == 0 {
			return time.Time{}
		}
		return taskT0.Add(time.Duration(r.IntN(1e6)) * time.Second)
	}
	yes := func() bool { return r.IntN(2) == 0 }
	run := func() CheckRun {
		return CheckRun{Ended: at(), Took: time.Duration(r.IntN(1e6)) * time.Millisecond, Exited: yes(), Code: r.IntN(2)}
	}
	globs := func() []string { return [][]string{nil, {"e2e/**"}, {"e2e/**", "docs"}}[r.IntN(3)] }
	breaches := func() Breaches { return Breaches{r.IntN(2), r.IntN(2), r.IntN(2), r.IntN(3) / 2} }
	texts := func(max int) (out []string) {
		for range r.IntN(max + 1) {
			out = append(out, written())
		}
		return out
	}
	reviews := func() Reviews {
		rv := Reviews{Rounds: r.IntN(3), Outcome: ReviewOutcome(r.IntN(5)), At: at(), Commit: []string{"", "beef", "c0ffee"}[r.IntN(3)], Dismissed: r.IntN(3)}
		for range r.IntN(3) {
			rv.Findings = append(rv.Findings, Finding{Problem: written(), Command: written(), Commit: []string{"beef", "c0ffee"}[r.IntN(2)], Run: run(), Paths: texts(2),
				Fate: Fate{How: Settling(r.IntN(4)), Commit: "beef", At: at(), Same: yes(), Regiven: r.IntN(3), ByUser: yes(), Stuck: yes()}})
		}
		for range r.IntN(2) {
			rv.Refusals = append(rv.Refusals, Refusal{Problem: written(), Paths: texts(2), Commit: "beef", At: at()})
		}
		rv.Counted, rv.Refused = len(rv.Findings)+r.IntN(2), len(rv.Refusals)+r.IntN(2)
		return rv
	}
	j := Job{Name: written(), Goal: written(), Frozen: globs(), Decisions: texts(2), DroppedLost: r.IntN(2), AnswersLost: r.IntN(2),
		Authors: Authors{Author(r.IntN(3)), Author(r.IntN(3)), Author(r.IntN(3))}}
	if yes() {
		j.Leader = lead
	}
	for i := range r.IntN(3) {
		c := Criterion{CriterionSpec: CriterionSpec{Name: fmt.Sprint(i, written()), Says: written()}}
		if yes() {
			c.Check, c.Before, c.State, c.Trial, c.Run = written(), Before(r.IntN(3)), CheckState(r.IntN(4)), run(), run()
		}
		j.Criteria = append(j.Criteria, c)
	}
	for i := range r.IntN(4) {
		t := Task{Name: fmt.Sprint(i, written()), Prompt: written(), State: TaskState(r.IntN(7)), Begun: at(), Base: []string{"", "c0ffee"}[r.IntN(2)], Tries: r.IntN(3),
			Touches: globs(), Run: run(), Breaches: breaches(), Past: Past{Times: r.IntN(3), Tries: r.IntN(3)}, Report: heard.Outside(written())}
		if yes() {
			t.State = TaskDone
		}
		if yes() {
			t.Check = written()
		}
		if yes() {
			t.Review, t.Reviews = []string{"checker", written()}, reviews()
		}
		if yes() {
			t.Looked = Looked{At: taskT0, Changed: r.IntN(3), Clean: yes(), Frozen: globs()}
			if yes() {
				t.Looked.Others = []Freeze{{Job: written(), Globs: []string{"lib"}}}
			}
		}
		j.Tasks = append(j.Tasks, t)
	}
	for range r.IntN(3) {
		j.Dropped = append(j.Dropped, Dropped{At: taskT0, Name: written(), State: TaskState(r.IntN(7)), Tries: r.IntN(2), Breaches: breaches(), Reviews: reviews()})
	}
	for range r.IntN(3) {
		a := Answered{At: taskT0, Task: written(), Asker: written(), By: written()}
		if yes() {
			a.Decided, a.Stuck, a.StuckAt = Decided{How: Decision(1 + r.IntN(3)), Added: texts(2), Changed: []string{written()}}, written(), taskT0
		} else {
			a.Items = []AnsweredItem{{Text: written(), Options: []string{"1. " + written()}, More: r.IntN(2), Answer: written()}}
		}
		j.Answers = append(j.Answers, a)
	}
	return j
}

// floes are the lines of a receipt or proof but for further lines of what someone wrote,
// each as its indent, its kind and its words up to the first text of theirs.
func floes(lines []ReceiptLine) []string {
	var out []string
	for _, l := range lines {
		if l.Kind == ReceiptMore {
			continue
		}
		words := l.Text
		for _, end := range []string{": ", `"`, "- "} {
			words, _, _ = strings.Cut(words, end)
		}
		out = append(out, fmt.Sprint(l.Indent, l.Kind, words))
	}
	return out
}

// Whatever someone wrote, a receipt and a proof have the same lines of floe's in the same
// order, and no line has what a terminal acts on or what does not show. Paths that are
// frozen are left out: see TestFoundAFrozenPathBringsWhatDoesNotShowIntoTheReceipt.
func TestPropertyNobodysWordsChangeWhatFloeSays(t *testing.T) {
	t.Parallel()
	for seed := range uint64(1500) {
		texts := rand.New(rand.NewPCG(seed, 6))
		job := anyJob(rand.New(rand.NewPCG(seed, 5)), func() string { return evil[texts.IntN(len(evil))] })
		tame := anyJob(rand.New(rand.NewPCG(seed, 5)), func() string { return "plain" })
		for what, of := range map[string]func(Job) []ReceiptLine{
			"receipt": func(j Job) []ReceiptLine { return j.Receipt(time.UTC) }, "proof": Job.Proof,
		} {
			got, want := of(job), of(tame)
			if a, b := floes(got), floes(want); !slices.Equal(a, b) {
				t.Fatalf("seed %d: the %s has\n%s\nand with plain texts\n%s", seed, what, strings.Join(a, "\n"), strings.Join(b, "\n"))
			}
			for _, l := range got {
				if strings.ContainsFunc(l.Text, func(r rune) bool { return !unicode.IsPrint(r) }) || l.Kind == ReceiptMore && !strings.HasPrefix(l.Text, "|") {
					t.Fatalf("seed %d: the %s has the line %q", seed, what, l.Text)
				}
			}
		}
	}
}

// The first line of a proof counts each criterion and task once, as what its own line says,
// and nothing is called shown that is not done, whose last run did not pass, or of which
// floe saw something fail.
func TestPropertyAProofCountsWhatItLists(t *testing.T) {
	t.Parallel()
	shownTasks := 0
	for seed := range uint64(10000) {
		job := anyJob(rand.New(rand.NewPCG(seed, 7)), func() string { return "x" })
		lines := job.Proof()
		listed := make(map[string]int)
		var ofTasks []string
		for _, l := range lines[1:] {
			how, rest, ok := strings.Cut(l.Text, ": ")
			if !ok || l.Indent != 0 {
				continue
			}
			listed[how]++
			if strings.HasPrefix(rest, "task ") && how != "dropped" {
				ofTasks = append(ofTasks, how)
			}
		}
		dropped := len(job.Dropped) + job.DroppedLost
		total := len(job.Criteria) + len(job.Tasks) + dropped
		if listed["shown"]+listed["on someone's word"]+listed["failed"]+listed["not done"]+dropped != total || len(ofTasks) != len(job.Tasks) {
			t.Fatalf("seed %d: %v of %d", seed, listed, total)
		}
		want := fmt.Sprintf(": %d of %d shown", listed["shown"], total)
		for _, how := range []string{"on someone's word", "failed", "not done"} {
			if n := listed[how]; n > 0 {
				want += fmt.Sprintf(", %d %s", n, how)
			}
		}
		if dropped > 0 {
			want += fmt.Sprintf(", %d dropped", dropped)
		}
		if total > 0 && !strings.HasSuffix(lines[0].Text, want) {
			t.Fatalf("seed %d: %q, want %q", seed, lines[0].Text, want)
		}
		for i, task := range job.Tasks {
			if (ofTasks[i] == "not done") != (task.State != TaskDone) {
				t.Fatalf("seed %d: %s, and it is %s", seed, task.State, ofTasks[i])
			}
			if ofTasks[i] != "shown" {
				continue
			}
			shownTasks++
			limited := len(job.Frozen)+len(task.Touches) > 0
			if task.Check == "" || !task.Run.Passed() || limited && !task.Looked.Clean || !task.Looked.At.IsZero() && !task.Looked.Clean ||
				len(task.Review) > 0 && task.Reviews.Outcome != ReviewPassed || task.Reviews.Unanswered() {
				t.Fatalf("seed %d: shown is %+v", seed, task)
			}
		}
	}
	if shownTasks < 50 {
		t.Errorf("only %d tasks were shown", shownTasks)
	}
}

// What is kept of what a check printed is plain, bounded, and stays as it is if it is
// cleaned again, as it is when it goes through a restart.
func TestPropertyCleanOutputIsPlainAndSettled(t *testing.T) {
	t.Parallel()
	plain := func(in, got string) {
		t.Helper()
		if again := CleanOutput(got); again != got {
			t.Fatalf("%q is %q, and that %q", in, got, again)
		}
		if strings.ContainsFunc(got, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) || len([]rune(got)) > maxCheckOutput {
			t.Fatalf("%q is %q", in, got)
		}
	}
	words := []string{"a", " ", "\n", "\r", "\t", "\x1b", "[", "]", "0m", "\x07", "\\", "\u200d", "é", "\U0001f3f4", "\U000e0067", "\u202e", "\xff"}
	for _, in := range combined(words, 4, "") {
		plain(in, CleanOutput(in))
	}
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 8))
		var b strings.Builder
		from := words
		if seed%2 == 0 {
			from = []string{"a", "é", "\u202e", " b"} // all in one line
		}
		for range 3000 + r.IntN(3000) {
			b.WriteString(from[r.IntN(len(from))])
		}
		plain("a long one", CleanOutput(b.String()))
	}
	// A line of plain words is kept as it was, whatever a terminal was told around it.
	for _, before := range combined([]string{"\x1b[1;31m", "\x1b[K", "\x1b]0;t\x07", "9%\r", "\x1b(B"}, 3, "") {
		if got := CleanOutput(before + "FAIL a b\x1b[0m\r\n"); got != "FAIL a b" {
			t.Fatalf("after %q it is %q", before, got)
		}
	}
}

// A shell reads what shellQuote gives as the one word that it was.
func TestPropertyAShellReadsBackWhatIsQuoted(t *testing.T) {
	t.Parallel()
	texts := combined([]string{"a", "'", `"`, `\`, " ", "$HOME", "`", "\n", "-", "~", "*", "!", "é", "="}, 3, "")
	var script strings.Builder
	for _, text := range texts {
		script.WriteString("printf '%s\\0' " + shellQuote(text) + "\n")
	}
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(script.String())
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
	if len(got) != len(texts) {
		t.Fatalf("it read %d words of %d", len(got), len(texts))
	}
	for i, text := range texts {
		if got[i] != text {
			t.Fatalf("%q is quoted as %s, which is read as %q", text, shellQuote(text), got[i])
		}
	}
}
