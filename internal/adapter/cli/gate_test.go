package cli

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// Without a server to find, some of these would start one in the sandbox.
func TestCommandsThatASandboxDoesNotAllowReachNothing(t *testing.T) {
	reached := errors.New("it reached for a server")
	dial := func() (Server, error) { return nil, reached }
	app := New(Options{Gate: true, Dial: dial, DialOrStart: dial, Keybinds: func() (Keybinds, error) { return Keybinds{}, nil }})
	for _, name := range strings.Fields("ls attach new rename-session kill-session kill-server machine profile focus-window move-to-page") {
		if !slices.ContainsFunc(app.commands, func(c command) bool { return c.name == name }) {
			t.Errorf("there is no command %s", name)
		}
		if err := app.Run([]string{name}); err == nil || !strings.Contains(err.Error(), "a sandbox does not allow floe "+name) {
			t.Errorf("floe %s: %v", name, err)
		}
	}
	if err := app.Run([]string{"rename-window", "x"}); !errors.Is(err, reached) {
		t.Errorf("floe rename-window: %v", err)
	}
}
