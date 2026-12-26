package e2e

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAgentInstallMastraCodeHooks(t *testing.T) {
	t.Parallel()
	tm := launch(t, 100, 30)
	tm.waitFor(" 1 sh ")
	home := t.TempDir()
	tm.env = append(tm.env, "HOME="+home, "CODEX_HOME="+t.TempDir(), "CLAUDE_CONFIG_DIR="+t.TempDir())
	file := filepath.Join(home, ".mastracode", "hooks.json")
	says := func(want string, args ...string) {
		t.Helper()
		if out := tm.mustFloe(args...); !strings.Contains(out, want) {
			t.Fatalf("%q does not say %q:\n%s", args, want, out)
		}
	}
	says("floe goes by the screen of these", "agent", "status")
	says("Added floe's hooks to "+file, "agent", "install", "mastracode")
	says("installed in "+file, "agent", "status")
	says("already in "+file, "agent", "install", "mastracode")
	says("Removed floe's hooks from "+file, "agent", "uninstall", "mastracode")
	if after, _ := os.ReadFile(file); string(after) != "{}\n" {
		t.Fatalf("after uninstall:\n%s", after)
	}
}

func TestMastraCodeIsFollowedByItsHooks(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "mastracode", "HOOKING "+plainPlayer, "ready")
	tm.leaveWindow()
	hook := func(input string) {
		t.Helper()
		tm.play("1", playerRequest{Kind: "mastracode", Input: input})
	}
	hook(`{"hook_event_name":"AgentStart","run_id":"r1"}`)
	tm.waitStatusOf("1:1", "working")
	hook(`{"hook_event_name":"PermissionRequest","run_id":"r1","permission_kind":"ask_question","tool_call_id":"c1","tool_name":"ask_user","tool_input":{"question":"Which store?"}}`)
	tm.waitStatusOf("1:1", "blocked")
	tm.waitAsks("Which store?")
	hook(`{"hook_event_name":"AgentEnd","run_id":"r1","stop_reason":"suspended"}`)
	hook(`{"hook_event_name":"PermissionResult","run_id":"r1","permission_kind":"ask_question","tool_call_id":"c1","tool_name":"ask_user","decision":"answered"}`)
	hook(`{"hook_event_name":"AgentStart","run_id":"r2"}`)
	tm.waitStatusOf("1:1", "working")
	hook(`{"hook_event_name":"SubagentStart","run_id":"r2","tool_call_id":"a1","agent_type":"explore","task":"Survey the tests"}`)
	tm.waitSidebar("  └ • Survey the tests")
	hook(`{"hook_event_name":"SubagentEnd","run_id":"r2","tool_call_id":"a1","agent_type":"explore","result":"ok","is_error":false,"duration_ms":5}`)
	tm.waitSidebar("  └ ✓ Survey the tests")
	hook(`{"hook_event_name":"AgentEnd","run_id":"r2","stop_reason":"complete"}`)
	tm.waitStatusOf("1:1", "done")
	hook(`{"hook_event_name":"AgentStart","run_id":"r3"}`)
	hook(`{"hook_event_name":"AgentEnd","run_id":"r3","stop_reason":"error"}`)
	tm.waitStatusOf("1:1", "failed")
}

// mastraPlayer as an argument has it ask as MastraCode 0.52.3 does without its YOLO
// mode: whether it may ask a question, then the question, then to run a command.
const mastraPlayer = "--asks"

// Captured in a window of 50 columns.
const (
	mastraTop    = "▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄▄\n"
	mastraBottom = "▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀▀\n build · fake/fake · 0/70k 0% · /…/proj (main)"
	mastraWorks  = "\n • working  1s · esc to interrupt\n" + mastraTop
	mastraMayAsk = "▎ Which database should the service use?\n▎\n▎   Postgres\n▎   SQLite\n▎ …\n" + mastraWorks +
		" Allow?\n y yes  ·  a always allow category  ·  Y YOLO\n n no\n" + mastraBottom
	mastraAsks  = "▎ Which database should the service use?\n▎\n▎ Pick an answer below\n" + mastraWorks
	mastraHint  = "\n Enter to select · Esc to skip\n" + mastraBottom
	mastraMayDo = "▎ Allow execute_command?\n▎   description: Saying hi\n▎   command: echo hi\n" + mastraWorks +
		" y yes  ·  a always allow Execute  ·  Y YOLO\n n no\n" + mastraBottom
	mastraRests = "  done\n\n" + mastraTop + " →\n" + mastraBottom
	// At 50x16 a list of twelve fills the window.
	mastraFull = mastraTop + ` → Option 1 with a fairly long label that wraps
   Description 1 which also goes on for quite a
   while so that it needs more than one row
   Option 2 with a fairly long label that wraps
   Description 2 which also goes on for quite a
   while so that it needs more than one row
   Option 3 with a fairly long label that wraps
   Description 3 which also goes on for quite a
   while so that it needs more than one row
   Option 4 with a fairly long label that wraps
   Description 4 which also goes on for quite a
   while so that it needs more than one row
   Option 5 with a fairly long label that wraps
` + mastraBottom
)

