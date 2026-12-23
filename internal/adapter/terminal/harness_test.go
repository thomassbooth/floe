package terminal

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/adapter/hooks"
	"github.com/thomassbooth/floe/internal/agentdialog"
	"github.com/thomassbooth/floe/internal/harness"
)

// callHooks has, for each harness whose questions floe answers, what its hook
// gets on stdin when it is about to ask one.
var callHooks = map[string]string{
	harness.Claude: `{"hook_event_name":"PreToolUse","session_id":"s","tool_name":"Bash","tool_use_id":"c","tool_input":{"command":"ls"}}`,
}

func TestTheTablesAreOfKnownHarnesses(t *testing.T) {
	var hooked []string
	for _, h := range hooks.Harnesses() {
		hooked = append(hooked, h.Name)
	}
	for table, names := range map[string][]string{
		"agentTitles":      slices.Collect(maps.Keys(agentTitles)),
		"agentScreens":     slices.Collect(maps.Keys(agentScreens)),
		"dialogReaders":    slices.Collect(maps.Keys(dialogReaders)),
		"hooks.harnesses":  hooked,
		"callHooks (test)": slices.Collect(maps.Keys(callHooks)),
	} {
		for _, name := range names {
			if _, ok := harness.Named(name); !ok {
				t.Errorf("%s has %q, which is not in internal/harness", table, name)
			}
		}
	}
}

// An answer takes a reader of the dialog, a driver to type it, and hooks that
// tell which call the dialog is about. One without the rest does nothing.
func TestQuestionsCanBeAnsweredOrNot(t *testing.T) {
	for _, h := range harness.All() {
		_, reads := dialogReaders[h.Name]
		_, drives := agentdialog.For(h.Name)
		if reads != drives {
			t.Errorf("%s: has a dialog reader: %v, a driver: %v", h.Name, reads, drives)
		}
		if !reads {
			continue
		}
		hooked, ok := hooks.HarnessNamed(h.Name)
		if !ok {
			t.Errorf("%s: floe reads its dialogs but no hooks", h.Name)
			continue
		}
		said, err := hooked.Read([]byte(callHooks[h.Name]))
		if err != nil || said.Call == nil {
			t.Errorf("%s: its hook in callHooks announces no tool call: %+v, %v", h.Name, said, err)
		}
	}
}

// The README says what floe can do with each harness, as the tables have it.
func TestTheReadmeSaysWhatFloeCanDoWithEachHarness(t *testing.T) {
	yes := func(can bool) string {
		if can {
			return "yes"
		}
		return "-"
	}
	var want strings.Builder
	want.WriteString("| Agent | Name | Screen | Title | Hooks | Answers |\n|---|---|---|---|---|---|\n")
	for _, h := range harness.All() {
		screen := "common signs"
		if _, ok := agentScreens[h.Name]; ok {
			screen = "yes"
		}
		var title []string
		if agentTitles[h.Name].task != nil {
			title = append(title, "task")
		}
		if agentTitles[h.Name].conversation != nil {
			title = append(title, "conversation")
		}
		if title == nil {
			title = []string{"-"}
		}
		_, hooked := hooks.HarnessNamed(h.Name)
		_, answers := agentdialog.For(h.Name)
		fmt.Fprintf(&want, "| %s | `%s` | %s | %s | %s | %s |\n",
			h.Product, h.Name, screen, strings.Join(title, ", "), yes(hooked), yes(answers))
	}
	readme, err := os.ReadFile("../../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(readme), "\n\n"+want.String()+"\n") {
		t.Errorf("the table under \"Coding agents\" in README.md should be:\n\n%s", want.String())
	}
}
