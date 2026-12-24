package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sidebarWidth = 31

// sidebarSpace is the column the windows start at, past the gap.
const sidebarSpace = sidebarWidth + 1

// sidebarTop is the row of the first heading, past the padding.
const sidebarTop = 1

// sidebar leaves out the arrows of open headings, which nearly all are.
func (tm *term) sidebar() []string {
	var out []string
	for _, l := range tm.sidebarWithArrows() {
		out = append(out, strings.Replace(l, "▾", " ", 1))
	}
	return out
}

func (tm *term) sidebarWithArrows() []string {
	var out []string
	for _, l := range tm.lines() {
		r := []rune(l)
		out = append(out, strings.TrimRight(string(r[:min(len(r), sidebarWidth)]), " "))
	}
	return out[:len(out)-1] // the status bar runs under it
}

func (tm *term) sidebarRow(prefix string) int {
	for y, l := range tm.sidebar() {
		if strings.HasPrefix(l, prefix) {
			return y
		}
	}
	return -1
}

func (tm *term) waitSidebar(prefix string) {
	tm.t.Helper()
	tm.waitUntil(fmt.Sprintf("the sidebar to show %q", prefix), func(string) bool { return tm.sidebarRow(prefix) >= 0 })
}

// agentlessWindows has two plain shells side by side, window 2 focused.
func agentlessWindows(t *testing.T, w, h int) *term {
	tm := launchWith(t, options{w: w, h: h, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	return tm
}

// startAgent runs a program in the focused window and reports it working:
// with only a shell at its prompt, floe would take the agent as gone.
func (tm *term) startAgent(pane int) {
	tm.t.Helper()
	tm.typeLine("sleep 600")
	// Wait for the shell to start the program, or its next prompt could
	// still be on its way and end the agent.
	tm.waitFor("$ sleep 600")
	tm.reportFrom(pane, "working", "claude", "")
}

// sidebarWindows has an agent in window 1 and a focused plain shell in
// window 2. Window 1 is renamed after the agent's program once floe
// notices it, so checks name it by its number.
func sidebarWindows(t *testing.T) *term {
	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.startAgent(1)
	tm.waitSidebar("▌• 1 ")
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	tm.waitSidebar(" • 1 ")
	return tm
}

func (tm *term) noSidebar() {
	tm.t.Helper()
	if l := tm.lines()[sidebarTop]; strings.HasPrefix(l, " 1 ") {
		tm.t.Fatalf("the sidebar should be gone:\n%s", tm.screen())
	}
}

func TestASessionWithoutAgentsHasNoSidebar(t *testing.T) {
	tm := agentlessWindows(t, 120, 30)
	// The windows split the whole width between them.
	tm.waitCell(0, 0, "╭")
	tm.waitCell(59, 0, "╮")
	tm.waitCell(119, 0, "╮")
	tm.noSidebar()

	// The key that shows the sidebar says why it does not.
	tm.prefix("b")
	tm.prefix("b")
	tm.waitFor("the sidebar shows while agents run")
	tm.waitCell(0, 0, "╭")
	tm.noSidebar()
}

func TestTheSidebarComesAndGoesWithAnAgent(t *testing.T) {
	for _, size := range []struct{ w, h int }{{120, 30}, {100, 16}} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			tm := agentlessWindows(t, size.w, size.h)
			tm.waitCell(0, 0, "╭")
			tm.noSidebar()

			// Claude Code starts in window 2 and works on a prompt with
			// two subagents, one of which has finished.
			tm.typeLine("sleep 600")
			tm.waitFor("$ sleep 600")
			for _, in := range []string{
				`{"hook_event_name":"UserPromptSubmit","prompt":"fix the login bug"}`,
				`{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"Map the auth flow","subagent_type":"Explore","prompt":"..."}}`,
				`{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"t2","tool_input":{"description":"Draft the fix","subagent_type":"Plan","prompt":"..."}}`,
				`{"hook_event_name":"PreToolUse","agent_id":"a1","agent_type":"Explore","tool_name":"Grep","tool_use_id":"t3","tool_input":{"pattern":"login"}}`,
				`{"hook_event_name":"PreToolUse","agent_id":"a2","agent_type":"Plan","tool_name":"Read","tool_use_id":"t4","tool_input":{"file_path":"/src/auth/session.go"}}`,
				`{"hook_event_name":"SubagentStop","agent_id":"a2","agent_type":"Plan","last_assistant_message":"**Plan ready:** check the token expiry first"}`,
				`{"hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"t2","tool_input":{"description":"Draft the fix","subagent_type":"Plan"},"tool_response":{"agentId":"a2","status":"completed"}}`,
			} {
				tm.hook(2, in)
			}
			// The plain shell in window 1 gets no entry.
			tm.waitSidebar("▌  └ ✓ Draft the fix")
			want := []string{"", " 1", "", "▌• 2 ", "▌                      working", "▌  ├ • Map the auth flow", "▌  └ ✓ Draft the fix · Plan"}
			for y, w := range want {
				if got := tm.sidebar()[y]; !strings.HasPrefix(got, w) {
					t.Errorf("sidebar row %d is %q, want it to start with %q", y, got, w)
				}
			}
			for y, l := range tm.sidebar()[len(want):] {
				if l != "" {
					t.Errorf("sidebar row %d should be blank: %q", len(want)+y, l)
				}
			}
			// The windows share what is right of it.
			tm.waitCell(sidebarSpace, 0, "╭")
			tm.waitCell(size.w-1, 0, "╮")
			t.Logf("with an agent:\n%s", tm.screen())
			if t.Failed() {
				t.FailNow()
			}

			// The agent exits: the sidebar goes and the windows widen.
			tm.send("\x03")
			tm.waitCell(0, 0, "╭")
			tm.waitCell(size.w/2-1, 0, "╮")
			tm.waitCell(size.w-1, 0, "╮")
			tm.noSidebar()
			t.Logf("after the agent:\n%s", tm.screen())
		})
	}
}