// asksAsMastra ends with all the keys that it got.
func (p *player) asksAsMastra() {
	stty("-icanon", "-echo", "-icrnl")
	defer stty("sane")
	show := func(screen string) { fmt.Print("\x1b[2J\x1b[H" + screen) }
	hook := func(event, kind, tool, rest string) {
		p.hook(playerRequest{Kind: p.kind, Input: `{"hook_event_name":"` + event + `","run_id":"r1","cwd":"/srv/proj","tool_call_id":"c1","permission_kind":"` +
			kind + `","tool_name":"` + tool + `",` + rest + `}`})
	}
	const (
		question = `"tool_input":{"question":"Which database should the service use?","options":[{"label":"Postgres","description":"What the rest of the stack uses"},{"label":"SQLite","description":"A single file","recommended":true}],"selectionMode":"single_select"}`
		command  = `"tool_input":{"description":"Saying hi","command":"echo hi"}`
	)
	var keys []string
	key := func() string {
		buf := make([]byte, 16)
		n, err := os.Stdin.Read(buf)
		if err != nil {
			os.Exit(1)
		}
		keys = append(keys, string(buf[:n]))
		return string(buf[:n])
	}
	for _, step := range []struct{ kind, tool, input, screen string }{
		{"tool_approval", "ask_user", question, mastraMayAsk},
		{"ask_question", "ask_user", question, ""},
		{"tool_approval", "execute_command", command, mastraMayDo},
	} {
		if step.kind == "tool_approval" && step.tool == "ask_user" {
			p.hook(playerRequest{Kind: p.kind, Input: `{"hook_event_name":"AgentStart","run_id":"r1"}`})
		}
		hook("PermissionRequest", step.kind, step.tool, step.input)
		rows, at := []string{"Postgres  What the rest of the stack uses", "SQLite  (recommended)  A single file", "✎ Custom response..."}, 0
		for asks := true; asks; {
			if step.screen != "" {
				show(step.screen)
				k := key()
				asks = k != "y" && k != "n"
				continue
			}
			list := ""
			for i, r := range rows {
				list += map[bool]string{true: " → ", false: "   "}[i == at] + r + "\n"
			}
			show(mastraAsks + list + mastraHint)
			switch key() {
			case "\x1b[B", "\x1bOB":
				at = (at + 1) % len(rows)
			case "\x1b[A", "\x1bOA":
				at = (at + len(rows) - 1) % len(rows)
			case "\r":
				asks = false
			}
		}
		hook("PermissionResult", step.kind, step.tool, step.input+`,"decision":"approved"`)
	}
	p.hook(playerRequest{Kind: p.kind, Input: `{"hook_event_name":"AgentEnd","run_id":"r1","stop_reason":"complete"}`})
	show(fmt.Sprintf("  keys %q\n", keys) + mastraRests)
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestAnswerMastraCode(t *testing.T) {
	t.Parallel()
	a := &asking{term: startPlayer(t, "mastracode", "HOOKING "+mastraPlayer, "Allow?")}
	next := func(text string, not ...string) *questionSeen {
		t.Helper()
		return a.waitQuestion(func(q *questionSeen) bool {
			return q != nil && !slices.Contains(not, q.ID) && strings.Contains(q.Items[0].Header+"\n"+q.Items[0].Text, text)
		})
	}
	answers := func(q *questionSeen, answer string) {
		t.Helper()
		if r := a.answer(q.ID, answer); r.code != 0 {
			t.Fatalf("%+v", r)
		}
	}
	may := next("Allow?\nWhich database")
	if o := may.Items[0].Options; may.Kind != "permission" || len(o) != 3 || o[0].Label != "yes" || o[1].Label != "always allow category" || o[2].Label != "no" {
		t.Fatalf("whether it may ask: %+v", may)
	}
	if r := a.answer(may.ID, "2"); r.code == 0 || !strings.Contains(r.stderr, "only be picked in the agent's window") {
		t.Fatalf("to allow all: %+v", r)
	}
	answers(may, "1")
	asks := next("Which database", may.ID)
	if it := asks.Items[0]; asks.Kind != "choice" || !it.FreeText || len(it.Options) != 2 || it.Options[1].Description != "(recommended) A single file" {
		t.Fatalf("the question: %+v", asks)
	}
	a.refused(a.answer(may.ID, "1"), "no longer asks")
	answers(asks, "2")
	runs := next("command: echo hi", may.ID, asks.ID)
	if dir := runs.Items[0].Dir; dir != "/srv/proj" {
		t.Fatalf("it runs in %q", dir)
	}
	answers(runs, "3")
	a.waitFor(`keys ["y" "\x1b[B" "\r" "n"]`)
	a.waitStatusOf("1:1", "idle")
}

// It has no room for the question there, nor for what would answer it.
func TestAMastraCodeListThatFillsAShortWindowAsks(t *testing.T) {
	t.Parallel()
	tm := startPlayer(t, "mastracode", "HOOKING "+plainPlayer, "ready")
	tm.resize(120, 19)
	tm.does(1, "draw full")
	tm.waitStatusOf("1:1", "blocked")
	tm.does(1, "draw rest")
	tm.waitStatusOf("1:1", "idle")
}
