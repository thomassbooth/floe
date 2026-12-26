package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Kilo Code is answered by the ID of its request. The lines are what floe's plugin
// said of what a real one asked.
func TestAnswerKiloCodeByRequest(t *testing.T) {
	t.Parallel()
	a := &asking{term: startPlayer(t, "kilo", "HOOKING "+plainPlayer, "ready")}
	a.leaveWindow()
	said, err := os.ReadFile(filepath.Join("..", "internal", "adapter", "hooks", "testdata", "kilo-7.11.3", "asks-in-full.said"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(said)), "\n")
	// asks tells up to a request, and what floe then has for it.
	asks := func(text string) *questionSeen {
		t.Helper()
		for i, line := range lines {
			a.play("1", playerRequest{Tell: line})
			if strings.Contains(line, `"asked"`) {
				lines = lines[i+1:]
				a.waitStatusOf("1:1", "kilo  blocked")
				return a.waitQuestion(func(q *questionSeen) bool { return q != nil && strings.Contains(q.Items[0].Text, text) })
			}
		}
		t.Fatal("it asks no more")
		return nil
	}
	hears := func(want string) string {
		t.Helper()
		line := a.play("1", playerRequest{Hear: true})
		if !strings.Contains(line, want) {
			t.Fatalf("it was told %s, want %s", line, want)
		}
		_, id, _ := strings.Cut(line, `"answer":"`)
		id, _, _ = strings.Cut(id, `"`)
		return id
	}
	became := func(answer, how string) {
		t.Helper()
		a.play("1", playerRequest{Tell: fmt.Sprintf(`{"event":"answer_result","answer":%q,%s}`, answer, how)})
	}
	answer := func(q *questionSeen, options ...string) <-chan ran {
		done := make(chan ran, 1)
		go func() { done <- a.answer(q.ID, options...) }()
		return done
	}

	command := asks("$ echo one && echo two")
	if last := command.Items[0].Options[2]; last.Label != "Reject" || !strings.Contains(last.Description, "everything else this session") {
		t.Errorf("rejecting is offered as %+v", last)
	}
	done := answer(command, "1")
	became(hears(`"answers":[{"picks":[1]}]`), `"how":"refused","why":"Kilo Code takes this answer only in its window"`)
	a.refused(<-done, "only in its window")
	done = answer(command, "1")
	became(hears(`"answers":[{"picks":[1]}]`), `"how":"accepted"`)
	if r := <-done; r.code != 0 || r.stdout+r.stderr != "" {
		t.Fatalf("%+v", r)
	}
	a.waitStatusOf("1:1", "kilo  working")

	asks("+goodbye")
	a.prefix("a")
	a.waitFor("Edit b.txt")
	a.waitFor("1-2 answer")
	t.Logf("asking:\n%s", a.screen())
	a.send("\x1b")

	questions := asks("Which database")
	done = answer(questions, "2", "1,3")
	became(hears(`"answers":[{"picks":[2]},{"picks":[1,3]}]`), `"how":"accepted"`)
	if r := <-done; r.code != 0 {
		t.Fatalf("%+v", r)
	}
	a.waitStatusOf("1:1", "kilo  working")
}

// The end of a question that does not fit is cut off, footer and all, as Kilo
// Code 7.11.3 draws it. Without its plugin, floe has only that to go by.
func TestAKiloCodeQuestionTooTallForItsWindowIsSeen(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "kilo", "HOOKING "+plainPlayer, "ready")
	rows := []string{"\x1b[2J\x1b[H", "  ┃", "  ┃  Which of these layouts reads best to you?", "  ┃"}
	for i := 1; i <= 11; i++ {
		rows = append(rows, fmt.Sprintf("  ┃  %d. Option %d", i, i), fmt.Sprintf("  ┃     Description %d", i))
	}
	tm.play("1", playerRequest{Do: "print " + strings.Join(rows, "\r\n")})
	tm.waitFor("11. Option 11")
	tm.waitStatusOf("1:1", "kilo  blocked")
	tm.play("1", playerRequest{Do: "print " + strings.Join([]string{"\x1b[2J\x1b[H", "  1. Option 1", "  2. Option 2", "", "  ┃", "  ┃  Code · Fake", "  ╹▀▀▀▀▀▀▀▀▀▀▀▀▀▀"}, "\r\n")})
	tm.waitUntil("it to ask no more", func(string) bool { return !strings.Contains(tm.agentStatus("1:1"), "blocked") })
}
