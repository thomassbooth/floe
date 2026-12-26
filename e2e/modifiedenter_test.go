package e2e

import "testing"

// In an agent's prompt, enter sends what is typed so far.
func TestShiftEnterDoesNotSubmit(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"shift+enter", "ctrl+enter"} {
		t.Run(key, func(t *testing.T) {
			tm := launch(t, 80, 12)
			tm.waitPrompts(1)
			tm.mustFloe("send-keys", "-t", "1:1", "echo one", key, "two", "enter")
			tm.waitFor("│onetwo ")
		})
	}
}
