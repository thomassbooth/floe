package domain

import "testing"

func TestOnlyEventsThatCarryAWholeStateSupersedeOlderOnes(t *testing.T) {
	layout := func(s SessionID) Event { return LayoutChanged{Snapshot: Snapshot{Session: s}} }
	same := func(a, b Event) bool {
		ka, oka := Supersedes(a)
		kb, okb := Supersedes(b)
		return oka && okb && ka == kb
	}
	for _, tc := range []struct {
		name string
		a, b Event
		want bool
	}{
		{"layouts of one session", layout(1), layout(1), true},
		{"layouts of two sessions", layout(1), layout(2), false},
		{"lists of sessions", SessionsChanged{Current: 1}, SessionsChanged{Current: 2}, true},
		{"lists of agents", AgentsChanged{}, AgentsChanged{Agents: []WindowInfo{{}}}, true},
		{"a list of sessions and one of agents", SessionsChanged{}, AgentsChanged{}, false},
		{"a layout and a list", layout(0), SessionsChanged{}, false},
		{"failures", CommandFailed{}, CommandFailed{}, false},
		{"clipboards", ClipboardSet{Text: "a"}, ClipboardSet{Text: "b"}, false},
		{"steps", AgentStep{}, AgentStep{}, false},
	} {
		if got := same(tc.a, tc.b); got != tc.want {
			t.Errorf("%s: superseding = %v, want %v", tc.name, got, tc.want)
		}
	}
}
