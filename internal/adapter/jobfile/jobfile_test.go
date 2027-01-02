package jobfile

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestRead(t *testing.T) {
	tests := map[string]struct {
		file string
		want domain.JobSpec
	}{
		"everything": {`
job: csv-export                      # the name
goal: People can download any report as CSV
leader: claude --model opus
check: make test
tasks:
  zebra:
    agent: codex -c 'model="a b"'
    prompt: |
      Add GET /export to the API: with tests.

      It fixes #12.
    check: go test ./api/...
    retry: 0
    worktree: csv-api
  api:
    agent: claude
    after: [zebra]
    prompt: "Add a button # and more"
    retry: 5
  "1.0":
    agent: pi
    after:
      - api
      - zebra
    prompt: yes
`, domain.JobSpec{
			Name: "csv-export", Goal: "People can download any report as CSV",
			Leader: []string{"claude", "--model", "opus"}, Check: "make test",
			Tasks: []domain.TaskSpec{
				{
					Name: "zebra", Agent: []string{"codex", "-c", `model="a b"`},
					Prompt: "Add GET /export to the API: with tests.\n\nIt fixes #12.",
					Check:  "go test ./api/...", Retry: domain.Retry{Set: true}, Worktree: "csv-api",
				},
				{Name: "api", Agent: []string{"claude"}, After: []string{"zebra"}, Prompt: "Add a button # and more", Retry: domain.Retry{Set: true, Times: 5}},
				{Name: "1.0", Agent: []string{"pi"}, After: []string{"api", "zebra"}, Prompt: "yes"},
			},
		}},
		"comments": {`
job: rows  # the job
# leader: pi
goal:
  # in short
  Keep empty
  rows
  # until #12
leader: claude
#check: make test
decisions:
  - Rows stay
  #- Columns too
  - "It is" #settled
#frozen: [e2e]
tasks:
  export:
    agent: claude
    prompt: Keep the
      rows
    #check: make test
  #import:
    #agent: pi
  docs:
    agent: pi
    prompt: |2
        Write
      #12 down
  #  as it is
`, domain.JobSpec{
			Name: "rows", Goal: "Keep empty rows", Leader: []string{"claude"}, Decisions: []string{"Rows stay", "It is"},
			Tasks: []domain.TaskSpec{
				{Name: "export", Agent: []string{"claude"}, Prompt: "Keep the rows"},
				{Name: "docs", Agent: []string{"pi"}, Prompt: "Write\n#12 down"},
			},
		}},
		"criteria": {`
job: a
goal: b
leader: c
criteria:
  export:
    says: "GET /export returns the report: as CSV"
    check: go test ./api/... -run Export
    before: fails
  tests:
    check: make test
    before: passes
  tone:
    says: Errors read as those of the print button
`, domain.JobSpec{Name: "a", Goal: "b", Leader: []string{"c"}, Criteria: []domain.CriterionSpec{
			{Name: "export", Says: "GET /export returns the report: as CSV", Check: "go test ./api/... -run Export", Before: domain.BeforeFails},
			{Name: "tests", Check: "make test", Before: domain.BeforePasses},
			{Name: "tone", Says: "Errors read as those of the print button"},
		}}},
		"a scope": {`
job: a
goal: b
frozen: [e2e/**, "**/*_test.go", Makefile]
tasks:
  c:
    agent: d
    prompt: e
    worktree: f
    touches:
      - api/**
      - go.mod
`, domain.JobSpec{Name: "a", Goal: "b", Frozen: []string{"e2e/**", "**/*_test.go", "Makefile"}, Tasks: []domain.TaskSpec{
			{Name: "c", Agent: []string{"d"}, Prompt: "e", Worktree: "f", Touches: []string{"api/**", "go.mod"}},
		}}},
		"a review": {`
job: a
goal: b
tasks:
  c:
    agent: d
    prompt: e
    worktree: f
    review: codex --model "o 3"
`, domain.JobSpec{Name: "a", Goal: "b", Tasks: []domain.TaskSpec{
			{Name: "c", Agent: []string{"d"}, Prompt: "e", Worktree: "f", Review: []string{"codex", "--model", "o 3"}},
		}}},
		"decisions": {`
job: a
goal: b
leader: c
decisions:
  - "The export is CSV: not Excel"
  - |
    Dates are in UTC,
    also in file names
  - 2 spaces to indent
`, domain.JobSpec{Name: "a", Goal: "b", Leader: []string{"c"}, Decisions: []string{
			"The export is CSV: not Excel", "Dates are in UTC,\nalso in file names", "2 spaces to indent",
		}}},
		"only a leader": {"---\njob: a\ngoal: b\nleader: claude\n...\n", domain.JobSpec{Name: "a", Goal: "b", Leader: []string{"claude"}}},
		"windows lines": {"\ufeffjob: a\r\ngoal: b\r\nleader: claude\r\n", domain.JobSpec{Name: "a", Goal: "b", Leader: []string{"claude"}}},
		"after nobody": {"job: a\ngoal: b\ntasks: {c: {agent: d, prompt: e, after: []}}", domain.JobSpec{
			Name: "a", Goal: "b", Tasks: []domain.TaskSpec{{Name: "c", Agent: []string{"d"}, Prompt: "e"}},
		}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := Read(strings.NewReader(tt.file))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
		})
	}
}

