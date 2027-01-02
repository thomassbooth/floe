package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"charm.land/cvt"
)

type questionSeen struct {
	ID    string
	Kind  string
	Items []struct {
		Header, Text string
		Dir          string
		Multi        bool
		FreeText     bool `json:"free_text"`
		Options      []struct{ Label, Description string }
	}
}

func (a *asking) question() *questionSeen {
	a.t.Helper()
	var list []struct {
		State    string
		Question *questionSeen
	}
	if err := json.Unmarshal([]byte(a.mustFloe("agent", "list", "--json", "--sandbox-text")), &list); err != nil {
		a.t.Fatal(err)
	}
	if len(list) != 1 {
		a.t.Fatalf("agents: %+v", list)
	}
	if list[0].Question != nil && list[0].State != "blocked" {
		a.t.Fatalf("an agent that is %s has a question", list[0].State)
	}
	return list[0].Question
}

func (a *asking) waitQuestion(ok func(*questionSeen) bool) *questionSeen {
	a.t.Helper()
	var q *questionSeen
	a.waitUntil("the question in agent list --json", func(string) bool {
		q = a.question()
		return ok(q)
	})
	return q
}

func asked(q *questionSeen) bool { return q != nil }

func (a *asking) answerNow(id string, answers ...string) ran {
	a.t.Helper()
	return a.floe("", append([]string{"agent", "answer", "--id", id, "--", "1:1"}, answers...)...)
}

// answer tries again while the test's own typing is too recent.
func (a *asking) answer(id string, answers ...string) ran {
	a.t.Helper()
	var r ran
	a.waitUntil("the typing to be long enough ago", func(string) bool {
		r = a.answerNow(id, answers...)
		return !strings.Contains(r.stderr, "someone is typing")
	})
	return r
}

func (a *asking) wantResult(want string) {
	a.t.Helper()
	a.waitFor("all done")
	if got := a.read("result"); got != want+"\n" {
		a.t.Fatalf("result %q, want %q; keys:\n%s", got, want, a.read("keys"))
	}
}

func (a *asking) refused(r ran, says string) {
	a.t.Helper()
	if r.code != 1 || r.stdout != "" || !strings.Contains(r.stderr, says) || strings.Count(r.stderr, "\n") != 1 {
		a.t.Fatalf("%+v; want exit 1 and one line saying %q", r, says)
	}
}

const (
	askColor = `{"questions":[{"question":"Which color?","header":"Color","multiSelect":false,"options":[{"label":"Red","description":"warm"},{"label":"Blue","description":"cold"}]}]}`
	askThree = `{"questions":[
		{"question":"Which library?","header":"Library","options":[{"label":"Alpha","description":"the first"},{"label":"Beta","description":"the second"}]},
		{"question":"Which features?","header":"Features","multiSelect":true,"options":[{"label":"One","description":"first"},{"label":"Two","description":"second"},{"label":"Three","description":"third"}]},
		{"question":"Anything else?","header":"Other","options":[{"label":"Yes","description":"more"},{"label":"No","description":"enough"}]}]}`
	runTouch  = `{"command":"touch a.txt"}`
	runRemove = `{"command":"rm -rf precious"}`
)

func ask(id, input string) fakeCall {
	return fakeCall{ID: id, Tool: "AskUserQuestion", Input: json.RawMessage(input)}
}

func run(id, input string) fakeCall {
	return fakeCall{ID: id, Tool: "Bash", Input: json.RawMessage(input)}
}

func TestAnswerPicksAnOption(t *testing.T) {
	t.Parallel()
	a := askWith(t, ask("c1", askColor))
	q := a.waitQuestion(asked)
	it := q.Items[0]
	if q.Kind != "choice" || len(q.Items) != 1 || it.Header != "Color" || it.Text != "Which color?" || it.Multi || !it.FreeText ||
		len(it.Options) != 2 || it.Options[1].Label != "Blue" || it.Options[1].Description != "cold" {
		t.Fatalf("question: %+v", q)
	}
	if r := a.answer(q.ID, "2"); r.code != 0 || r.stdout+r.stderr != "" {
		t.Fatalf("%+v", r)
	}
	if a.question() != nil {
		t.Fatal("an answered question should be gone at once")
	}
	a.wantResult("c1: Blue")
	a.refused(a.answer(q.ID, "2"), "no longer asks")
	if got := a.read("keys"); got != "\"2\"\n" {
		t.Fatalf("typed %s", got)
	}
}

