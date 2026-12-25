package terminal

import (
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/agentdialog"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
)

func readGrokDialog(screen string) *domain.Dialog {
	return grokDialog(append([]string{"  ◆ Running it", ""}, append(strings.Split(screen, "\n"), "")...))
}

func grokQuestion(t *testing.T, c domain.ToolCall, screen string) *domain.Question {
	t.Helper()
	d := readGrokDialog(screen)
	if d == nil {
		return nil
	}
	driver, _ := agentdialog.For(harness.Grok)
	q, ok := driver.Question(c, *d)
	if !ok {
		return nil
	}
	return q
}

func grokRun(command string) domain.ToolCall {
	return domain.ToolCall{ID: "c", Action: domain.CallRun, Dir: "/w", New: command}
}

const grokWords = "./mark.sh word01 word02 word03 word04 word05 word06 word07 word08 word09 word10 word11 word12 word13 word14 word15 " +
	"word16 word17 word18 word19 word20 word21 word22 word23 word24 word25 word26 word27 word28 word29 word30"

func TestGrokAsksToRunACommand(t *testing.T) {
	const always, no = "Yes, and don't ask again for anything (always-approve mode)*", "No, reject"
	for _, tc := range []struct {
		name, screen, command, text string
		// options that can only be picked in the window end in a star.
		options []string
	}{
		{"short", grokShort, "./mark.sh hi", "Make an empty file\n\n$ ./mark.sh hi",
			[]string{"Always allow: ./mark.sh hi*", always, "Yes, proceed", no, "Never allow: ./mark.sh hi*"}},
		{"wrapped", grokWrapped, grokWords, "Print thirty words\n\n$ " + grokWords,
			[]string{"Always allow: ./mark.sh word01*", always, "Yes, proceed", no, "Never allow: ./mark.sh word01*"}},
		{"wrapped, wide", grokWrappedWide, grokWords, "Print thirty words\n\n$ " + grokWords,
			[]string{"Always allow: ./mark.sh word01*", always, "Yes, proceed", no, "Never allow: ./mark.sh word01*"}},
		{"chain", grokChain, "./mark.sh a && ./mark.sh b", "Touch and build\n\n$ ./mark.sh a && ./mark.sh b",
			[]string{always, "Yes, proceed", no, "Never allow: ./mark.sh a*"}},
		{"chain that can be allowed", grokChainWidened, "touch a.txt && make build", "Touch and build\n\n$ touch a.txt && make build",
			[]string{always, "Yes, proceed", no, "Never allow: make build*", "Always allow: make build*"}},
		{"after a review", grokReviewed, "./mark.sh 1\n./mark.sh 2", "Auto-review blocked this action.\n\nTwo lines\n\n$ ./mark.sh 1\n./mark.sh 2",
			[]string{always, "Yes, proceed", no, "Never allow: ./mark.sh 1*"}},
		{"old", grokOld, "./mark.sh q1", "Q one\n\n$ ./mark.sh q1",
			[]string{always, "Always allow: ./mark.sh q1*", "Yes, proceed", no, "Never allow: ./mark.sh q1*"}},
		// It draws no tab, but floe does.
		{"old, with a tab", grokOldTab, "printf 'a\tb  c' > t.txt", "Tab inside\n\n$ printf 'a\tb  c' > t.txt",
			[]string{always, "Yes, proceed", no, "Never allow: printf*"}},
	} {
		q := grokQuestion(t, grokRun(tc.command), tc.screen)
		if q == nil {
			t.Errorf("%s: no question", tc.name)
			continue
		}
		it := q.Items[0]
		var got []string
		for _, o := range it.Options {
			if o.InWindow {
				o.Label += "*"
			}
			got = append(got, o.Label)
		}
		if it.Text != tc.text || it.Dir != "/w" || !slices.Equal(got, tc.options) {
			t.Errorf("%s: %q in %q, options %q", tc.name, it.Text, it.Dir, got)
		}
		if q := grokQuestion(t, grokRun(tc.command+"x"), tc.screen); q != nil {
			t.Errorf("%s: it passes for another command: %+v", tc.name, q)
		}
	}
}

