package agentscreen

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

func TestTheTablesAreOfKnownHarnesses(t *testing.T) {
	for table, names := range map[string][]string{
		"agents":      slices.Collect(maps.Keys(agents)),
		"seenScreens": slices.Collect(maps.Keys(seenScreens)),
	} {
		for _, name := range names {
			if _, ok := harness.Named(name); !ok {
				t.Errorf("%s has %q, which is not in internal/harness", table, name)
			}
		}
	}
}

// seenScreens has, for each harness whose rules are marked seen, a screen for
// every state that they can tell.
var seenScreens = map[string][]screenCase{
	harness.Claude: {
		{name: "at rest", title: "✳ Count to 3000", want: domain.AgentIdle, screen: claudeInterrupted},
		{name: "at work", title: "◐ Count to 3000", want: domain.AgentWorking, screen: claudeIdle},
		{name: "asking", title: "✳ Count to 3000", want: domain.AgentBlocked, screen: claudeAsksToRun},
	},
}

func TestRulesMarkedSeenHaveAScreenForEachState(t *testing.T) {
	for kind := range agents {
		rules := rulesOf(kind)
		if !rules.seen {
			if len(seenScreens[kind]) > 0 {
				t.Errorf("%s has screens in seenScreens, but its rules are not marked seen", kind)
			}
			continue
		}
		shown := map[domain.AgentState]bool{}
		for _, c := range seenScreens[kind] {
			state, sure := agentState(kind, strings.Split(strings.TrimPrefix(c.screen, "\n"), "\n"), c.title)
			if state != c.want || !sure {
				t.Errorf("%s %s: state = %v, sure = %v; want %v, true", kind, c.name, state, sure, c.want)
			}
			shown[state] = true
		}
		for state, rs := range map[domain.AgentState][]screenRule{
			domain.AgentBlocked: rules.blocked, domain.AgentWorking: rules.working, domain.AgentIdle: rules.idle,
		} {
			if len(rs) > 0 && !shown[state] {
				t.Errorf("%s is sure of %v, but seenScreens has no such screen", kind, state)
			}
		}
	}
	if genericScreen.seen {
		t.Error("the generic rules are for programs that nobody has seen")
	}
}

// The docs say what floe reads of each harness, as the table has it. What their hooks
// add is checked in internal/adapter/hooks.
func TestTheDocsSayWhatFloeReadsOfEachHarness(t *testing.T) {
	doc, err := os.ReadFile("../../docs/coding-agents.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range harness.All() {
		screen := "common signs"
		if agents[h.Name].screen != nil {
			screen = "yes"
		}
		var title []string
		if agents[h.Name].title.task != nil {
			title = append(title, "task")
		}
		if agents[h.Name].title.conversation != nil {
			title = append(title, "conversation")
		}
		if title == nil {
			title = []string{"-"}
		}
		row := fmt.Sprintf("\n| %s | `%s` | %s | %s | ", h.Product, h.Name, screen, strings.Join(title, ", "))
		if !strings.Contains(string(doc), row) {
			t.Errorf("docs/coding-agents.md should have a row that begins with %s", row[1:])
		}
	}
}