func TestAnswerTypesText(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ arg, want string }{
		{"text:--help", "--help"},
		{"text:  -rf 1, 2 and  3 ", "-rf 1, 2 and  3"},
	} {
		t.Run(tc.arg, func(t *testing.T) {
			a := askWith(t, ask("c1", askColor))
			if r := a.answer(a.waitQuestion(asked).ID, tc.arg); r.code != 0 {
				t.Fatalf("%+v", r)
			}
			a.wantResult("c1: " + tc.want)
		})
	}
}

func TestAnswerSeveralQuestionsAndOptions(t *testing.T) {
	t.Parallel()
	a := askWith(t, ask("c1", askThree))
	q := a.waitQuestion(asked)
	if len(q.Items) != 3 || !q.Items[1].Multi {
		t.Fatalf("question: %+v", q)
	}
	// Someone looked at the second question, and ticked a box there.
	a.send("1")
	a.waitFor("Which features?")
	a.send("2")
	a.waitFor("[✔] Two")
	if r := a.answer(q.ID, "2", "1,3", "text:be quick"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	a.wantResult("c1: Beta | One, Three | be quick")
}

func TestAnswerTypesTextAmongSeveralOptions(t *testing.T) {
	t.Parallel()
	a := askWith(t, ask("c1", askThree))
	if r := a.answer(a.waitQuestion(asked).ID, "1", "text:something new", "2"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	a.wantResult("c1: Alpha | something new | No")
}

func TestAnswerAPermission(t *testing.T) {
	t.Parallel()
	a := askWith(t, run("c1", runTouch), run("c2", runTouch))
	first := a.waitQuestion(asked)
	it := first.Items[0]
	if first.Kind != "permission" || len(first.Items) != 1 || it.FreeText || it.Multi || !strings.Contains(it.Text, "touch a.txt") ||
		len(it.Options) != 3 || it.Options[1].Label != "Yes, and always allow access to a directory with a long name from this project" {
		t.Fatalf("question: %+v", first)
	}
	if r := a.answer(first.ID, "1"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	// The same command again is another question.
	second := a.waitQuestion(func(q *questionSeen) bool { return q != nil && q.ID != first.ID })
	a.refused(a.answer(first.ID, "1"), "no longer asks")
	if r := a.answer(second.ID, "3"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	a.waitFor("all done")
	if got := a.read("result"); got != "c1: option 1\nc2: option 3\n" {
		t.Fatalf("results %q", got)
	}
}

func TestAnswerRefusesWhatDoesNotFit(t *testing.T) {
	t.Parallel()
	a := askWith(t, ask("c1", askColor))
	id := a.waitQuestion(asked).ID
	for _, answers := range [][]string{
		{"3"}, {"0"}, {"1,2"}, {"1", "2"}, {"red"}, {""}, {"text:"}, {"text:  "},
		{"text:one\ntwo"}, {"text:one\r"}, {"text:\x1b[Bup"}, {"text:a\tb"}, {"text:a\u202eb"},
	} {
		if r := a.answer(id, answers...); r.code != 2 {
			t.Errorf("%q: %+v, want exit 2", answers, r)
		}
	}
	a.expectExit(2, "--id", "agent", "answer", "1:1", "2")
	a.expectExit(2, "takes a TARGET", "agent", "answer", "1:1", "--id", id)
	a.refused(a.answer("nonsense", "1"), "no longer asks")
	if got := a.read("keys"); got != "" {
		t.Fatalf("nothing should be typed, got %s", got)
	}
}

// The dialog on screen is another than the hooks announced, and floe may not
// have noticed yet.
func TestAnswerNeverLandsOnAnotherDialog(t *testing.T) {
	t.Parallel()
	a := askWith(t, run("c1", runTouch), run("c2", runRemove))
	id := a.waitQuestion(asked).ID
	a.touch("swap")
	a.waitFor("rm -rf precious")
	a.refused(a.answer(id, "1"), "question")
	a.waitQuestion(func(q *questionSeen) bool { return q == nil })
	if got := a.read("keys") + a.read("result"); got != "" {
		t.Fatalf("typed into the other dialog: %s", got)
	}
}

// Once the agent goes on it reads all that was typed meanwhile, one key after the other.
func TestAnsweringAnAgentThatHangsAgainDoesNotAllowItsNextCommand(t *testing.T) {
	t.Parallel()
	a := askWith(t, run("c1", runTouch), run("c2", runRemove))
	id := a.waitQuestion(asked).ID
	a.touch("hang")
	a.waitUntil("the agent to hang", func(string) bool { return a.read("hung") != "" })
	a.refused(a.answer(id, "1"), "still shows the question")
	a.refused(a.answer(id, "1"), "answer it in its window")
	if err := os.Remove(filepath.Join(a.dir, "hang")); err != nil {
		t.Fatal(err)
	}
	next := a.waitQuestion(func(q *questionSeen) bool { return q != nil && q.ID != id })
	if got := a.read("result"); got != "c1: option 1\n" {
		t.Fatalf("results %q, though nobody was asked about the second", got)
	}
	if r := a.answer(next.ID, "3"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	a.wantResult("c1: option 1\nc2: option 3")
}

func TestAnswerStopsWhenTheDialogChangesHalfway(t *testing.T) {
	t.Parallel()
	three := ask("c1", askThree)
	three.SwapAfter = 2
	a := askWith(t, three, run("c2", runRemove))
	r := a.answer(a.waitQuestion(asked).ID, "1", "1", "1")
	a.refused(r, "not submitted")
	if got := a.read("keys"); got != "\"1\"\n\"1\"\n" || a.read("result") != "" {
		t.Fatalf("keys %s, result %q", got, a.read("result"))
	}
}

// The agent is gone but its dialog is still on the screen, above the shell's
// prompt.
func TestAnswerIsNotTypedIntoAShell(t *testing.T) {
	t.Parallel()
	a := askWith(t, run("c1", runTouch))
	id := a.waitQuestion(asked).ID
	a.touch("die")
	a.waitUntil("the shell's prompt", func(s string) bool { return strings.Contains(s, "to cancel$ ") })
	r := a.answer(id, "1")
	if r.code != 1 {
		t.Fatalf("%+v", r)
	}
	a.typeLine("echo after-$((1+1))")
	a.waitFor("after-2")
	if s := a.screen(); !strings.Contains(s, "$ echo after-") {
		t.Fatalf("something was typed at the prompt:\n%s", s)
	}
}

func TestASubagentsQuestionIsNotItsParents(t *testing.T) {
	t.Parallel()
	labelled, plain := run("c2", runTouch), run("c3", runTouch)
	labelled.Agent, plain.Agent, plain.Plain = "sub1", "sub1", true
	// The parent wants to run the same command, but its dialog has yet to come.
	for name, calls := range map[string][]fakeCall{"labelled": {labelled}, "not labelled": {plain}} {
		t.Run(name, func(t *testing.T) {
			a := askWith(t, calls...)
			a.mustFloe("agent", "wait", "1:1", "--until", "blocked", "--timeout", patienceFlag)
			if q := a.question(); q != nil {
				t.Fatalf("question: %+v", q)
			}
		})
	}
}

func TestAnswerGivesWayToSomeoneTyping(t *testing.T) {
	t.Parallel()
	a := askWith(t, ask("c1", askColor))
	id := a.waitQuestion(asked).ID
	a.send("\x1b[B")
	a.waitFor("❯ 2. Blue")
	a.refused(a.answerNow(id, "1"), "someone is typing")
	a.send("\x1b[B")
	a.waitFor("❯ 3. Type")
	a.send("mine")
	a.waitFor("❯ 3. mine")
	a.refused(a.answer(id, "1"), "begun to type")
	if got := a.read("result"); got != "" {
		t.Fatalf("result %q", got)
	}
}

func TestAgentEventsTellAboutQuestions(t *testing.T) {
	t.Parallel()
	a := askWith(t, run("c1", runTouch), run("c2", runRemove))
	first := a.waitQuestion(asked)

	cmd := exec.Command(binary, "agent", "events", "--json")
	cmd.Env = a.env
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	events := make(chan *questionSeen, 100)
	go func() {
		defer close(events)
		dec := json.NewDecoder(stdout)
		for {
			var ev struct{ Question *questionSeen }
			if dec.Decode(&ev) != nil {
				return
			}
			events <- ev.Question
		}
	}()
	until := func(what string, ok func(*questionSeen) bool) {
		t.Helper()
		for timeout := time.After(patience); ; {
			select {
			case q, open := <-events:
				if !open {
					t.Fatal("events ended")
				}
				if ok(q) {
					return
				}
			case <-timeout:
				t.Fatalf("no event with %s", what)
			}
		}
	}
	until("the question", func(q *questionSeen) bool { return q != nil && q.ID == first.ID })
	if r := a.answer(first.ID, "1"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	until("no question", func(q *questionSeen) bool { return q == nil })
	until("the next question", func(q *questionSeen) bool {
		return q != nil && strings.Contains(q.Items[0].Text, "rm -rf precious")
	})
}

// Two agents ask in windows side by side, wide enough for the whole dialog, and
// are answered one after the other.
func TestAnswerSheetGoesThroughWhoAsks(t *testing.T) {
	t.Parallel()
	tm := launchWith(t, options{w: 190, h: 45, shell: "/bin/sh", sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	first := &asking{term: tm, dir: fakeClaudeDir(t, run("c1", runTouch))}
	second := &asking{term: tm, dir: fakeClaudeDir(t, ask("c2", askColor))}
	tm.typeLine(fakeClaudeEnv + "=" + first.dir + " " + first.dir + "/claude")
	tm.waitFor("to cancel")
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeClaudeEnv + "=" + second.dir + " " + second.dir + "/claude")
	tm.waitFor("Which color?")
	tm.waitStatus("2 need you   ")
	tm.waitStatus("   ctrl+b a answer")
	t.Logf("the bar:\n%s", tm.statusLine())

	tm.prefix("a")
	tm.waitFor("1 of 2")
	tm.waitFor("1-3 answer")
	t.Logf("the first:\n%s", tm.screen())
	if s := tm.screen(); strings.Count(s, "Something said before") != 2 {
		t.Errorf("both windows should still show above the sheet:\n%s", s)
	}
	press := func(a *asking, key, want string) {
		t.Helper()
		a.waitUntil(want, func(string) bool {
			if a.read("result") == want+"\n" {
				return true
			}
			a.send(key)
			return false
		})
	}
	press(first, "1", "c1: option 1")
	tm.waitFor("1-2 answer")
	t.Logf("the second:\n%s", tm.screen())
	press(second, "2", "c2: Blue")
	tm.waitUntil("the sheet to close", func(s string) bool { return !strings.Contains(s, "esc later") })
	if got := second.read("keys"); got != "\"2\"\n" {
		t.Errorf("typed %s", got)
	}
}

func TestAnswerFromTheAgentList(t *testing.T) {
	t.Parallel()
	a := askWith(t, run("c1", runTouch), run("c2", runRemove), ask("c3", askColor))
	a.waitQuestion(asked)
	a.prefix("w")
	// It takes a moment to be ready for a key. By then the next question has
	// come too recently for the same key to answer it.
	press := func(shows, key, want string) {
		t.Helper()
		a.waitFor(shows)
		a.waitFor("answer from here")
		t.Logf("%s:\n%s", shows, a.screen())
		a.waitUntil(want, func(string) bool {
			if strings.HasSuffix(a.read("result"), want+"\n") {
				return true
			}
			a.send(key)
			return false
		})
	}
	press("touch a.txt", "1", "c1: option 1")
	press("rm -rf precious", "3", "c2: option 3")
	press("Which color?", "2", "c3: Blue")
	a.waitUntil("the list to say that nothing is asked", func(s string) bool { return !strings.Contains(s, "answer from here") })
	a.send("\x1b")
	a.wantResult("c1: option 1\nc2: option 3\nc3: Blue")
}

// The sheet breaks this command where a row is full and the next word begins with dashes.
func TestAnAnswerCountsOnlyOnceAllOfALongCommandWasShown(t *testing.T) {
	t.Parallel()
	const flags = 100
	command := "run_checks"
	for i := range flags {
		command += fmt.Sprintf(" --flag%04d", i)
	}
	input, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		t.Fatal(err)
	}
	a := askWith(t, run("c1", string(input)))
	a.waitQuestion(asked)
	a.prefix("C") // away from the agent's own dialog
	a.waitBadge("2")
	a.waitPrompts(1)
	a.resize(60, 16)
	a.waitUntil("the smaller screen", func(string) bool { return strings.Contains(a.lines()[15], "keys") })
	var emu *cvt.Emulator
	a.Look(func(e *cvt.Emulator) { emu = e })
	var frames strings.Builder
	// Nothing changes the emulator meanwhile, so it needs no Look, which would wait for good.
	a.Tap(func([]byte) {
		// The emulator still has the frame before this output.
		for y := range emu.Height() {
			for x := range emu.Width() {
				if c := emu.CellAt(x, y); c != nil {
					frames.WriteString(c.Content)
				}
			}
			frames.WriteByte('\n')
		}
	})
	a.prefix("a")
	a.waitFor("run_checks")
	a.send(strings.Repeat(" ", 30))
	a.waitUntil("the end of the question", func(s string) bool {
		if strings.Contains(s, "1-3 answer") {
			return true
		}
		a.send(" ")
		return false
	})
	a.waitUntil("the answer", func(string) bool {
		a.send("1")
		return a.read("result") != ""
	})
	a.Tap(nil)
	// The agent's own dialog breaks a line within a word.
	seen := strings.NewReplacer(" ", "", "\n", "").Replace(frames.String() + a.screen())
	var never []string
	for i := range flags {
		if flag := fmt.Sprintf("--flag%04d", i); !strings.Contains(seen, flag) {
			never = append(never, flag)
		}
	}
	if len(never) > 0 {
		t.Errorf("answered, though %d of %d flags were never on the screen: %v", len(never), flags, never)
	}
}

// An agent runs floe as its user does, so only its window tells the two apart.
func TestAnAgentCannotApproveWhatAnotherAsks(t *testing.T) {
	t.Parallel()
	a := askWith(t, run("c1", runTouch))
	q := a.waitQuestion(asked)
	a.mustFloe("new-window", "--no-focus", "--", "/bin/sleep", "600")
	if r := a.floeIn(2, "agent", "report", "working", "--kind", "helper"); r.code != 0 {
		t.Fatalf("%+v", r)
	}
	a.refused(a.floeIn(2, "agent", "answer", "--id", q.ID, "1:1", "1"), "only the user can")
	a.refused(a.floeIn(2, "send-keys", "-t", "1:1", "1"), "only the user can")
	if got := a.read("keys"); got != "" {
		t.Fatalf("typed %s", got)
	}
	if r := a.answer(q.ID, "1"); r.code != 0 {
		t.Fatalf("the user's own answer: %+v", r)
	}
}

// A shell takes its own settings of the terminal back when a program is stopped. That
// left a fake agent without its keys when macOS stopped it as it started: see
// shellProfile.
func TestAFakeAgentThatWasStoppedGetsItsKeys(t *testing.T) {
	t.Parallel()
	a := askWith(t, ask("c1", askColor))
	pid, err := strconv.Atoi(strings.TrimSpace(a.read("pid")))
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Kill(pid, syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	a.waitFor("Stopped")
	// dash leaves the terminal raw, where enter ends no line, and takes all that is
	// typed before the agent is back in front for its own.
	a.send("fg\n")
	a.waitUntil("the agent to be back in front", func(string) bool {
		stat, _ := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
		return strings.Contains(string(stat), "+") && !strings.Contains(string(stat), "T")
	})
	a.send("2")
	a.wantResult("c1: Blue")
}