func TestTheSidebarListsTheSessionsAgents(t *testing.T) {
	tm := sidebarWindows(t)
	// The heading names the session and counts its agents, and only the
	// window with an agent has an entry.
	if got := tm.sidebar()[sidebarTop]; !strings.HasPrefix(got, " 1 ") || !strings.HasSuffix(got, "• 1") {
		t.Fatalf("heading %q, want the session's name and its agent", got)
	}
	if tm.sidebarRow("▌  2 sh") >= 0 || tm.sidebarRow("   2 sh") >= 0 {
		t.Fatalf("the plain shell should have no entry:\n%s", tm.screen())
	}
	// The windows share what is right of the sidebar.
	tm.waitCell(sidebarSpace, 0, "╭")
	if got := tm.cell(119, 0); got != "╮" {
		t.Fatalf("window 2 should reach the right edge:\n%s", tm.screen())
	}

	// The agent asks something: its marker says so, and the question
	// stays in its window rather than in the sidebar.
	tm.reportFrom(1, "blocked", "claude", "Allow rm?")
	tm.waitSidebar(" ? 1 ")
	if got := tm.sidebar()[sidebarTop]; !strings.HasSuffix(got, "? 1") {
		t.Fatalf("the heading should count the agent asking: %q", got)
	}
	if tm.sidebarRow("   Allow rm?") >= 0 {
		t.Fatalf("the sidebar should leave the question out:\n%s", tm.screen())
	}
	tm.reportFrom(1, "working", "claude", "")
	tm.waitSidebar(" • 1 ")
}

func TestTheSidebarKeyGivesTheWindowsItsRoom(t *testing.T) {
	tm := sidebarWindows(t)
	tm.waitCell(sidebarSpace, 0, "╭")

	tm.prefix("b")
	tm.waitCell(0, 0, "╭")
	tm.waitCell(119, 0, "╮")
	if tm.sidebarRow(" • 1 ") >= 0 {
		t.Fatalf("the sidebar should be gone:\n%s", tm.screen())
	}
	// The windows split the whole width between them now.
	tm.waitCell(59, 0, "╮")

	tm.prefix("b")
	tm.waitSidebar(" • 1 ")
	tm.waitCell(sidebarSpace, 0, "╭")
	tm.waitCell(119, 0, "╮")
}

