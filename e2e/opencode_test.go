package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// floe's plugins for these say the same, as recorded from OpenCode itself.
func TestTheAgentsWithAPluginAreFollowed(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"opencode", "kilo"} {
		t.Run(kind, func(t *testing.T) {
			tm := startPlayer(t, kind, "HOOKING "+plainPlayer, "ready")
			tm.leaveWindow()
			var lines []string
			// until tells what the plugin said up to a line with some text.
			until := func(text string) {
				t.Helper()
				for len(lines) > 0 {
					line := lines[0]
					lines = lines[1:]
					tm.play("1", playerRequest{Tell: line})
					if strings.Contains(line, text) {
						return
					}
				}
				t.Fatalf("the plugin did not say %s", text)
			}
			load := func(name string) {
				t.Helper()
				said, err := os.ReadFile(filepath.Join("..", "internal", "adapter", "hooks", "testdata", "opencode-2.5.1", name+".said"))
				if err != nil {
					t.Fatal(err)
				}
				lines = strings.Split(strings.TrimSpace(string(said)), "\n")
			}

			load("nested-subagent-asks")
			until(`"started","conversation"`)
			tm.waitStatusOf("1:1", kind+"  idle")
			until(`"turn_started"`)
			tm.waitStatusOf("1:1", kind+"  working")
			until(`"asked"`)
			tm.waitStatusOf("1:1", kind+"  blocked")
			tm.waitSidebar("  └ ? Survey please run")
			tm.waitAsks("shell: touch probe-file")
			t.Logf("asking:\n%s", tm.screen())
			until(`"settled"`)
			tm.waitStatusOf("1:1", kind+"  working")
			until(`"child_ended"`)
			until(`"turn_ended"`)
			tm.waitStatusOf("1:1", kind+"  done")

			load("question-answered-then-dismissed")
			until(`"asked"`)
			tm.waitAsks("Which color?")
			until(`"settled"`)
			until(`"turn_ended"`)
			tm.waitStatusOf("1:1", kind+"  done")

			load("turn-fails")
			until(`"turn_ended"`)
			tm.waitStatusOf("1:1", kind+"  failed")
			tm.waitFor("─ the model is broken ─")
			tm.mustFloe("send-keys", "-t", "1:1", "exit", "enter")
			tm.waitUntil("it to be gone", func(string) bool { return tm.agentStatus("1:1") == "" })
		})
	}
}

// answerIn returns the ID of the answer that a line gives a request.
func answerIn(t *testing.T, line, request string, pick int) string {
	t.Helper()
	var got struct {
		Event, Answer, Request string
		Answers                []struct{ Picks []int }
	}
	if err := json.Unmarshal([]byte(line), &got); err != nil {
		t.Fatalf("%q: %v", line, err)
	}
	if got.Event != "answer" || !strings.HasPrefix(got.Request, request) || len(got.Answers) != 1 || got.Answers[0].Picks[0] != pick {
		t.Fatalf("it was told %s", line)
	}
	return got.Answer
}

// OpenCode is answered by the ID of its request, so nothing of it need show. The
// lines are what floe's plugin said of what OpenCode asked.
func TestAnswerOpenCodeByRequest(t *testing.T) {
	t.Parallel()
	a := &asking{term: startPlayer(t, "opencode", "HOOKING "+plainPlayer, "ready")}
	a.leaveWindow()
	said, err := os.ReadFile(filepath.Join("..", "internal", "adapter", "hooks", "testdata", "opencode-2.5.1", "asks-in-full.said"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(said)), "\n")
	// asks tells up to the next request, and what floe then has for it.
	asks := func(text string) *questionSeen {
		t.Helper()
		for i, line := range lines {
			a.play("1", playerRequest{Tell: line})
			if strings.Contains(line, `"asked"`) {
				lines = lines[i+1:]
				// The first line may still be on its way to floe.
				a.waitStatusOf("1:1", "opencode  blocked")
				return a.waitQuestion(func(q *questionSeen) bool { return q != nil && strings.Contains(q.Items[0].Text, text) })
			}
		}
		t.Fatal("it asks no more")
		return nil
	}
	hears := func(request string, pick int) string {
		t.Helper()
		return answerIn(t, a.play("1", playerRequest{Hear: true}), request, pick)
	}
	became := func(answer, how string) {
		t.Helper()
		a.play("1", playerRequest{Tell: fmt.Sprintf(`{"event":"answer_result","answer":%q,%s}`, answer, how)})
	}
	answer := func(q *questionSeen, option string) <-chan ran {
		done := make(chan ran, 1)
		go func() { done <- a.answer(q.ID, option) }()
		return done
	}

	directory := asks("/etc/*")
	done := answer(directory, "1")
	became(hears("per_2aa98a337", 1), `"how":"accepted"`)
	if r := <-done; r.code != 0 || r.stdout+r.stderr != "" {
		t.Fatalf("%+v", r)
	}
	a.waitStatusOf("1:1", "opencode  working")

	// The same call asks again, for something else.
	command := asks("$ cat hosts && echo ok")
	a.refused(a.answer(directory.ID, "1"), "no longer asks")
	done = answer(command, "2")
	became(hears("per_2aa98a6b2", 2), `"how":"refused","why":"not today"`)
	a.refused(<-done, "not today")
	// Whoever is in its window is faster.
	done = answer(command, "1")
	late := hears("per_2aa98a6b2", 1)
	a.play("1", playerRequest{Tell: lines[0]})
	became(late, `"how":"gone"`)
	a.refused(<-done, "no longer asks")

	// All files of an edit are there, though OpenCode shows only the first.
	asks("Delete b.txt")
	a.prefix("a")
	a.waitFor("Create c.txt")
	t.Logf("asking:\n%s", a.screen())
	a.waitFor("1-2 answer")
	heard := make(chan string, 1)
	go func() { heard <- a.play("1", playerRequest{Hear: true}) }()
	var given string
	a.waitUntil("OpenCode to be told", func(string) bool {
		select {
		case line := <-heard:
			given = answerIn(t, line, "per_2aa98aaf9", 1)
			return true
		default:
			a.send("1")
			return false
		}
	})
	became(given, `"how":"accepted"`)
	a.waitStatusOf("1:1", "opencode  working")
}

func TestAgentInstallPutsAPluginInItsPlace(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	for kind, env := range map[string]string{"opencode": "OPENCODE_CONFIG_DIR", "kilo": "KILO_CONFIG_DIR"} {
		home := t.TempDir()
		tm.env = append(tm.env, env+"="+home)
		dir := filepath.Join(home, "plugins")
		says := func(want string, args ...string) {
			t.Helper()
			if out := tm.mustFloe(args...); !strings.Contains(out, want) {
				t.Fatalf("%q does not say %q:\n%s", args, want, out)
			}
		}
		says("floe goes by the screen of these", "agent", "status")
		says("Added floe's plugin to "+dir, "agent", "install", kind)
		says(" installed in "+dir, "agent", "status")
		says("already in "+dir, "agent", "install", kind)

		agent := filepath.Join(dir, "floe", "agent.js")
		if err := os.WriteFile(agent, []byte("// Installed by floe: an older one"), 0o644); err != nil {
			t.Fatal(err)
		}
		says(" out of date in "+dir, "agent", "status")
		says("Added floe's plugin to "+dir, "agent", "install", kind)
		says(" installed in "+dir, "agent", "status")

		tm.mustFloe("agent", "uninstall", kind)
		if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
			t.Errorf("uninstall left %v, %v", left, err)
		}
	}
}