func TestGrokAsksNothingThatIsNotAllKnown(t *testing.T) {
	swap := func(screen, old, new string) string {
		if !strings.Contains(screen, old) {
			t.Fatalf("no %q in the screen", old)
		}
		return strings.Replace(screen, old, new, 1)
	}
	const two = "./mark.sh 1\n./mark.sh 2"
	for name, tc := range map[string]struct{ screen, command string }{
		"a folded command":       {grokOver, "./mark.sh part001"},
		"a folded script":        {grokHeredoc, "cat <<'EOF' > notes.txt\nfirst line\n  indented second line\n"},
		"no title":               {grokNoTitle, "rm -rf ./build-out"},
		"a list cut short":       {grokCutList, two},
		"no list":                {grokNoList, two},
		"keys go elsewhere":      {grokUnfocused, "./mark.sh q1"},
		"a reason being typed":   {grokFeedback, "./mark.sh q1"},
		"an edit":                {grokEdit, "fox.txt"},
		"a subagent to start":    {grokSubagent, "Touch a file"},
		"a subagent's command":   {grokOfSubagent, "./mark.sh hi"},
		"old, folded":            {grokOldOver, "./mark.sh part001"},
		"old, an edit":           {grokOldEdit, "fox.txt"},
		"old, without a command": {grokOldNarrow, "./mark.sh s"},
		"an unknown option":      {swap(grokShort, "Yes, proceed", "Yes, and more"), "./mark.sh hi"},
		"an unknown row":         {swap(grokShort, "← widen scope", "It also deletes"), "./mark.sh hi"},
		"always-approve hidden":  {swap(grokShort, "  ┃    (○) Yes, and don't ask again for anything (always-approve mode)\n", ""), "./mark.sh hi"},
		"a row hidden within":    {swap(grokShort, "  ┃  4 (○) No, reject (type to add feedback)\n", ""), "./mark.sh hi"},
		"other numbers":          {swap(grokShort, "1/5:select", "1/6:select"), "./mark.sh hi"},
		"a menu of another kind": {swap(grokShort, "Tab:next option", "Tab:next choice"), "./mark.sh hi"},
		"something typed over":   {swap(grokShort, "  ┃  ›", "  x  ›"), "./mark.sh hi"},
		"nothing":                {"", ""},
	} {
		if q := grokQuestion(t, grokRun(tc.command), tc.screen); q != nil {
			t.Errorf("%s: %+v", name, q)
		}
	}
	c := grokRun("./mark.sh hi")
	c.Dir = ""
	if q := grokQuestion(t, c, grokShort); q != nil {
		t.Errorf("without a directory: %+v", q)
	}
}

// grok-dev has the same name and draws the same bar beside its cards. Its first
// answer to a payment approves it.
func TestGrokDevIsNeverRead(t *testing.T) {
	for _, screen := range []string{
		// From source.
		"  ┃\n  ┃  Which storage should it use?\n  ┃\n  ┃   1. SQLite\n  ┃   2. Postgres\n  ┃   3. Type your own answer\n  ┃\n  ┃  ↑↓ select   enter submit   esc dismiss\n",
		"  ┃  Payment required\n  ┃  Price: 0.01 USDC on base\n  ┃  Approve payment\n  ┃  Reject\n  ┃  ↑↓ select   enter confirm   esc reject\n",
	} {
		if d := readGrokDialog(screen); d != nil {
			t.Errorf("read %+v", d)
		}
	}
}

func grokAsked(items ...domain.QuestionItem) domain.ToolCall {
	return domain.ToolCall{ID: "c", Action: domain.CallAsk, Items: items}
}

func grokItem(text string, options ...string) domain.QuestionItem {
	it := domain.QuestionItem{Text: text, FreeText: true}
	for _, o := range options {
		label, about, _ := strings.Cut(o, "|")
		it.Options = append(it.Options, domain.QuestionOption{Label: label, Description: about})
	}
	return it
}

