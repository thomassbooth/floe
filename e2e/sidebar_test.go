package e2e

import (
	"fmt"
	"os/exec"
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

// sidebarWindows starts floe with the sidebar and two windows side by side
// right of it, window 2 with focus.
func sidebarWindows(t *testing.T) *term {
	tm := launchWith(t, options{w: 120, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.waitPrompts(2)
	tm.waitSidebar("▌  2 sh")
	return tm
}

func TestTheSidebarShowsTheSessionsWindowsAndTheirAgents(t *testing.T) {
	tm := sidebarWindows(t)
	// The heading names the session, and each window has an entry.
	if got := tm.sidebar()[0]; got != " 1" {
		t.Fatalf("heading %q, want the session's name", got)
	}
	tm.waitSidebar("   1 sh")
	// The windows share what is right of the sidebar.
	tm.waitCell(sidebarWidth, 0, "╭")
	if got := tm.cell(119, 0); got != "╮" {
		t.Fatalf("window 2 should reach the right edge:\n%s", tm.screen())
	}

	// An agent in window 1 asks something: its entry says so.
	tm.reportFrom(1, "blocked", "claude", "Allow rm?")
	tm.waitSidebar(" ? 1 sh")
	tm.waitSidebar("   Allow rm?")
	if got := tm.sidebar()[0]; !strings.HasSuffix(got, "?1") {
		t.Fatalf("the heading should count the agent asking: %q", got)
	}
	tm.reportFrom(1, "working", "claude", "")
	tm.waitSidebar(" • 1 sh")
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
	if tm.sidebarRow("▌  2 sh") >= 0 {
		t.Fatalf("the sidebar should be gone:\n%s", tm.screen())
	}
	// The windows split the whole width between them now.
	tm.waitCell(59, 0, "╮")

	tm.prefix("b")
	tm.waitSidebar("▌  2 sh")
	tm.waitCell(sidebarWidth, 0, "╭")
	tm.waitCell(119, 0, "╮")
}

func TestTheSidebarSettingTurnsItOff(t *testing.T) {
	config := t.TempDir()
	writeConfigAsIs(t, config, "animations off\nsidebar off\n")
	tm := launchWith(t, options{w: 120, h: 30, config: config, animate: true})
	tm.waitFor(" 1 sh ")
	tm.waitCell(0, 0, "╭")
	if tm.sidebarRow("▌  1 sh") >= 0 {
		t.Fatalf("sidebar off should hide it:\n%s", tm.screen())
	}

	// Turning it on in the file shows it at once.
	writeConfigAsIs(t, config, "animations off\nsidebar on\n")
	tm.waitSidebar("▌  1 sh")
	tm.waitCell(sidebarWidth, 0, "╭")
}

func TestANarrowTerminalHasNoSidebar(t *testing.T) {
	tm := launchWith(t, options{w: 90, h: 30, sidebar: true})
	tm.waitFor(" 1 sh ")
	tm.waitCell(0, 0, "╭")
	tm.waitCell(89, 0, "╮")
}

func TestAClickInTheSidebarFocusesThatWindow(t *testing.T) {
	tm := sidebarWindows(t)
	tm.click(10, tm.sidebarRow("   1 sh"))
	tm.waitSidebar("▌  1 sh")
	tm.typeLine("echo picked-$((1+1))")
	tm.waitFor("picked-2")
	for _, l := range tm.lines() {
		if c := column(l, "picked-2"); c > 80 {
			t.Fatalf("typing should go to window 1: %q", l)
		}
	}

	// A minimized window comes back when its entry is clicked.
	tm.prefix("m")
	tm.waitUntil("window 1 to hide", func(s string) bool { return !strings.Contains(s, "╭─ 1 ") })
	tm.click(10, tm.sidebarRow("   1 sh"))
	tm.waitFor("╭─ 1 sh ")
	tm.waitSidebar("▌  1 sh")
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

func TestTheSidebarFollowsAClaudeAgentAndItsSubagents(t *testing.T) {
	tm := sidebarWindows(t)
	// A program stands in for Claude Code: with only a shell at its
	// prompt in the window, floe would rightly take the agent as gone.
	tm.typeLine("sleep 600")
	// The events Claude Code sends while it works on a prompt with two
	// subagents, one of which has finished.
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
	tm.waitSidebar("▌  └ ✓ Draft the fix")
	for _, want := range []string{"▌• 2 ", "▌  Running subagents", "▌  ├ • Map the auth flow", "▌  └ ✓ Draft the fix · Plan"} {
		if tm.sidebarRow(want) < 0 {
			t.Errorf("no sidebar row starts with %q", want)
		}
	}
}