func TestReadSaysWhereAndWhatIsWrong(t *testing.T) {
	const head = "job: a\ngoal: b\n"
	const task = head + "tasks:\n  c:\n    agent: d\n    prompt: e\n"
	tests := map[string]struct {
		file string
		// want is the start of each line of the error, and a part of it after " ... ".
		want []string
	}{
		"empty":                 {"", []string{"line 1: the file is empty"}},
		"only a comment":        {"# later\n", []string{"line 1: the file is empty"}},
		"no fields":             {"just words\n", []string{"line 1: the job has to be written as fields"}},
		"only a job":            {"\n\njob: a\n", []string{"line 3: the job's goal is missing", "line 3: the job has no tasks and no leader"}},
		"unknown field":         {head + "leader: c\nlead: d\n", []string{`line 4: the job cannot have "lead": use only job, goal`}},
		"unknown field of task": {task + "    retries: 3\n", []string{`line 7: the task "c" cannot have "retries": use only agent`}},
		"repeated field":        {head + "leader: c\ngoal: d\n", []string{`line 4: "goal" is here twice, first on line 2`}},
		"repeated task":         {task + "  c:\n    agent: d\n", []string{`line 7: "c" is here twice, first on line 4`}},
		"two documents":         {head + "leader: c\n---\njob: d\n", []string{"line 4: a second document"}},
		"task without fields":   {head + "tasks:\n  c:\n  d: do it\n", []string{`line 4: the task "c" has to be`, `line 5: the task "d" has to be`}},
		"list of tasks":         {head + "tasks:\n  - agent: d\n", []string{"line 4: tasks has to hold a name"}},
		"no tasks after all":    {head + "leader: c\ntasks:\n", []string{"line 4: tasks has to hold a name"}},
		"missing in a task":     {head + "tasks:\n  c:\n    check: d\n", []string{`line 4: the task "c"'s agent is missing`, `line 4: the task "c"'s prompt is missing`}},
		"given but empty":       {task + "    check:\n    worktree: ''\n", []string{"line 7: check is empty", "line 8: worktree is empty"}},
		"text is a list":        {head + "leader: [c, d]\n", []string{"line 3: leader has to be text"}},
		"after is no list":      {task + "    after: c\n", []string{"line 7: after has to be a list"}},
		"after nothing":         {task + "    after: [x]\n", []string{`line 7: the task "c" comes after "x"`}},
		"circle":                {task + "    after: [f]\n  f:\n    agent: g\n    prompt: h\n    after: [c]\n", []string{`line 7: these tasks wait for each other`}},
		"decisions are no list": {head + "leader: c\ndecisions: CSV\n", []string{"line 4: decisions has to be a list of what is settled already"}},
		"no decisions":          {head + "leader: c\ndecisions: []\n", []string{"line 4: decisions has to be a list of what is settled already"}},
		"a decision of fields":  {head + "leader: c\ndecisions:\n  - CSV\n  - format: CSV\n", []string{"line 6: a decision has to be text"}},
		"an empty decision":     {head + "leader: c\ndecisions:\n  - CSV\n  -\n  - ''\n", []string{"line 6: a decision is empty", "line 7: a decision is empty"}},
		"a decision cut short":  {head + "leader: c\ndecisions:\n  - Fix issue #12 first\n", []string{`line 5: a decision ends at the " #"`}},
		"a long decision":       {head + "leader: c\ndecisions:\n  - CSV\n  - " + strings.Repeat("x", 1<<16+1) + "\n", []string{"line 6: decision 2 of the job is too long"}},
		"frozen is no list":     {head + "leader: c\nfrozen: e2e\n", []string{"line 4: frozen has to be a list of paths"}},
		"frozen nothing":        {head + "leader: c\nfrozen: []\n", []string{"line 4: frozen has to be a list of paths"}},
		"a glob from a star":    {head + "leader: c\nfrozen: [*.md]\n", []string{"line 4: a text that starts with *"}},
		"no path":               {head + "leader: c\nfrozen:\n  - e2e\n  - /etc\n", []string{`line 4: frozen has "/etc", which starts with a slash`}},
		"frozen, no worktree":   {head + "frozen: [e2e]\ntasks:\n  c:\n    agent: d\n    prompt: e\n", []string{`line 5: the task "c" has no worktree, and with frozen in the file`}},
		"touches, no worktree":  {task + "    touches: [api]\n", []string{`line 7: the task "c" has touches but no worktree`}},
		"a review, no worktree": {task + "    review: codex\n", []string{`line 7: the task "c" has a review but no worktree`}},
		"a review of nobody":    {task + "    worktree: f\n    review:\n", []string{"line 8: "}},
		"touches nothing":       {task + "    worktree: f\n    touches:\n", []string{"line 8: touches has to be a list of paths"}},
		"a shared worktree":     {task + "    worktree: f\n    touches: [api]\n  g:\n    agent: d\n    prompt: e\n    worktree: f\n", []string{`line 12: the task "g" shares the worktree "f" with "c"`}},
		"negative retry":        {task + "    retry: -1\n", []string{`line 7: the task "c"'s retry is -1`}},
		"retry in words":        {task + "    retry: never\n", []string{`line 7: retry is "never"`}},
		"half a retry":          {task + "    retry: 1.5\n", []string{`line 7: retry is "1.5"`}},
		"long name":             {"job: " + strings.Repeat("a", 41) + "\ngoal: b\nleader: c\n", []string{"line 1: the name"}},
		"lost to a comment":     {head + "leader: c\ncheck: Fix issue #12\n", []string{`line 4: check ends at the " #"`}},
		"lost line of a prompt": {task + "      #12 and its comments\n", []string{"line 7: prompt loses this line"}},
		"lost after a blank":    {task + "      f\n\n      # as it is\n      #12 too\n", []string{"line 10: prompt loses this line"}},
		"lost in a wrapped one": {task + "      see #12 and\n", []string{`line 7: prompt ends at the " #"`}},
		"lost line of a list":   {head + "leader: c\ndecisions:\n- Rows stay, see\n  #12\n- d\n", []string{"line 6: a decision loses this line"}},
		"lost first words":      {"job: a\ngoal: #12 is fixed\n  in the export\nleader: c\n", []string{`line 2: goal ends at the " #"`}},
		"lost first line":       {"job: a\ngoal:\n  #12 is fixed\n  in the export\nleader: c\n", []string{"line 3: goal loses this line"}},
		"lost first of a list":  {head + "leader: c\ndecisions:\n  -\n    #12 is fixed\n    in the export\n", []string{"line 6: a decision loses this line"}},
		"all of it lost":        {"job: a\ngoal:\n  #12 is fixed\nleader: c\n", []string{"line 3: goal loses this line"}},
		"lost after a ? key":    {"job: a\n? goal\n: Fix issue #12\nleader: c\n", []string{`line 3: goal ends at the " #"`}},
		"lost in braces":        {head + "leader: c\ncriteria: {d: {says: Fix issue #12\n}}\n", []string{`line 4: says ends at the " #"`}},
		"lost below a bar":      {"job: a\ngoal: |\n\n    Fix\n    #11 and\n  #12\nleader: c\n", []string{"line 6: goal loses this line"}},
		"anchor and alias":      {"job: &x a\ngoal: *x\nleader: c\n", []string{"line 1: job uses a *, & or !", "line 2: goal uses a *, & or !"}},
		"anchor alone":          {"job: a\ngoal: &mut\nleader: c\n", []string{"line 2: goal uses a *, & or !"}},
		"anchor in a list":      {head + "leader: c\ndecisions:\n  - &str is taken\n", []string{"line 5: a decision uses a *, & or !"}},
		"exclamation mark":      {"job: a\ngoal: ! the API stays\nleader: c\n", []string{"line 2: goal uses a *, & or !"}},
		"type":                  {"job: a\ngoal: !!binary aGk=\nleader: c\n", []string{"line 2: goal uses a *"}},
		"key that is a list":    {head + "leader: c\n? [d]\n: e\n", []string{"line 4: the name of a field"}},
		"open quote":            {"job: a\ngoal: 'b\nleader: c\n\n", []string{"line 2: a quote that opens here"}},
		"open quote of command": {head + "leader: c 'd\n", []string{"line 3: leader has a ' that is never closed"}},
		"for a shell":           {head + "leader: cd x && claude\n", []string{"line 3: leader has a &"}},
		"colon in a text":       {"job: a\ngoal: fix: b\nleader: c\n", []string{`line 2: a ": " is where`}},
		"tab":                   {head + "tasks:\n\tc:\n", []string{"line 4: a tab"}},
		"no colon":              {"job: a\ngoal\nleader: c\n", []string{`line 2: there is no ":"`}},
		"backslash":             {"job: a\ngoal: \"\\q\"\n", []string{"line 2: a backslash"}},
		"star":                  {"job: a\ngoal: *all\n", []string{"line 2: a text that starts with *"}},
		"backquote":             {"job: a\ngoal: `b`\n", []string{"line 2: a text cannot start"}},
		"open list":             {task + "    after: [c\n    check: d\n", []string{"line 7: a [ or {"}},
		"text after a quote":    {"job: a\ngoal: \"b\" c\n", []string{"line 2: this does not line up"}},
		"odd indent":            {"job: a\ntasks:\n  c:\n    agent: d\n   prompt: e\n", []string{"line 5: this does not line up"}},
		"control character":     {"job: a\ngoal: \x1b[31m\n", []string{"line 2: there is a control character here (U+001B)"}},
		"escaped control":       {"job: a\ngoal: \"\\e[31m\"\nleader: c\n", []string{"line 2: the job's goal has control characters"}},
		"not UTF-8":             {"job: a\ngoal: \xff\n", []string{"line 2: this is not UTF-8"}},
		"check and criteria":    {head + "leader: c\ncheck: d\ncriteria:\n  e:\n    check: f\n", []string{"line 4: the job has a check and criteria as well"}},
		"list of criteria":      {head + "leader: c\ncriteria:\n  - check: d\n", []string{"line 5: criteria has to hold a name"}},
		"criterion in a line":   {head + "leader: c\ncriteria:\n  d: make test\n", []string{`line 5: the criterion "d" has to be written as fields, such as "says: ..."`}},
		"field of a criterion":  {head + "leader: c\ncriteria:\n  d:\n    check: e\n    after: fails\n", []string{`line 7: the criterion "d" cannot have "after": use only says, check, before`}},
		"before in other words": {head + "leader: c\ncriteria:\n  d:\n    check: e\n    before: red\n", []string{`line 7: before is "red": write fails`}},
		"before but no check":   {head + "leader: c\ncriteria:\n  d:\n    says: e\n    before: fails\n", []string{`line 7: the criterion "d" has a before, but no check`}},
		"empty criterion":       {head + "leader: c\ncriteria:\n  d:\n    says:\n  e: {}\n", []string{"line 6: says is empty", `line 7: the criterion "e" is empty`}},
		"repeated criterion":    {head + "leader: c\ncriteria:\n  d:\n    check: e\n  d:\n    check: f\n", []string{`line 7: "d" is here twice, first on line 5`}},
		"too big":               {"job: a\n#" + strings.Repeat("x", maxSize), []string{"line 2: the file is over 1024 KiB"}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			spec, err := Read(strings.NewReader(tt.file))
			if err == nil {
				t.Fatalf("it reads as %+v", spec)
			}
			got := strings.Split(err.Error(), "\n")
			ok := len(got) == len(tt.want)
			for i := range got {
				ok = ok && strings.HasPrefix(got[i], tt.want[i])
			}
			if !ok {
				t.Errorf("got:\n%s\nwant:\n%s", err, strings.Join(tt.want, "\n"))
			}
		})
	}
}