var (
	grokStorage = grokItem("Which storage should it use?", "SQLite|One file, no server", "Postgres|Needs a server")
	grokThree   = grokAsked(grokStorage,
		grokItem("Which license?", "MIT|Short", "Apache-2.0|With patents"),
		grokItem("Which port?", "8080|Common", "9090|Less so"))
	grokDuplicates = grokItem("When the import finds a record that already exists in the database, with the same key but with different values in some of its fields, what should it do with the two of them?",
		"Keep the record that is already there and skip the new one|Nothing that anyone changed by hand is lost, but later corrections in the import file never arrive either",
		"Replace it|The import file always wins, whatever was changed by hand in the meantime",
		"Stop|The import ends at the first of them")
)

func TestGrokAsksAQuestion(t *testing.T) {
	tests := grokItem("Which tests should run?", "Unit|Fast ones", "End to end|Slow ones", "Bench|Speed only")
	tests.Multi = true
	var seven []string
	for _, n := range []string{"1", "2", "3", "4", "5", "6", "7"} {
		seven = append(seven, "Choice "+n+"|Number "+n)
	}
	for _, tc := range []struct {
		name, screen string
		call         domain.ToolCall
		want         bool
	}{
		{"one", grokSingle, grokAsked(grokStorage), true},
		{"descriptions cut", grokLong, grokAsked(grokDuplicates), true},
		{"Markdown", grokMarkdown, grokAsked(grokItem("Use `go test` or **make**?", "`go test`|Runs `go test ./...` with *all* flags", "make_all|Runs snake_case_name and <b>x</b>", "Neither|")), true},
		{"the last of several", grokThird, grokThree, true},
		{"options hidden", grokHidesOptions, grokAsked(grokItem("Pick one of seven?", seven...)), false},
		{"options hidden and the question cut", grokLongCut, grokAsked(grokDuplicates), false},
		{"several to pick", grokMulti, grokAsked(tests), false},
		{"several to pick in another question", grokSingle, grokAsked(grokStorage, tests), false},
		{"keys go elsewhere", grokAskUnfocused, grokAsked(grokStorage), false},
		{"another question", grokSingle, grokAsked(grokItem("Which storage?", "SQLite|One file, no server", "Postgres|Needs a server")), false},
		{"another option", grokSingle, grokAsked(grokItem("Which storage should it use?", "SQLite|One file, no server", "MySQL|Needs a server")), false},
	} {
		if q := grokQuestion(t, tc.call, tc.screen); (q != nil) != tc.want {
			t.Errorf("%s: %+v", tc.name, q)
		}
	}
}

// play goes through screens as the keys of a plan lead to them, and returns what
// was typed.
func playGrok(t *testing.T, c domain.ToolCall, answers []domain.Answer, screens ...string) ([]string, error) {
	t.Helper()
	q := grokQuestion(t, c, screens[0])
	if q == nil {
		t.Fatal("no question")
	}
	if err := q.Check(answers); err != nil {
		t.Fatal(err)
	}
	driver, _ := agentdialog.For(harness.Grok)
	plan := driver.Plan(q, answers)
	names := map[rune]string{domain.KeyLeft: "left", domain.KeyUp: "up", domain.KeyEnter: "enter"}
	var typed []string
	for i, screen := range screens {
		d := readGrokDialog(screen)
		if d == nil || !plan.Shows(*d) {
			t.Fatalf("screen %d does not show the question: %+v", i, d)
		}
		step, err := plan.Next(*d)
		if err != nil {
			return typed, err
		}
		what := step.Text
		if what == "" {
			if what = step.Key.Text; what == "" {
				what = names[step.Key.Code]
			}
		}
		typed = append(typed, what)
		if step.Final != (i == len(screens)-1) {
			t.Fatalf("after screen %d: final is %v; typed %q", i, step.Final, typed)
		}
		if step.Final {
			break
		}
		if step.Done(*d) {
			t.Fatalf("%q counts as done before it is", what)
		}
		if next := readGrokDialog(screens[i+1]); next == nil || !step.Done(*next) {
			t.Fatalf("%q does not count as done with screen %d", what, i+1)
		}
	}
	return typed, nil
}

