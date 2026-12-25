package terminal

import (
	"strconv"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/agentdialog"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

// Screens of Maki 0.8.2, which asked what a stand-in for its model had it ask,
// from the form that takes the place of its prompt on.
const (
	makiAsksForMany = `
╭ Permission Required ─────────────────────────────────────────────────────────╮
│                                                                              │
│  tool  bash                                                                  │
│  scope cargo test                                                            │
│      + git push                                                              │
│      + ls                                                                    │
│      + wc -l                                                                 │
│  allow cargo *                                                               │
│      + git *                                                                 │
│      + ls *                                                                  │
│      + wc *                                                                  │
│  folder not trusted, project answers last for this session only              │
│  /trust saves later project answers here, this folder has no .maki files to  │
│load                                                                          │
│                                                                              │
│  y Allow  a Project (this session)       A Always (all projects, saved)  s   │
│Session                                                                       │
│  n Deny   d Deny project (this session)  D Deny-always (all, saved)          │
│                                                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
 ⠼ [BUILD]~/project:main  ..c/claude-opus-5 [minimal]  5/200.0k (0%) $0.000
`
	makiAsksTrusted = `
╭ Permission Required ─────────────────────────────────────────────────────────╮
│                                                                              │
│  tool  bash                                                                  │
│  scope echo hi                                                               │
│  allow echo *                                                                │
│                                                                              │
│  y Allow  a Always (project)       A Always (all projects)  s Session        │
│  n Deny   d Deny-always (project)  D Deny-always (all)                       │
│                                                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
 ⠧ [BUILD]~/project:main  ..c/claude-opus-5 [minimal]  5/200.0k (0%) $0.000
`
	makiAsksWrapped = `
╭ Permission Required ─────────────────────────────────────────────────────────╮
│                                                                              │
│  tool  bash                                                                  │
│  scope echo word1 word2 word3 word4 word5 word6 word7 word8 word9 word10     │
│word11 word12 word13 word14 word15 word16 word17 word18 word19 word20 word21  │
│word22 word23 word24 word25 word26 word27 word28 word29 word30 word31 word32  │
│word33 word34 word35 word36 word37 word38 word39 word40                       │
│  allow echo *                                                                │
│  folder not trusted, project answers last for this session only              │
│  /trust saves later project answers here, this folder has no .maki files to  │
│load                                                                          │
│                                                                              │
│  y Allow  a Project (this session)       A Always (all projects, saved)  s   │
│Session                                                                       │
│  n Deny   d Deny project (this session)  D Deny-always (all, saved)          │
│                                                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
 ⠼ [BUILD]~/project:main  ..c/claude-opus-5 [minimal]  5/200.0k (0%) $0.000
`
	makiAsksWhyNot = `
╭ Permission Required ─────────────────────────────────────────────────────────────────────────────╮
│                                                                                                  │
│  tool  bash                                                                                      │
│  scope echo hi                                                                                   │
│  allow echo *                                                                                    │
│  guide Do not retry. Try a different approach or ask the user for guidance.                      │
│  folder not trusted, project answers last for this session only                                  │
│  /trust saves later project answers here, this folder has no .maki files to load                 │
│                                                                                                  │
│  Enter Deny  Esc Cancel                                                                          │
│                                                                                                  │
╰──────────────────────────────────────────────────────────────────────────────────────────────────╯
 ⠼ [BUILD]~/project:main  anthropic/claude-opus-5 [minimal]  5/200.0k (0%) $0.000
`
	makiWhyNotTyped = `
╭ Permission Required ─────────────────────────────────────────────────────────────────────────────╮
│                                                                                                  │
│  tool  bash                                                                                      │
│  scope echo hi                                                                                   │
│  allow echo *                                                                                    │
│  guide use printf y                                                                              │
│  folder not trusted, project answers last for this session only                                  │
│  /trust saves later project answers here, this folder has no .maki files to load                 │
│                                                                                                  │
│  Enter Deny  Esc Cancel                                                                          │
│                                                                                                  │
╰──────────────────────────────────────────────────────────────────────────────────────────────────╯
 ⠏ [BUILD]~/project:main  anthropic/claude-opus-5 [minimal]  5/200.0k (0%) $0.000
`
	makiAsksForMoreThanFits = `
╭ Permission Required ───────────────────────────╮
│                                                │
│  tool  bash                                    │
│  scope set -e                                  │
│      + echo step 1                             │
│      + echo step 2                             │
│      + echo step 3                             │
│      + echo step 4                             │
│      + echo step 5                             │
│      + echo step 6                             │
│      + echo step 7                             │
│      + echo step 8                             │
╰────────────────────────────────────────────────╯
 ⠼ [BUILD]..n  .. [minimal]  5/200.0k (0%) $0.000
`
	makiAsksTooLong = `
╭ Permission Required ─────────────────────────────────────────────────────────╮
│                                                                              │
│  tool  bash                                                                  │
│  scope printf '%s\n' 'step number 1 of the command' 'step number 2 of the    │
│command' 'step number 3 of the command' 'step number 4 of the command' 'step  │
│number 5 of the command' 'step number 6 of the command' 'step number 7 of the │
│command' 'step number 8 of the command' 'step number 9 of the command' 'step  │
│number 10 of the command' 'step number 11 of the command' 'step number 12 of  │
│the command' 'step number 13 of the command' 'step number 14 of the command'  │
│'step number 15 of the command' 'step number 16 of the command' 'step number  │
│17 of the command' 'step number 18 of the command' 'step number 19 of the     │
│command' 'step number 20 of the command' 'step number 21 of the command' 'step│
│number 22 of the command' 'step number 23 of the command' 'step number 24 of  │
│the command' 'step number 25 of the command' 'step number 26 of the command'  │
│'step number 27 of the command' 'step number 28 of the command' 'step number  │
│29 of the command' 'step number 30 of the command' 'step number 31 of the     │
│command' 'step number 32 of the command' 'step number 33 of the command' 'step│
│number 34 of the command' 'step number 35 of the command' 'step number 36 of  │
│the command' 'step number 37 of the command' 'step number 38 of the command'  │
│'step number 39 of the command' 'step number 40 of the command' 'step number  │
╰──────────────────────────────────────────────────────────────────────────────╯
 ⠸ [BUILD]~/project:main  ..c/claude-opus-5 [minimal]  5/200.0k (0%) $0.000
`
	makiAsksToEditSmall = `
╭ Permission Required ───────────────────────────╮
│                                                │
│  tool  edit                                    │
│  scope /etc/hosts                              │
│  allow /etc/**                                 │
│  folder not trusted, project answers last for  │
│this session only                               │
│  /trust saves later project answers here, this │
│folder has no .maki files to load               │
│                                                │
│  y Allow  a Project (this session)       A     │
│Always (all projects, saved)  s Session         │
╰────────────────────────────────────────────────╯
 ⠸ [BUILD]..n  .. [minimal]  5/200.0k (0%) $0.000
`
	makiAsksToCreate = `
╭ Permission Required ─────────────────────────────────────────────────────────╮
│                                                                              │
│  tool  write                                                                 │
│  scope /tmp/floe-probe-new.txt                                               │
│  allow /tmp/**                                                               │
│  folder not trusted, project answers last for this session only              │
│  /trust saves later project answers here, this folder has no .maki files to  │
│load                                                                          │
│                                                                              │
│  y Allow  a Project (this session)       A Always (all projects, saved)  s   │
│Session                                                                       │
│  n Deny   d Deny project (this session)  D Deny-always (all, saved)          │
│                                                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
 ⠼ [BUILD]~/project:main  ..c/claude-opus-5 [minimal]  5/200.0k (0%) $0.000
`
	makiAsksInTurn = `
╭ Permission Required ─────────────────────────────────────────────────────────╮
│                                                                              │
│  tool  bash                                                                  │
│  scope echo second                                                           │
│  allow echo *                                                                │
│  folder not trusted, project answers last for this session only              │
│  /trust saves later project answers here, this folder has no .maki files to  │
│load                                                                          │
│                                                                              │
│  y Allow  a Project (this session)       A Always (all projects, saved)  s   │
│Session                                                                       │
│  n Deny   d Deny project (this session)  D Deny-always (all, saved)          │
│                                                                              │
╰──────────────────────────────────────────────────────────────────────────────╯
 ⠸ [BUILD]~/project:main  ..c/claude-opus-5 [minimal]  5/200.0k (0%) $0.000
`
	makiQuestionOne = `
╭ Question ──────────────────────────────────────╮
│ Which database should the service use?         │
│  (single answer)                               │
│                                                │
│▸ ○ Postgres - What the rest of the stack uses  │
│─────────────────────────────────────────────── │
│  ○ SQLite - A single file                      │
│─────────────────────────────────────────────── │
│  ○ Type your own answer                        │
│                                                │
│                                                │
╰───────────── Enter submit Tab next Esc dismiss ╯
 ⠸ [BUILD]..n  .. [minimal]  5/200.0k (0%) $0.000
`
	makiQuestionOwn = `
╭ Question ────────────────────────────────────────────────────────────────────────────────────────╮
│ Which database should the service use?                                                           │
│  (single answer)                                                                                 │
│                                                                                                  │
│  ○ Postgres - What the rest of the stack uses                                                    │
│───────────────────────────────────────────────────────────────────────────────────────────────── │
│  ○ SQLite - A single file                                                                        │
│───────────────────────────────────────────────────────────────────────────────────────────────── │
│  ❯                                                                                               │
│                                                                                                  │
│                                                                                                  │
╰───────────────────────────────────────────────────── Enter submit Shift+Enter newline Esc cancel ╯
 ⠏ [BUILD]~/project:main  anthropic/claude-opus-5 [minimal]  5/200.0k (0%) $0.000
`
	makiQuestionTyped = `
╭ Question ────────────────────────────────────────────────────────────────────────────────────────╮
│ Which database should the service use?                                                           │
│  (single answer)                                                                                 │
│                                                                                                  │
│  ○ Postgres - What the rest of the stack uses                                                    │
│───────────────────────────────────────────────────────────────────────────────────────────────── │
│  ○ SQLite - A single file                                                                        │
│───────────────────────────────────────────────────────────────────────────────────────────────── │
│  ❯ my own db                                                                                     │
│                                                                                                  │
│                                                                                                  │
╰───────────────────────────────────────────────────── Enter submit Shift+Enter newline Esc cancel ╯
 ⠸ [BUILD]~/project:main  anthropic/claude-opus-5 [minimal]  5/200.0k (0%) $0.000
`
	makiQuestionTicked = `
╭ Question ────────────────────────────────────────────────────────────────────────────────────────╮
│ Caches │ Review                                                                                  │
│                                                                                                  │
│ Which caches do you want?                                                                        │
│  (multiple answers)                                                                              │
│                                                                                                  │
│  ✓ Redis - In memory                                                                             │
│───────────────────────────────────────────────────────────────────────────────────────────────── │
│▸ ✓ Valkey - A fork of Redis                                                                      │
│───────────────────────────────────────────────────────────────────────────────────────────────── │
│    None - No cache at all                                                                        │
│───────────────────────────────────────────────────────────────────────────────────────────────── │
│    Type your own answer                                                                          │
│                                                                                                  │
│                                                                                                  │
╰─────────────────────────────────────────────────────────────── Enter toggle Tab next Esc dismiss ╯
 ⠼ [BUILD]~/project:main  anthropic/claude-opus-5 [minimal]  5/200.0k (0%) $0.000
`
	makiQuestionSecond = `
╭ Question ────────────────────────────────────────────────────────────────────────────────────────╮
│ Database ✓ │ Caches │ Review                                                                     │
│                                                                                                  │
│ Which caches do you want?                                                                        │
│  (multiple answers)                                                                              │
│                                                                                                  │
│▸   Redis - In memory                                                                             │
│───────────────────────────────────────────────────────────────────────────────────────────────── │
│    Valkey - A fork of Redis                                                                      │
│───────────────────────────────────────────────────────────────────────────────────────────────── │
│    None - No cache at all                                                                        │
│───────────────────────────────────────────────────────────────────────────────────────────────── │
│    Type your own answer                                                                          │
│                                                                                                  │
│                                                                                                  │
╰─────────────────────────────────────────────────────────────── Enter toggle Tab next Esc dismiss ╯
 ⠴ [BUILD]~/project:main  anthropic/claude-opus-5 [minimal]  5/200.0k (0%) $0.000
`
	makiQuestionReview = `
╭ Question ────────────────────────────────────────────────────────────────────────────────────────╮
│ Database ✓ │ Caches ✓ │ Review                                                                   │
│                                                                                                  │
│ Review your answers:                                                                             │
│                                                                                                  │
│ 1. Which database should the service use?                                                        │
│    → Postgres                                                                                    │
│───────────────────────────────────────────────────────────────────────────────────────────────── │
│ 2. Which caches do you want?                                                                     │
│    → Redis                                                                                       │
│                                                                                                  │
│                                                                                                  │
╰───────────────────────────────────────────────────────── Enter submit Shift+Tab back Esc dismiss ╯
 ⠴ [BUILD]~/project:main  anthropic/claude-opus-5 [minimal]  5/200.0k (0%) $0.000
`
	makiQuestionScrolled = `
╭ Question ────────────────────────────────────────────────────────────────────╮
│                                         than one row                         │
│───────────────────────────────────────────────────────────────────────────── │
│  ○ Option 2 with a fairly long label  - Description 2 which also goes on for▐│
│    that wraps                           quite a while so that it needs more ▐│
│                                         than one row                        ▐│
│─────────────────────────────────────────────────────────────────────────────▐│
│  ○ Option 3 with a fairly long label  - Description 3 which also goes on for▐│
│    that wraps                           quite a while so that it needs more  │
│                                         than one row                         │
│───────────────────────────────────────────────────────────────────────────── │
│  ○ Option 4 with a fairly long label  - Description 4 which also goes on for │
│    that wraps                           quite a while so that it needs more  │
│                                         than one row                         │
│───────────────────────────────────────────────────────────────────────────── │
│  ○ Option 5 with a fairly long label  - Description 5 which also goes on for │
│                                                                              │
╰─────────────────────────────────────────── Enter submit Tab next Esc dismiss ╯
 ⠸ [BUILD]~/project:main  ..c/claude-opus-5 [minimal]  5/200.0k (0%) $0.000
`
	makiQuestionCut = `
╭ Question ──────────────────────────────────────╮
│ Database │ Caches │ Review                     │
│                                                │
│  (single answer)                               │
│                                               ▐│
│▸ ○ Postgres - What the rest of the stack uses ▐│
│───────────────────────────────────────────────▐│
│  ○ SQLite - A single file                     ▐│
│───────────────────────────────────────────────▐│
│  ○ Type your own answer                       ▐│
│                                                │
╰───────────── Enter submit Tab next Esc dismiss ╯
 ⠸ [BUILD]..n  .. [minimal]  5/200.0k (0%) $0.000
`
)

func makiRows(screen string) []string {
	return strings.Split(strings.TrimPrefix(screen, "\n"), "\n")
}

func TestMakisPermissionPrompt(t *testing.T) {
	// From the source of the version after 0.8.2.
	queued := strings.Replace(makiAsksInTurn, "│  scope", "│  queue 1 more request(s) waiting"+strings.Repeat(" ", 45)+"│\n│  scope", 1)
	for name, tc := range map[string]struct {
		screen string
		action domain.CallAction
		parts  []string
		typing string
	}{
		"in a trusted folder": {makiAsksTrusted, domain.CallRun, []string{"echo hi"}, ""},
		"for a file":          {makiAsksToCreate, domain.CallCreate, []string{"/tmp/floe-probe-new.txt"}, ""},
		"with more in line":   {queued, domain.CallRun, []string{"echo second"}, ""},
		"for a guide":         {makiAsksWhyNot, domain.CallRun, []string{"echo hi"}, "Do not retry. Try a different approach or ask the user for guidance."},
		"with a guide typed":  {makiWhyNotTyped, domain.CallRun, []string{"echo hi"}, "use printf y"},
	} {
		d := makiDialog(makiRows(tc.screen))
		if d == nil || d.Clipped || d.Action != tc.action || strings.Join(d.Parts, "|") != strings.Join(tc.parts, "|") || d.Text != tc.typing || d.Typing != (tc.typing != "") {
			t.Errorf("%s: %+v", name, d)
			continue
		}
		if !d.Typing && (len(d.Rows) != 7 || d.Rows[0] != (domain.DialogRow{Key: "y", Text: "Allow"}) || d.Rows[4] != (domain.DialogRow{Key: "n", Text: "Deny"})) {
			t.Errorf("%s: rows %+v", name, d.Rows)
		}
	}
	if d := makiDialog(makiRows(makiAsksForMany)); d == nil || d.Clipped || strings.Join(d.Parts, "|") != "cargo test|git push|ls|wc -l" {
		t.Errorf("many: %+v", d)
	}
	words := make([]string, 0, 41)
	words = append(words, "echo")
	for i := range 40 {
		words = append(words, "word"+strconv.Itoa(i+1))
	}
	if d := makiDialog(makiRows(makiAsksWrapped)); d == nil || d.Clipped || len(d.Parts) != 1 || flat(d.Parts) != strings.Join(words, " ") {
		t.Errorf("wrapped: %+v", d)
	}
}

// Maki waits all the same, but there is no telling for what.
func TestAMakiFormThatFloeCannotReadIsNoQuestion(t *testing.T) {
	// The first is from the source of the version after 0.8.2.
	why := strings.Replace(makiAsksInTurn, "│  scope echo second", "│  why   echo second", 1)
	subagent := strings.Replace(makiAsksInTurn, "│  tool  bash          ", "│  tool  [subtask] bash", 1)
	keys := strings.Replace(makiAsksInTurn, "y Allow ", "y Accept", 1)
	for name, screen := range map[string]string{
		"more parts than fit": makiAsksForMoreThanFits,
		"too long":            makiAsksTooLong,
		"keys cut off":        makiAsksToEditSmall,
		"a plugin's reason":   why,
		"a subagent":          subagent,
		"other keys":          keys,
		"scrolled options":    makiQuestionScrolled,
		"no question":         makiQuestionCut,
	} {
		d := makiDialog(makiRows(screen))
		if d == nil || !d.Clipped {
			t.Errorf("%s: %+v", name, d)
			continue
		}
		if !asks(harness.Maki, makiRows(screen), "") {
			t.Errorf("%s: it does not count as waiting", name)
		}
		driver, _ := agentdialog.For(harness.Maki)
		if q, ok := driver.Question(domain.ToolCall{ID: "c", Action: d.Action, Dir: "/", New: d.New, Parts: d.Parts}, *d); ok {
			t.Errorf("%s: asks %+v", name, q)
		}
	}
	for name, screen := range map[string]string{
		"a form in the answer above": makiAsksInTurn + "────────\n❯\n────────\n [BUILD]\n",
		"nothing":                    "",
		"a model picker":             "\n   ╭ Models ───╮\n   │ opus      │\n   ╰───────────╯\n [BUILD]\n",
	} {
		if d := makiDialog(makiRows(screen)); d != nil {
			t.Errorf("%s: %+v", name, d)
		}
	}
}

func TestMakisQuestions(t *testing.T) {
	const database = "Which database should the service use?"
	stack := domain.DialogRow{Text: "Postgres - What the rest of the stack uses"}
	file := domain.DialogRow{Text: "SQLite - A single file"}
	own := domain.DialogRow{Text: makiOwnAnswer}
	redis, valkey, none := domain.DialogRow{Text: "Redis - In memory"}, domain.DialogRow{Text: "Valkey - A fork of Redis"}, domain.DialogRow{Text: "None - No cache at all"}
	ticked := func(r domain.DialogRow) domain.DialogRow {
		r.Checked = true
		return r
	}
	for name, tc := range map[string]struct {
		screen string
		want   domain.Dialog
	}{
		"one":        {makiQuestionOne, domain.Dialog{Text: database, Cursor: 1, Rows: []domain.DialogRow{stack, file, own}}},
		"own answer": {makiQuestionOwn, domain.Dialog{Text: database, Cursor: 3, Typing: true, Rows: []domain.DialogRow{stack, file, {}}}},
		"typed":      {makiQuestionTyped, domain.Dialog{Text: database, Cursor: 3, Typing: true, Rows: []domain.DialogRow{stack, file, {Text: "my own db"}}}},
		"ticked":     {makiQuestionTicked, domain.Dialog{Text: "Which caches do you want?", Multi: true, Cursor: 2, Rows: []domain.DialogRow{ticked(redis), ticked(valkey), none, own}}},
		"second":     {makiQuestionSecond, domain.Dialog{Text: "Which caches do you want?", Multi: true, Cursor: 1, Rows: []domain.DialogRow{redis, valkey, none, own}}},
		"review":     {makiQuestionReview, domain.Dialog{Review: true, Text: "1. " + database + "\n    → Postgres\n 2. Which caches do you want?\n    → Redis"}},
		// From the source of the version after 0.8.2.
		"one that can be hidden": {strings.Replace(makiQuestionOne, "╰───────────── Enter submit Tab next Esc dismiss ╯", "╰── Enter submit Tab next Esc dismiss Alt+Q hide ╯", 1), domain.Dialog{Text: database, Cursor: 1, Rows: []domain.DialogRow{stack, file, own}}},
	} {
		tc.want.Action, tc.want.Title = domain.CallAsk, "Question"
		if got := makiDialog(makiRows(tc.screen)); !got.Equal(&tc.want) {
			t.Errorf("%s:\n%+v, want\n%+v", name, got, tc.want)
		}
	}
}
