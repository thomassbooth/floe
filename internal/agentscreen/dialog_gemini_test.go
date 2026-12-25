package agentscreen

import (
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

func TestGeminisPermissionIsReadWhole(t *testing.T) {
	run := func(command string) domain.ToolCall {
		return domain.ToolCall{Action: domain.CallRun, Dir: "/src", New: command}
	}
	edit := domain.ToolCall{Action: domain.CallEdit, Dir: "/src", Path: "/src/app.js", Old: editsOld, New: editsNew}
	create := domain.ToolCall{Action: domain.CallCreate, Dir: "/src", Path: "/src/new.txt", New: newFile}
	const question = "│ Allow execution of [Shell]?                                                  │\n"
	// Captured in a floe window, where a window was too short for the only line.
	empty := strings.Replace(geminiCreates, geminiCreates[strings.Index(geminiCreates, "│ │ 1 first"):strings.Index(geminiCreates, "│ ╰")], "", 1)
	for _, tc := range []struct {
		name, screen string
		call         domain.ToolCall
		want         bool
	}{
		{"a command after another", geminiRuns, run("touch two.txt"), true},
		{"the one before it", geminiRuns, run("touch one.txt"), false},
		{"a wrapped command", geminiRunsLong, run("touch " + words(1, 25)), true},
		{"a command of two lines", strings.NewReplacer(
			"│ ? Shell  touch two.txt                                                2 of 2 │\n", "│ ? Shell  touch one                                                           │\n│          touch two                                                           │\n",
			"│ │ touch two.txt                                                            │ │\n", "│ │ touch one                                                                │ │\n│ │ touch two                                                                │ │\n",
		).Replace(geminiRuns), run("touch one\ntouch two"), true},
		{"a command that writes a file", strings.Replace(geminiRuns, question, question+"│ Redirection detected. To auto-accept, press Shift+Tab                        │\n", 1), run("touch two.txt"), true},
		{"a warning", strings.Replace(geminiRuns, question, "│ CAUTION: Build Configuration Was Recently Modified                           │\n│                                                                              │\n"+question, 1), run("touch two.txt"), false},
		{"a wrapped command, partly hidden", geminiRunsHidden, run("touch " + words(1, 25)), false},
		{"an edit", geminiEdits, edit, true},
		{"an edit of another file", strings.Replace(geminiEdits, "? Edit  app.js", "? Edit  ape.js", 1), edit, false},
		{"a new file", geminiCreates, create, true},
		{"a new file with nothing in the box", empty, create, false},
		{"a tall command", geminiHuge, run("echo line number 60"), false},
		{"more after ctrl+o", geminiExpanded, run("echo line number 60"), false},
		{"a question", geminiPicks, qwenQuestion(colorItem), false},
		{"text below", geminiRuns + "\n > Type your message\n", run("touch two.txt"), false},
	} {
		q, _ := asksAbout(t, harness.Gemini, tc.screen, tc.call)
		if (q != nil) != tc.want {
			t.Errorf("%s: %+v\n%s", tc.name, q, tc.screen)
			continue
		}
		if q != nil && !slices.Equal(offered(q), []string{"Allow once", "No, suggest changes (esc)"}) {
			t.Errorf("%s offers %q", tc.name, offered(q))
		}
	}
	for _, rows := range [][]string{nil, {""}, {"╭──╮", "╰──╯"}, {"╭────╮", "│ ╰──╯ │", "╰────╯"}, {"╭────╮", "│ ? Shell  x │", "╰────╯"}} {
		if d := geminiDialog(rows); d != nil {
			t.Errorf("%q: %+v", rows, d)
		}
	}
}

func TestGeminiAsksOnTheScreensCaptured(t *testing.T) {
	var cases []screenCase
	for name, screen := range map[string]string{
		"runs": geminiRuns, "hides some": geminiRunsHidden, "edits": geminiEdits, "creates": geminiCreates, "tall": geminiHuge, "picks": geminiPicks,
	} {
		cases = append(cases, screenCase{name: name, want: domain.AgentBlocked, screen: screen})
	}
	checkScreens(t, harness.Gemini, cases)
}