func TestReadSaysThatTheInputFailed(t *testing.T) {
	broken := errors.New("broken pipe")
	if _, err := Read(iotest.ErrReader(broken)); !errors.Is(err, broken) {
		t.Errorf("got %v", err)
	}
}

func TestSplitCommand(t *testing.T) {
	tests := map[string][]string{
		"":                       nil,
		"  claude \t--model\n x": {"claude", "--model", "x"},
		`a 'b "c"' "d 'e'"`:      {"a", `b "c"`, "d 'e'"},
		`a b'c d'"e" ''`:         {"a", "bc de", ""},
		`a b\ c \"`:              {"a", "b c", `"`},
		`a "\"\\\$\n" '\n'`:      {"a", `"\$\n`, `\n`},
		"a \\\n b":               {"a", "b"},
		`a '$HOME|;' x~ --k=*`:   {"a", "$HOME|;", "x~", "--k=*"},
	}
	for line, want := range tests {
		got, err := splitCommand(line)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %q, %v, want %q", line, got, err, want)
		}
	}
	for _, line := range []string{`a "b`, `a 'b`, `a \`, "a | b", "a; b", "a $B", `a "$B"`, "~/bin/a", "a `b`", "a > b"} {
		if got, err := splitCommand(line); err == nil {
			t.Errorf("%s: got %q and no error", line, got)
		}
	}
}

func TestTheExamplesInTheDocsRead(t *testing.T) {
	for _, file := range docExamples(t) {
		if _, err := Read(strings.NewReader(file)); err != nil {
			t.Errorf("%v\nin:\n%s", err, file)
		}
	}
}

func docExamples(t testing.TB) []string {
	t.Helper()
	docs, err := os.ReadFile("../../../docs/jobs.md")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range regexp.MustCompile("(?s)```yaml\n(.*?)```").FindAllStringSubmatch(string(docs), -1) {
		out = append(out, m[1])
	}
	if len(out) < 2 {
		t.Fatalf("found %d examples", len(out))
	}
	return out
}

func FuzzRead(f *testing.F) {
	for _, file := range docExamples(f) {
		f.Add(file)
	}
	f.Add("job: &x a\ngoal: *x\n---\n? [a]\n: {b: !!c \"\\e\"}\n")
	f.Add("tasks:\n  a: {agent: \"b 'c\", after: [a, d], retry: -1}\n  a:\n")
	where := regexp.MustCompile(`^line (\d+): .`)
	f.Fuzz(func(t *testing.T, file string) {
		spec, err := Read(strings.NewReader(file))
		if err == nil {
			if wrong := spec.Validate(); len(wrong) > 0 {
				t.Errorf("read a job with mistakes: %+v", wrong)
			}
			return
		}
		// Besides "\n", YAML ends lines at "\r" and at two of Unicode's.
		lines := 1 + strings.Count(file, "\n") + strings.Count(file, "\r") + strings.Count(file, "\u2028") + strings.Count(file, "\u2029")
		for _, text := range strings.Split(err.Error(), "\n") {
			m := where.FindStringSubmatch(text)
			if m == nil {
				t.Fatalf("no line in %q", text)
			}
			if n, _ := strconv.Atoi(m[1]); n < 1 || n > lines {
				t.Errorf("of %d lines: %s", lines, text)
			}
		}
	})
}

func TestPlaceSaysWhereWhatOnlyTheCallerKnowsIsWrong(t *testing.T) {
	text := "job: a\ngoal: b\nfrozen: [e2e]\ntasks:\n  c:\n    agent: d\n    prompt: e\n    worktree: f\n    touches: [api]\n"
	err := Place([]byte(text), []domain.SpecMistake{
		{Task: 0, Field: "touches", Text: "touches needs git"}, {Task: -1, Field: "frozen", Text: "frozen needs git"}, {Task: 0, Field: "after", Text: "no such task"},
	})
	if want := "line 3: frozen needs git\nline 5: no such task\nline 9: touches needs git"; err == nil || err.Error() != want {
		t.Errorf("got %v, want %q", err, want)
	}
	if err := Place([]byte(text), nil); err != nil {
		t.Errorf("without mistakes: %v", err)
	}
}

func TestAJobFileAsksForASandbox(t *testing.T) {
	const file = "job: x\ngoal: y\nsandbox: %s\ntasks:\n  one:\n    agent: codex\n    prompt: do it\n"
	for value, want := range map[string]bool{"true": true, "false": false} {
		spec, err := Read(strings.NewReader(fmt.Sprintf(file, value)))
		if err != nil || spec.Sandbox != want {
			t.Errorf("sandbox: %s reads as %v, %v", value, spec.Sandbox, err)
		}
	}
	if spec, err := Read(strings.NewReader("job: x\ngoal: y\ntasks:\n  one:\n    agent: codex\n    prompt: do it\n")); err != nil || spec.Sandbox {
		t.Errorf("a file that says nothing of it reads as %v, %v", spec.Sandbox, err)
	}
	// Nothing but yes or no: a word that was meant as yes is not to leave the job outside.
	for _, value := range []string{"yes", "on", "1", "fsb", "[true]"} {
		if spec, err := Read(strings.NewReader(fmt.Sprintf(file, value))); err == nil || !strings.Contains(err.Error(), "line 3") {
			t.Errorf("sandbox: %s reads as %v, %v", value, spec.Sandbox, err)
		}
	}
}
