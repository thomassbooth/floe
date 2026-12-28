package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestAgentInstallExtensions(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	home := t.TempDir()
	// Both agents go by it. The skill goes to a home of this test's own, as
	// others put theirs in the one they share and take it away again.
	tm.env = append(tm.env, "HOME="+t.TempDir(), "PI_CODING_AGENT_DIR="+home, "OMP_PROFILE=", "PI_PROFILE=", "CODEX_HOME="+t.TempDir(), "CLAUDE_CONFIG_DIR="+t.TempDir())
	dir := filepath.Join(home, "extensions")
	mine := filepath.Join(dir, "mine.ts")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("export default () => {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	says := func(want string, args ...string) {
		t.Helper()
		if out := tm.mustFloe(args...); !strings.Contains(out, want) {
			t.Fatalf("%q does not say %q:\n%s", args, want, out)
		}
	}
	for _, name := range []string{"pi", "omp"} {
		file := filepath.Join(dir, "floe-"+name+".js")
		says("floe goes by the screen of these", "agent", "status")
		says("Added floe's extension to "+dir, "agent", "install", name)
		says("already in "+dir, "agent", "install", name)
		installed, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, append(installed, "// older\n"...), 0o644); err != nil {
			t.Fatal(err)
		}
		says("out of date in "+dir+"; floe agent install "+name, "agent", "status")
		says("Added floe's extension to "+dir, "agent", "install", name)
		if again, _ := os.ReadFile(file); string(again) != string(installed) {
			t.Fatalf("an update left:\n%s", again)
		}
	}
	says("Removed floe's extension from "+dir, "agent", "uninstall", "pi")
	says("Removed floe's extension from "+dir, "agent", "uninstall", "omp")
	if left, _ := os.ReadDir(dir); len(left) != 1 || left[0].Name() != "mine.ts" {
		t.Errorf("uninstalling left %v", left)
	}
}

// saidBy returns what floe's extension for an agent writes, as the tests of
// package hooks have it.
func saidBy(t *testing.T, name string) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "internal", "adapter", "hooks", "testdata", "extensions", name+".said.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// tellUntil has the agent in window 1 say lines up to the first with the text
// given, and returns the rest.
func (tm *term) tellUntil(lines []string, text string) []string {
	tm.t.Helper()
	for i, line := range lines {
		tm.play("1", playerRequest{Tell: line})
		if strings.Contains(line, text) {
			return lines[i+1:]
		}
	}
	tm.t.Fatalf("no line has %q", text)
	return nil
}

func TestPiIsFollowedByItsExtension(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "pi", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	said := tm.tellUntil(saidBy(t, "pi-1.11.0"), `"asked"`)
	tm.waitStatusOf("1:1", "blocked")
	tm.waitAsks("Allow make?")
	said = tm.tellUntil(said, `"settled"`)
	tm.waitStatusOf("1:1", "working")
	said = tm.tellUntil(said, `"turn_ended"`)
	tm.waitStatusOf("1:1", "done")
	said = tm.tellUntil(said, `"turn_ended"`)
	tm.waitStatusOf("1:1", "failed")
	tm.waitFor("─ 529 overloaded ─")
	tm.tellUntil(said, `"tool":"read"`)
	tm.waitStatusOf("1:1", "working")
}

func TestOMPIsFollowedByItsExtension(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "omp", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	said := tm.tellUntil(saidBy(t, "omp-19.8.12"), `"asked"`)
	tm.waitStatusOf("1:1", "blocked")
	tm.waitAsks("OMP needs your permission to use bash")
	said = tm.tellUntil(said, `"asked"`)
	tm.waitAsks("Which store?")
	// It waits for the subagent in the background, and goes on once that is done.
	said = tm.tellUntil(said, `"tool_ended","turn":"1","call":"t3"`)
	tm.waitSidebar("      Read the docs")
	tm.waitSidebar("      Survey the tests")
	tm.waitStatusOf("1:1", "working")
	said = tm.tellUntil(said, `"child_ended","child":"0-Explore","how":"completed"`)
	tm.waitSidebar("    ✓ Survey the tests")
	tm.waitSidebar("    ✓ Read the docs")
	tm.waitStatusOf("1:1", "working")
	said = tm.tellUntil(said, `"turn_ended"`)
	tm.waitStatusOf("1:1", "done")
	tm.tellUntil(said, `"failed"`)
	tm.waitStatusOf("1:1", "failed")
}

func TestAnswerOMPByRequest(t *testing.T) {
	t.Parallel()
	a := &asking{term: startPlayer(t, "omp", "HOOKING "+plainPlayer, "ready")}
	a.leaveWindow()
	said := saidBy(t, "omp-19.8.14")
	asks := func(text string) *questionSeen {
		t.Helper()
		said = a.tellUntil(said, `"asked"`)
		a.waitStatusOf("1:1", "blocked")
		return a.waitQuestion(func(q *questionSeen) bool { return q != nil && strings.Contains(q.Items[0].Text, text) })
	}
	answered := func(q *questionSeen, request string, pick int) {
		t.Helper()
		done := make(chan ran, 1)
		go func() { done <- a.answer(q.ID, strconv.Itoa(pick)) }()
		id := answerIn(t, a.play("1", playerRequest{Hear: true}), request, pick)
		a.play("1", playerRequest{Tell: fmt.Sprintf(`{"event":"answer_result","answer":%q,"how":"accepted"}`, id)})
		if r := <-done; r.code != 0 || r.stdout+r.stderr != "" {
			t.Fatalf("%+v", r)
		}
	}

	command := asks("$ echo hi")
	answered(command, "approval-2", 2)
	// OMP's own dialog has only the name of the file.
	edit := asks("Replace with:\n  goodbye")
	a.refused(a.answer(command.ID, "1"), "no longer asks")
	a.prefix("a")
	a.waitFor("Edit b.txt")
	a.waitFor("1-2 answer")
	t.Logf("asking:\n%s", a.screen())
	a.send("\x1b")
	answered(edit, "approval-4", 1)
	answered(asks("1. Print a greeting."), "review-7", 1)
}