func TestTheSidebarSettingTurnsItOff(t *testing.T) {
	config := t.TempDir()
	writeConfigAsIs(t, config, "animations off\nsidebar off\n")
	tm := launchWith(t, options{w: 120, h: 30, config: config, animate: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.startAgent(1)
	tm.waitFor("• 1")
	tm.waitCell(0, 0, "╭")
	tm.waitCell(119, 0, "╮")
	if tm.sidebarRow("▌• 1 ") >= 0 {
		t.Fatalf("sidebar off should hide it:\n%s", tm.screen())
	}

	// Turning it on in the file shows it at once.
	writeConfigAsIs(t, config, "animations off\nsidebar on\n")
	tm.waitSidebar("▌• 1 ")
	tm.waitCell(sidebarSpace, 0, "╭")
	tm.waitCell(119, 0, "╮")

	// Turning it off again gives the room back.
	writeConfigAsIs(t, config, "animations off\nsidebar off\n")
	tm.waitCell(0, 0, "╭")
	tm.waitCell(119, 0, "╮")
	tm.noSidebar()
}

func TestANarrowTerminalHasNoSidebar(t *testing.T) {
	tm := launchWith(t, options{w: 90, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.startAgent(1)
	tm.waitFor("• 1")
	tm.waitCell(0, 0, "╭")
	tm.waitCell(89, 0, "╮")
	tm.noSidebar()
}

func TestAClickInTheSidebarFocusesThatWindow(t *testing.T) {
	tm := sidebarWindows(t)
	tm.click(10, tm.sidebarRow(" • 1 "))
	tm.waitSidebar("▌• 1 ")
	// What is typed now goes to window 1, where the terminal echoes it.
	tm.send("picked")
	tm.waitFor("picked")
	for _, l := range tm.lines() {
		if c := column(l, "picked"); c > 80 {
			t.Fatalf("typing should go to window 1: %q", l)
		}
	}

	// A minimized window comes back when its entry is clicked.
	tm.prefix("m")
	tm.waitUntil("window 1 to hide", func(s string) bool { return !strings.Contains(s, "╭─ 1 ") })
	tm.click(10, tm.sidebarRow(" • 1 "))
	tm.waitFor("╭─ 1 ")
	tm.waitSidebar("▌• 1 ")
}

func TestTheSidebarShowsTheBranchAnAgentIsOn(t *testing.T) {
	repo, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(repo) })
	head := filepath.Join(repo, ".git", "HEAD")
	if err := os.MkdirAll(filepath.Dir(head), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(head, []byte("ref: refs/heads/fix-login\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("cd " + repo + " && " + fakeClaude(t))
	tm.waitSidebar("▌○ 1 claude")
	tm.waitSidebar("▌  ⎇ fix-login            idle")
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt":"fix the login bug"}`)
	tm.waitSidebar("▌  ⎇ fix-login         working")

	if err := os.WriteFile(head, []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tm.waitSidebar("▌  ⎇ main")
	t.Logf("on main:\n%s", tm.screen())
}

func TestTheSidebarShowsTheDirectoryOfAnAgentWithNoBranch(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	dir := filepath.Join(root, "notes")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("cd " + dir + " && " + fakeClaude(t))
	tm.waitSidebar("▌○ 1 claude")
	tm.waitSidebar("▌  notes/                 idle")
	t.Logf("in no repository:\n%s", tm.screen())

	// The branch takes over once there is one.
	head := filepath.Join(dir, ".git", "HEAD")
	if err := os.Mkdir(filepath.Dir(head), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(head, []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tm.waitSidebar("▌  ⎇ main                 idle")
}

func TestTheSidebarListsAgentsInOtherSessions(t *testing.T) {
	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.startAgent(1)
	tm.waitSidebar("▌• 1 ")

	// A new session has no agent of its own, but the one in session 1
	// still shows, under a heading of its session, above session 2.
	tm.prefix("C")
	tm.waitBadge("2")
	tm.waitPrompts(1)
	tm.waitSidebar(" • 1 ")
	tm.waitCell(sidebarSpace, 0, "╭")
	tm.waitCell(119, 0, "╮")
	if got := tm.sidebar()[0]; got != "" {
		t.Errorf("row 0 should be blank: %q", got)
	}
	side := tm.sidebar()[sidebarTop:]
	if !strings.HasPrefix(side[0], " 1") || !strings.HasSuffix(side[0], "• 1") {
		t.Errorf("the first line is %q, want session 1's heading with its agent counted", side[0])
	}
	if side[1] != "" {
		t.Errorf("the line under the heading should be blank: %q", side[1])
	}
	if !strings.HasPrefix(side[2], " • 1 ") {
		t.Errorf("the third line is %q, want session 1's agent under its heading", side[2])
	}
	if got := strings.TrimSpace(side[3]); got != "working" {
		t.Errorf("the fourth line is %q, want the agent's status", got)
	}
	// Session 2 has no agent, so it gets no heading.
	for y, l := range side[4:] {
		if strings.TrimSpace(l) != "" {
			t.Errorf("row %d is %q, want nothing for session 2", sidebarTop+y+4, l)
		}
	}
	t.Logf("in session 2:\n%s", tm.screen())
	if t.Failed() {
		t.FailNow()
	}

	// The agent asks something: its marker says so.
	tm.reportFrom(1, "blocked", "claude", "Allow rm?")
	tm.waitSidebar(" ? 1 ")
	if got := tm.sidebar()[sidebarTop]; !strings.HasSuffix(got, "? 1") {
		t.Fatalf("session 1's heading should count the agent asking: %q", got)
	}
	if tm.sidebarRow("   Allow rm?") >= 0 {
		t.Fatalf("the sidebar should leave the question out:\n%s", tm.screen())
	}
	t.Logf("asking from session 1:\n%s", tm.screen())

	// Clicking it goes to session 1 and focuses the agent's window.
	tm.click(10, tm.sidebarRow(" ? 1 "))
	tm.waitBadge("1")
	tm.waitSidebar("▌? 1 ")
	if !strings.HasPrefix(tm.sidebar()[sidebarTop], " 1") {
		t.Fatalf("the heading should name session 1 now:\n%s", tm.screen())
	}

	// Once the last agent exits, the sidebar goes in every session.
	tm.reportFrom(1, "working", "claude", "")
	tm.waitSidebar("▌• 1 ")
	tm.send("\x03")
	tm.waitCell(0, 0, "╭")
	tm.noSidebar()
	tm.prefix(")")
	tm.waitBadge("2")
	tm.waitCell(0, 0, "╭")
	tm.waitCell(119, 0, "╮")
	if tm.sidebarRow(" • 1 ") >= 0 || tm.sidebarRow(" 1") >= 0 {
		t.Fatalf("the sidebar should be gone in session 2 too:\n%s", tm.screen())
	}
	t.Logf("after the agent:\n%s", tm.screen())
}

func TestTheSidebarKeepsSessionsInOrder(t *testing.T) {
	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.startAgent(1)
	tm.waitSidebar("▌• 1 ")
	tm.prefix("C")
	tm.waitBadge("2")
	tm.waitPrompts(1)
	tm.startAgent(2)
	tm.waitSidebar("▌• 1 ")

	inOrder := func(where string) {
		t.Helper()
		side := tm.sidebar()
		one, two := -1, -1
		for y, l := range side {
			if strings.HasPrefix(l, " 1") && strings.HasSuffix(l, "• 1") {
				one = y
			}
			if strings.HasPrefix(l, " 2") && strings.HasSuffix(l, "• 1") {
				two = y
			}
		}
		if one < 0 || two < 0 || one > two {
			t.Fatalf("%s: want session 1's heading above session 2's:\n%s", where, tm.screen())
		}
		t.Logf("%s:\n%s", where, tm.screen())
	}
	inOrder("in session 2")

	tm.prefix("(")
	tm.waitBadge("1")
	tm.waitSidebar("▌• 1 ")
	inOrder("in session 1")
}

func TestTheSidebarShowsAgentsInOtherSessionsInFull(t *testing.T) {
	repo, err := os.MkdirTemp("/tmp", "mx")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(repo) })
	head := filepath.Join(repo, ".git", "HEAD")
	if err := os.MkdirAll(filepath.Dir(head), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(head, []byte("ref: refs/heads/fix-login\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine("cd " + repo + " && " + fakeClaude(t))
	tm.waitSidebar("▌○ 1 claude")
	for _, in := range []string{
		`{"hook_event_name":"UserPromptSubmit","prompt":"fix the login bug"}`,
		`{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"Map the auth flow","subagent_type":"Explore","prompt":"..."}}`,
		`{"hook_event_name":"SubagentStart","agent_id":"a1","agent_type":"Explore"}`,
	} {
		tm.hook(1, in)
	}
	tm.waitSidebar("▌  ⎇ fix-login")
	tm.waitSidebar("▌  └ • Map the auth flow")
	var mine []string
	for _, l := range tm.sidebar() {
		if l == "" && len(mine) > sidebarTop+2 {
			break
		}
		mine = append(mine, strings.Replace(l, "▌", " ", 1))
	}
	t.Logf("in session 1:\n%s", tm.screen())

	// From session 2, session 1's agent reads the same, less the focus.
	tm.prefix("C")
	tm.waitBadge("2")
	tm.waitPrompts(1)
	tm.waitSidebar(" • 1 claude")
	side := tm.sidebar()
	for y, w := range mine {
		if side[y] != w {
			t.Errorf("sidebar row %d is %q, want %q as in session 1", y, side[y], w)
		}
	}
	t.Logf("in session 2:\n%s", tm.screen())
}

func TestTheSidebarFlagsASubagentThatNeedsYou(t *testing.T) {
	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeClaude(t))
	tm.waitSidebar("▌○ 1 claude")
	for _, in := range []string{
		`{"hook_event_name":"UserPromptSubmit","prompt":"fix the login bug"}`,
		`{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"Map the auth flow","subagent_type":"Explore","prompt":"...","run_in_background":true}}`,
		`{"hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"Map the auth flow","subagent_type":"Explore"},"tool_response":{"isAsync":true,"status":"async_launched","agentId":"a1","description":"Map the auth flow"}}`,
		`{"hook_event_name":"PreToolUse","agent_id":"a1","agent_type":"Explore","tool_name":"Write","tool_use_id":"t2","tool_input":{"file_path":"/elsewhere/notes.txt"}}`,
		`{"hook_event_name":"Notification","agent_id":"a1","agent_type":"Explore","notification_type":"permission_prompt","message":"Claude needs your permission to use Write"}`,
	} {
		tm.hook(1, in)
	}
	tm.waitSidebar("▌  └ ? Map the auth flow")
	row := tm.sidebarRow("▌  └ ? Map the auth flow")
	t.Logf("asking:\n%s", tm.screen())
	// The whole line is in the warning color, the description too, so it
	// stands out from the subagents at work.
	text := strings.Index(tm.sidebar()[row], "Map")
	if got := tm.fg(text, row); !sameColor(got, violetWarn) {
		t.Errorf("the description is %v, want the warning color", got)
	}

	tm.hook(1, `{"hook_event_name":"PostToolUse","agent_id":"a1","agent_type":"Explore","tool_name":"Write","tool_use_id":"t2","tool_input":{"file_path":"/elsewhere/notes.txt"}}`)
	tm.waitSidebar("▌  └ • Map the auth flow")
	row = tm.sidebarRow("▌  └ • Map the auth flow")
	if got := tm.fg(strings.Index(tm.sidebar()[row], "Map"), row); sameColor(got, violetWarn) {
		t.Error("once answered, the description should lose the warning color")
	}
}

// A subagent that hands its report to the agent that started it stops during
// that last tool call, so Claude Code says it stopped before it says that the
// call is done. The agent itself works on for as long as it likes.
func TestASubagentThatHandsBackAReportIsFinished(t *testing.T) {
	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeClaude(t))
	tm.waitSidebar("▌○ 1 claude")
	for _, in := range []string{
		`{"hook_event_name":"UserPromptSubmit","prompt":"fix the login bug"}`,
		`{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"Map the auth flow","subagent_type":"Explore","prompt":"..."}}`,
		`{"hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"Map the auth flow","subagent_type":"Explore"},"tool_response":{"isAsync":true,"status":"async_launched","agentId":"a1","description":"Map the auth flow"}}`,
		`{"hook_event_name":"PreToolUse","tool_name":"Bash","tool_use_id":"t2","tool_input":{"command":"make test"}}`,
		`{"hook_event_name":"PreToolUse","agent_id":"a1","agent_type":"Explore","tool_name":"SubagentHandback","tool_use_id":"t3","tool_input":{}}`,
		`{"hook_event_name":"SubagentStop","agent_id":"a1","agent_type":"Explore","background_tasks":[{"id":"a1","type":"subagent","status":"running","description":"Map the auth flow","agent_type":"Explore"}]}`,
		`{"hook_event_name":"PostToolUse","agent_id":"a1","agent_type":"Explore","tool_name":"SubagentHandback","tool_use_id":"t3","tool_input":{},"tool_response":{}}`,
		// Shows that floe has taken in all of the above.
		`{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"t4","tool_input":{"description":"Draft the fix","subagent_type":"Plan","prompt":"..."}}`,
		`{"hook_event_name":"SubagentStart","agent_id":"a2","agent_type":"Plan"}`,
	} {
		tm.hook(1, in)
	}
	tm.waitSidebar("▌  └ • Draft the fix")
	if tm.sidebarRow("▌  ├ ✓ Map the auth flow") < 0 {
		t.Fatalf("the subagent should be finished:\n%s", tm.screen())
	}

	// Given more to do, it works again.
	tm.hook(1, `{"hook_event_name":"PreToolUse","agent_id":"a1","agent_type":"Explore","tool_name":"Read","tool_use_id":"t5","tool_input":{"file_path":"/src/auth.go"}}`)
	tm.waitSidebar("▌  ├ • Map the auth flow")
}

// Claude Code runs no SubagentStop for a subagent that it stops, only the hook
// of the tool that did it.
func TestASubagentThatIsStoppedIsFinishedAtOnce(t *testing.T) {
	tm := sidebarWindows(t)
	tm.hook(1, `{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"alpha","subagent_type":"general-purpose"}}`)
	tm.hook(1, `{"hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"alpha","subagent_type":"general-purpose"},"tool_response":{"status":"async_launched","agentId":"a1"}}`)
	tm.hook(1, `{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"t2","tool_input":{"description":"beta","subagent_type":"general-purpose"}}`)
	tm.hook(1, `{"hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"t2","tool_input":{"description":"beta","subagent_type":"general-purpose"},"tool_response":{"status":"async_launched","agentId":"a2"}}`)
	tm.waitSidebar("   ├ • alpha")
	tm.waitSidebar("   └ • beta")

	tm.hook(1, `{"hook_event_name":"PostToolUse","tool_name":"TaskStop","tool_use_id":"t3","tool_input":{"task_id":"a1"},"tool_response":{"task_id":"a1","task_type":"local_agent","command":"alpha"}}`)
	tm.waitSidebar("   ├ ✓ alpha")
	tm.waitSidebar("   └ • beta")
}

func TestAFinishedSubagentStaysInTheSidebarForAWhile(t *testing.T) {
	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.typeLine(fakeClaude(t))
	tm.waitSidebar("▌○ 1 claude")
	for _, in := range []string{
		`{"hook_event_name":"UserPromptSubmit","prompt":"fix the login bug"}`,
		`{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"Map the auth flow","subagent_type":"Explore","prompt":"...","run_in_background":true}}`,
		`{"hook_event_name":"PostToolUse","tool_name":"Agent","tool_use_id":"t1","tool_input":{"description":"Map the auth flow","subagent_type":"Explore"},"tool_response":{"isAsync":true,"status":"async_launched","agentId":"a1","description":"Map the auth flow"}}`,
		`{"hook_event_name":"Stop","background_tasks":[{"id":"a1","type":"subagent","status":"running","description":"Map the auth flow","agent_type":"Explore"}]}`,
		`{"hook_event_name":"SubagentStop","agent_id":"a1","agent_type":"Explore"}`,
	} {
		tm.hook(1, in)
	}
	tm.waitSidebar("▌  └ ✓ Map the auth flow")

	// Claude Code wakes itself with a prompt to read what the subagent
	// found, and starts another.
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt":"<task-notification>"}`)
	tm.hook(1, `{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"t2","tool_input":{"description":"Draft the fix","subagent_type":"Plan","prompt":"..."}}`)
	tm.hook(1, `{"hook_event_name":"SubagentStart","agent_id":"a2","agent_type":"Plan"}`)
	tm.waitSidebar("▌  └ • Draft the fix")
	t.Logf("after the wake-up:\n%s", tm.screen())
	if tm.sidebarRow("▌  ├ ✓ Map the auth flow") < 0 {
		t.Fatalf("the finished subagent went at once:\n%s", tm.screen())
	}
}
