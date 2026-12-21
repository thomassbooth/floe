package e2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// sidebarWidth is how many columns the sidebar takes on the left.
const sidebarWidth = 32

// sidebar returns the text of the sidebar's rows.
func (tm *term) sidebar() []string {
	var out []string
	for _, l := range tm.lines() {
		r := []rune(l)
		out = append(out, strings.TrimRight(string(r[:min(len(r), sidebarWidth)]), " "))
	}
	return out[:len(out)-1] // the status bar runs under it
}

// sidebarRow returns the row of the sidebar that starts with prefix, or -1.
func (tm *term) sidebarRow(prefix string) int {
	for y, l := range tm.sidebar() {
		if strings.HasPrefix(l, prefix) {
			return y
		}
	}
	return -1
}

// waitSidebar waits for a row of the sidebar to start with prefix.
func (tm *term) waitSidebar(prefix string) {
	tm.t.Helper()
	tm.waitUntil(fmt.Sprintf("the sidebar to show %q", prefix), func(string) bool { return tm.sidebarRow(prefix) >= 0 })
}

// agentlessWindows starts floe with the sidebar on and two plain shells side by
// side, window 2 with focus.
func agentlessWindows(t *testing.T, w, h int) *term {
	tm := launchWith(t, options{w: w, h: h, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	return tm
}

// startAgent stands in for a coding agent starting in the focused window,
// whose pane is pane: a program runs there, and says it is working. With
// only a shell at its prompt in the window, floe would rightly take the
// agent as gone.
func (tm *term) startAgent(pane int) {
	tm.t.Helper()
	tm.typeLine("sleep 600")
	// Wait for the shell to start the program, or its next prompt could
	// still be on its way and end the agent.
	tm.waitFor("$ sleep 600")
	tm.reportFrom(pane, "working", "claude", "")
}

// sidebarWindows starts floe with the sidebar on and two windows side by
// side right of it: an agent in window 1, and a plain shell in window 2,
// which has focus. Window 1 takes the name of the program standing in for
// the agent once floe notices it, so checks name it by its number.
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

// noSidebar fails the test if any row shows the sidebar's heading, the
// session's name.
func (tm *term) noSidebar() {
	tm.t.Helper()
	if l := tm.lines()[0]; strings.HasPrefix(l, " 1 ") {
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
			// The sidebar comes out with the agent and its subagents, and
			// nothing for the plain shell in window 1.
			tm.waitSidebar("▌  └ ✓ Draft the fix")
			want := []string{" 1", "", "▌• 2 ", "▌  ├ • Map the auth flow", "▌  └ ✓ Draft the fix · Plan"}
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
			tm.waitCell(sidebarWidth, 0, "╭")
			tm.waitCell(size.w-1, 0, "╮")
			t.Logf("with an agent:\n%s", tm.screen())
			if t.Failed() {
				t.FailNow()
			}

			// The agent exits: the sidebar goes, and the windows get the
			// whole width back.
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
	if got := tm.sidebar()[0]; !strings.HasPrefix(got, " 1 ") || !strings.HasSuffix(got, "•1") {
		t.Fatalf("heading %q, want the session's name and its agent", got)
	}
	if tm.sidebarRow("▌  2 sh") >= 0 || tm.sidebarRow("   2 sh") >= 0 {
		t.Fatalf("the plain shell should have no entry:\n%s", tm.screen())
	}
	// The windows share what is right of the sidebar.
	tm.waitCell(sidebarWidth, 0, "╭")
	if got := tm.cell(119, 0); got != "╮" {
		t.Fatalf("window 2 should reach the right edge:\n%s", tm.screen())
	}

	// The agent asks something: its entry says so.
	tm.reportFrom(1, "blocked", "claude", "Allow rm?")
	tm.waitSidebar(" ? 1 ")
	tm.waitSidebar("   Allow rm?")
	if got := tm.sidebar()[0]; !strings.HasSuffix(got, "?1") {
		t.Fatalf("the heading should count the agent asking: %q", got)
	}
	tm.reportFrom(1, "working", "claude", "")
	tm.waitSidebar(" • 1 ")
	if tm.sidebarRow("   Allow rm?") >= 0 {
		t.Fatalf("the question should go once answered:\n%s", tm.screen())
	}
}

func TestTheSidebarKeyGivesTheWindowsItsRoom(t *testing.T) {
	tm := sidebarWindows(t)
	tm.waitCell(sidebarWidth, 0, "╭")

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
	tm.waitCell(sidebarWidth, 0, "╭")
	tm.waitCell(119, 0, "╮")
}

func TestTheSidebarSettingTurnsItOff(t *testing.T) {
	config := t.TempDir()
	writeConfigAsIs(t, config, "animations off\nsidebar off\n")
	tm := launchWith(t, options{w: 120, h: 30, config: config, animate: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.startAgent(1)
	tm.waitFor("•1")
	tm.waitCell(0, 0, "╭")
	tm.waitCell(119, 0, "╮")
	if tm.sidebarRow("▌• 1 ") >= 0 {
		t.Fatalf("sidebar off should hide it:\n%s", tm.screen())
	}

	// Turning it on in the file shows it at once, and the window makes
	// room for it.
	writeConfigAsIs(t, config, "animations off\nsidebar on\n")
	tm.waitSidebar("▌• 1 ")
	tm.waitCell(sidebarWidth, 0, "╭")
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
	tm.waitFor("•1")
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

// hook runs floe's Claude Code hook in pane with input, as Claude Code
// does for each event, from outside every terminal.
func (tm *term) hook(pane int, input string) {
	tm.t.Helper()
	cmd := exec.Command(binary, "agent", "report", "--hook", "--kind", "claude")
	cmd.Env = append(slices.Clone(tm.env), fmt.Sprintf("FLOE_PANE=%d", pane))
	cmd.Stdin = strings.NewReader(input)
	if out, err := cmd.CombinedOutput(); err != nil {
		tm.t.Fatalf("hook %s: %v: %s", input, err, out)
	}
}

// An agent's entry shows the git branch it works on, and follows a
// checkout.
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
	tm.waitSidebar("▌  fix-login")

	if err := os.WriteFile(head, []byte("ref: refs/heads/main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tm.waitSidebar("▌  main")
	t.Logf("on main:\n%s", tm.screen())
}
