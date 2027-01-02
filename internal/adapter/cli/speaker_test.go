package cli

import (
	"os"
	"testing"
)

func TestTheSpeakerIsFoundByWhatTheSystemSays(t *testing.T) {
	t.Parallel()
	me, parent := os.Getpid(), os.Getppid()
	// A plugin runs the command itself, so the agent is right above it.
	if who := SpeakerOf(me, 0)("opencode"); who.Process.PID != parent || who.Harness != "opencode" {
		t.Errorf("a plugin's command is of %+v, not of process %d", who, parent)
	}
	if who := SpeakerOf(me, 0)("robot"); who.Process.Known() || len(who.Outer) == 0 || who.Outer[0].PID != parent {
		t.Errorf("of an agent that floe does not know it says %+v", who)
	}
	// Nobody can be the server, which runs every agent.
	for _, kind := range []string{"claude", "opencode", "robot"} {
		if who := SpeakerOf(me, parent)(kind); who.Process.Known() || len(who.Outer) > 0 {
			t.Errorf("one that the server runs passes for %+v", who)
		}
	}
	if who := SpeakerOf(0, 0)("claude"); who.Process.Known() || len(who.Outer) > 0 {
		t.Errorf("one that the system does not tell of passes for %+v", who)
	}
}
