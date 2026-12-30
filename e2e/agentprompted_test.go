package e2e

import "testing"

// What each kind of agent says of it is in the tests of hooks.
func TestZoomingOutSaysWhatAnAgentWorksOn(t *testing.T) {
	t.Parallel()
	const asked = "Fix the login redirect"
	tm := startPlayer(t, "claude", "HOOKING "+plainPlayer, "ready")
	tm.hook(1, `{"hook_event_name":"UserPromptSubmit","prompt":"`+asked+`"}`)
	tm.zoomOut()
	tm.waitFor(asked)
}
