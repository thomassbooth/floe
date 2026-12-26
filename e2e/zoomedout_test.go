package e2e

import (
	"fmt"
	"strings"
	"testing"
)

const zoomedOut = "enter open   esc back"

func (tm *term) zoomOut() {
	tm.t.Helper()
	tm.prefix("o")
	tm.waitFor(zoomedOut)
}

// zoomed is a client on this machine, where an agent has two subagents, with
// workAndSecond on workbox and no way to buildbox.
func zoomed(t *testing.T, o options) *term {
	t.Helper()
	m := newFarMachine(t, binary)
	b := m.another("buildbox", binary)
	b.write("off", "")
	m.workAndSecond()
	tm := m.openHere(o, "workbox", "buildbox")
	tm.hosts("1:1", 1, "local", "working", "")
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt":"go"}`)
	for i, what := range []string{"map the code", "read the tests"} {
		tm.hook(1, fmt.Sprintf(`{"hook_event_name":"PreToolUse","tool_name":"Agent","tool_use_id":"t%d","tool_input":{"description":"%s","subagent_type":"Explore","run_in_background":true}}`, i, what))
		tm.hook(1, fmt.Sprintf(`{"hook_event_name":"SubagentStart","agent_id":"a%d","agent_type":"Explore"}`, i))
	}
	tm.hook(1, `{"hook_event_name":"SubagentStop","agent_id":"a1","agent_type":"Explore"}`)
	tm.waitStatus("1 needs you")
	return tm
}

func TestZoomingOutShowsEveryAgentAndGoesToOne(t *testing.T) {
	t.Parallel()
	tm := zoomed(t, options{w: 120})
	tm.typeLine("left-here")
	tm.waitUntil("cat to repeat it", func(s string) bool { return strings.Count(s, "left-here") == 2 })
	before := tm.screen()

	tm.zoomOut()
	tm.waitFor("back to local")
	t.Logf("zoomed out:\n%s", tm.screen())
	for _, want := range []string{"▌ • local", "      map the code", "    ✓ read the tests", "work ", "on workbox", "? api", "Allow rm?", "• refactor", "buildbox is not connected "} {
		tm.find(want)
	}
	if s := tm.screen(); strings.Contains(s, "left-here") || strings.Contains(s, "╭") {
		t.Errorf("the windows still show:\n%s", s)
	}

	// Looking around and going back changes nothing.
	tm.send("jjk")
	tm.send("\x1b")
	tm.waitUntil("the screen as it was", func(s string) bool { return s == before })
	tm.typeLine("still-here")
	tm.waitUntil("cat to repeat it", func(s string) bool { return strings.Count(s, "still-here") == 2 })

	// It opens on the agent in front, and the next is on the other machine.
	tm.zoomOut()
	tm.send("j\r")
	tm.goesTo("  ", "  workbox  work ")
	tm.zoomOut()
	tm.waitFor("back to api")
	tm.find("▌ ? api")
	x, y := tm.find("• refactor")
	tm.click(x+3, y)
	tm.waitBar("  workbox  second ")
	tm.zoomOut()
	x, y = tm.find("map the code")
	tm.click(x, y)
	tm.waitBar("  1 ")
	tm.waitFor("still-here")
}

func TestZoomingOutFitsEveryTerminal(t *testing.T) {
	t.Parallel()
	tm := launch(t, 80, 24)
	tm.waitFor(" 1 sh ")
	tm.waitPrompts(1)
	tm.prefix("o")
	tm.waitFor("No coding agents are running.")
	tm.send("\x1b")
	tm.waitFor(" 1 sh ")
	const agents = 12
	for i := 2; i <= agents+1; i++ {
		tm.mustFloe("new", "-d", "-s", fmt.Sprintf("s%02d", i))
		tm.hosts(fmt.Sprintf("s%02d:1", i), i, fmt.Sprintf("agent%02d", i), "working", "")
	}
	for _, size := range [][2]int{{40, 20}, {100, 24}, {240, 60}} {
		tm.shrink("1", size[0], size[1])
		tm.zoomOut()
		for range agents {
			tm.send("j")
		}
		tm.waitUntil("the last agent, with the others there or counted", func(s string) bool {
			shown := strings.Count(s, "• agent")
			return strings.Contains(s, fmt.Sprintf("• agent%02d", agents+1)) &&
				(shown == agents || strings.Contains(s, fmt.Sprintf("↑ %d more", agents-shown)))
		})
		t.Logf("%v:\n%s", size, tm.screen())
		tm.send("\x1b")
		tm.waitUntil("the way back", func(s string) bool { return !strings.Contains(s, zoomedOut) })
	}
}