func TestGrokIsAnsweredKeyByKey(t *testing.T) {
	const own = "my own answer, which is rather long and goes on for quite a while so that it has to wrap somewhere, I think, at least once"
	pick := func(n int) domain.Answer { return domain.Answer{Picks: []int{n}} }
	for _, tc := range []struct {
		name    string
		call    domain.ToolCall
		answers []domain.Answer
		screens []string
		want    []string
	}{
		{"a command", grokRun("./mark.sh hi"), []domain.Answer{pick(3)}, []string{grokShort}, []string{"3"}},
		{"a chain", grokRun("./mark.sh a && ./mark.sh b"), []domain.Answer{pick(2)}, []string{grokChain}, []string{"2"}},
		{"to reject", grokRun("./mark.sh q1"), []domain.Answer{pick(4)}, []string{grokOld}, []string{"4"}},
		{"one question", grokAsked(grokStorage), []domain.Answer{pick(2)}, []string{grokSingle}, []string{"2"}},
		{"with the cursor where text goes", grokAsked(grokStorage), []domain.Answer{pick(2)}, []string{grokOnField, grokSingle}, []string{"up", "2"}},
		{"three, with text", grokThree, []domain.Answer{pick(2), {Text: own}, pick(1)},
			[]string{grokFirst, grokSecond, grokOpened, grokTyped, grokThird}, []string{"2", "z", own, "enter", "1"}},
		{"three, from the second", grokThree, []domain.Answer{pick(1), pick(1), pick(2)},
			[]string{grokSecond, grokPicked, grokSecond, grokThird}, []string{"left", "1", "1", "2"}},
		{"with the options pushed out", grokThree, []domain.Answer{pick(2), {Text: own}, pick(1)},
			[]string{grokFirst, grokOldSecond, grokOpened, grokOldTyped, grokThird}, []string{"2", "z", own, "enter", "1"}},
	} {
		got, err := playGrok(t, tc.call, tc.answers, tc.screens...)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("%s: typed %q, %v", tc.name, got, err)
		}
	}
}

func TestGrokLeavesWhatSomeoneTypedAlone(t *testing.T) {
	pick := domain.Answer{Picks: []int{1}}
	for name, screens := range map[string][]string{
		"being typed":              {grokOpened},
		"typed in a later one":     {grokTyped},
		"typed where floe gets to": {grokFirst, grokHeld},
	} {
		_, err := playGrok(t, grokThree, []domain.Answer{pick, pick, pick}, screens...)
		if err != agentdialog.ErrBegun {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestGrokNeverPicksWhatApprovesEverything(t *testing.T) {
	for _, screen := range []string{grokShort, grokOld} {
		command := "./mark.sh hi"
		if screen == grokOld {
			command = "./mark.sh q1"
		}
		q := grokQuestion(t, grokRun(command), screen)
		if q == nil {
			t.Fatal("no question")
		}
		for i, o := range q.Items[0].Options {
			err := q.Check([]domain.Answer{{Picks: []int{i + 1}}})
			if may := o.Label == "Yes, proceed" || o.Label == "No, reject"; may != (err == nil) {
				t.Errorf("%q: %v", o.Label, err)
			}
		}
	}
}

func TestGrokCardsShowAsBlocked(t *testing.T) {
	for name, screen := range map[string]string{
		"command": grokShort, "from 2": grokChain, "no list": grokNoList, "edit": grokEdit, "subagent": grokSubagent,
		"keys elsewhere": grokUnfocused, "feedback": grokFeedback, "question": grokSingle, "several": grokMulti,
		"question, keys elsewhere": grokAskUnfocused, "typing": grokOldTyped,
	} {
		// Its title blinks between this and one that says that it asks.
		if state, _ := agentState(harness.Grok, strings.Split(screen, "\n"), "⠴ - Make a file - grok"); state != domain.AgentBlocked {
			t.Errorf("%s: %v", name, state)
		}
	}
}
