package e2e

import (
	"bytes"
	"sync"
	"testing"
)

// A window's name is drawn in its border and the status bar. One a script
// sets must not carry a sequence the user's terminal would act on: this one
// would put text of the script's choosing on their clipboard.
func TestAWindowNameCannotCommandTheUsersTerminal(t *testing.T) {
	t.Parallel()
	const copies = "\x1b]52;c;cHduZWQ=\x07"
	tm := launch(t, 80, 24)
	tm.waitPrompts(1)
	var mu sync.Mutex
	var out []byte
	tm.tapOutput(func(b []byte) {
		mu.Lock()
		defer mu.Unlock()
		out = append(out, b...)
	})

	tm.mustFloe("rename-window", "build"+copies+"logs")

	tm.waitFor("build]52")
	tm.tapOutput(nil)
	mu.Lock()
	defer mu.Unlock()
	if bytes.Contains(out, []byte("\x1b]52;c;cHduZWQ=")) {
		t.Fatal("floe sent the user's terminal the sequence in the window's name")
	}
	for _, list := range [][]string{{"ls"}, {"agent", "list", "--all"}, {"agent", "list", "--all", "--json"}} {
		if said := tm.mustFloe(list...); bytes.ContainsRune([]byte(said), '\x1b') {
			t.Fatalf("floe %v printed the sequence for the terminal it ran in: %q", list, said)
		}
	}
}
