package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClaudeGoesBackToItsConversationAfterARestart(t *testing.T) {
	t.Parallel()
	dir := fakeClaudeDir(t, fakeCall{ID: "c1", Tool: "Bash", Input: json.RawMessage(runRemove)})
	// Login shells can set PATH anew, which would find the machine's own Claude
	// Code, so it is set after that.
	profile := filepath.Join(t.TempDir(), "profile.sh")
	if err := os.WriteFile(profile, []byte(shellProfile()+"PATH="+dir+":$PATH\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := options{w: 100, h: 40, state: t.TempDir(), runtime: runtimeDir(t), env: []string{
		fakeClaudeEnv + "=" + dir, "ENV=" + profile,
	}}
	tm := launchWith(t, o)
	tm.waitPrompts(1)
	tm.typeLine("command -v claude")
	tm.waitFor("│" + dir + "/claude")
	tm.typeLine("claude --model best")
	tm.waitFor("to cancel")
	tm.prefix("|")
	tm.waitFor(" 2 sh ")
	tm.killServer()
	tm.waitExit()

	started := func() string {
		raw, _ := os.ReadFile(filepath.Join(dir, "args"))
		return string(raw)
	}
	again := launchWith(t, o)
	again.waitUntil("Claude Code to be back", func(string) bool {
		return started() == "--model best\n--resume fake\n"
	})
	again.waitFor("to cancel")
	again.waitFor(" 1 claude ")
	if s := again.screen(); strings.Count(s, "claude --resume") > 1 {
		t.Errorf("the command shows more than once:\n%s", s)
	}
	if !strings.Contains(again.screen(), " 2 sh ") {
		t.Errorf("the other window should have a plain shell:\n%s", again.screen())
	}

	// Once more, before it was given anything to do.
	again.killServer()
	again.waitExit()
	last := launchWith(t, o)
	last.waitUntil("Claude Code to be back again", func(string) bool {
		return strings.Count(started(), "--resume fake\n") == 2
	})
}
