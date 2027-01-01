package gate

import (
	"bufio"
	"errors"
	"os"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

func refusal(t *testing.T, err error) Refused {
	t.Helper()
	var r Refused
	if !errors.As(err, &r) {
		t.Fatalf("%v is no Refused", err)
	}
	return r
}

func TestWhatIsNoRequestIsRefused(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		line string
		id   uint64
		code Code
		text string
	}{
		{``, 0, BadRequest, "unexpected end"},
		{`{`, 0, BadRequest, "unexpected"},
		{`[]`, 0, BadRequest, "want an object, not array"},
		{`{"v":1,"id":7,"do":"pass_task"} {}`, 0, BadRequest, "after top-level value"},
		{`{"v":1,"id":7,"do":"pass_task","pane":3}`, 7, BadRequest, `unknown field "pane"`},
		{`{"v":1,"id":7,"do":"pass_task","with":{"pid":3}}`, 7, BadRequest, `unknown field "pid"`},
		{`{"v":1,"id":7,"do":"close_window","with":{"window":"3"}}`, 7, BadRequest, `"window" cannot be this string`},
		{`{"v":1,"id":7,"do":"close_window","with":[]}`, 7, BadRequest, "want an object, not array"},
		{`{"v":1,"id":7,"do":"kill_server"}`, 7, Unknown, `"kill_server"`},
		{`{"v":1,"id":7,"do":"windows","with":{"seq":1}}`, 7, Unknown, `"windows"`},
		{`{"v":1,"do":"pass_task"}`, 0, BadRequest, `"id" must be`},
		{`{"v":1,"id":9007199254740993,"do":"pass_task"}`, 0, BadRequest, `"id" must be`},
		// Of another version only the version and the id are looked at.
		{`{"v":2,"id":7,"do":"fly","to":"the moon"}`, 7, OtherVersion, "version 2"},
		{`{"id":7,"do":"pass_task"}`, 7, OtherVersion, "version 0"},
		{strings.Repeat("[", 9) + strings.Repeat("]", 9), 0, BadRequest, "deeper than 8"},
		{`[` + strings.Repeat("0,", maxValues) + `0]`, 0, TooLong, "values"},
		{`"` + strings.Repeat("x", MaxRequest) + `"`, 0, TooLong, "bytes"},
	} {
		id, r, err := DecodeRequest([]byte(c.line))
		if r != nil || err == nil {
			t.Errorf("%.80s is %#v, %v", c.line, r, err)
			continue
		}
		if got := refusal(t, err); id != c.id || got.Code != c.code || !strings.Contains(got.Text, c.text) {
			t.Errorf("%.80s: id %d, %+v; want %d, %s, %q", c.line, id, got, c.id, c.code, c.text)
		}
	}
}

// What a request asks for has to make sense by itself. That each text and list is held to a
// limit is for TestEveryFieldHasALimit.
func TestARequestThatMakesNoSenseIsRefused(t *testing.T) {
	t.Parallel()
	five, two := 5, 2
	for want, all := range map[string][]Request{
		"control characters": {
			RunCommand{Command: "ls\x1b[201~rm"}, PromptAgent{Text: "a\rb"}, AskAgent{Question: "\x00"}, SendKeys{Keys: []Key{{Text: "\x03"}}},
			RenameWindow{Name: "a\nb"}, OpenWindow{Dir: "/a\n"}, AnswerAgent{Question: "q", Answers: []Answer{{Text: "\x1b"}}},
			GiveTask{Name: "a", Prompt: "\x1b"}, EndTask{Report: "ok\x1b[201~\r"}, EndTask{Stuck: true, Report: "\x03"}, Describe{Text: "a\x1b"}, FailTask{Problem: "a", Command: "a\x1b"},
		},
		"missing or empty": {
			RunCommand{Command: " \n"}, PromptAgent{}, AskAgent{}, SendKeys{}, AnswerAgent{Question: "q"}, AnswerAgent{Answers: []Answer{{Text: "a"}}},
			Observe{Agent: "a"}, Observe{Events: []Event{{What: Began}}}, ShowTask{}, ShowJob{}, PauseJob{}, ResumeJob{}, JobProof{}, JobOutput{},
			GiveTask{Prompt: "a"}, FailTask{Problem: "a"}, ApplyJob{Dir: "/"},
			Observe{Agent: "a", Events: []Event{{What: ChildDescribed}}},
		},
		"is missing": {OpenWindow{}, ApplyJob{Job: JobSpec{Name: "a"}}},
		"absolute path": {
			OpenWindow{Dir: "a"}, OpenWindow{Dir: "/", Command: []string{"sh"}}, Observe{Agent: "a", Dir: "a"},
			ApplyJob{Job: JobSpec{Name: "a"}, Dir: "/", Programs: Programs{Leader: []string{"claude"}}},
			ApplyJob{Job: JobSpec{Name: "a"}, Dir: "/", Programs: Programs{Agents: []Program{{"a", []string{"claude"}}}}},
		},
		"must be from 0": {CloseWindow{Window: -1}, CloseWindow{Window: maxNumber + 1}},
		"one of": {
			OpenWindow{Dir: "/", Split: "left"}, Report{State: "quiet"}, ListJobs{}, ShowTask{Task: "a", Form: "xml"}, Answered{Answer: "a", How: "no"},
			Observe{Agent: "a", Events: []Event{{What: Ended}}}, Observe{Agent: "a", Events: []Event{{What: TurnEnded, How: "finished"}}},
			Observe{Agent: "a", Events: []Event{{What: TurnEnded, How: "failed", Failure: "bad"}}},
			Observe{Agent: "a", Events: []Event{{What: NowIs, State: "blocked"}}}, Observe{Agent: "a", Events: []Event{{What: Asked, Kind: "plan"}}},
			Observe{Agent: "a", Events: []Event{{What: Began}}, Call: &Call{Action: "fly"}},
			ApplyJob{Job: JobSpec{Name: "a", Criteria: []Criterion{{Name: "a", Before: "maybe"}}}, Dir: "/"},
		},
		`needs a "split"`:       {OpenWindow{Dir: "/", Window: 3}},
		`neither on a`:          {OpenWindow{Dir: "/", Split: SplitDown, NewPage: true}, OpenWindow{Dir: "/", Split: SplitDown, Helper: true, Command: []string{"/a"}}},
		`a "helper" needs`:      {OpenWindow{Dir: "/", Helper: true}},
		`"text" or a "key"`:     {SendKeys{Keys: []Key{{}}}, SendKeys{Keys: []Key{{Text: "a", Key: "enter"}}}},
		`"picks" or a "text"`:   {AnswerAgent{Question: "q", Answers: []Answer{{}}}, AnswerAgent{Question: "q", Answers: []Answer{{Picks: []int{1}, Text: "a"}}}},
		"counted from 1":        {AnswerAgent{Question: "q", Answers: []Answer{{Picks: []int{0}}}}},
		`takes no "from"`:       {ReadWindow{From: &five, Since: 3}},
		`needs a "from"`:        {ReadWindow{Lines: 3}},
		"more than 1000":        {ReadWindow{From: &two, Lines: 1001}},
		"there is no event":     {Observe{Agent: "a", Events: []Event{{What: "flew"}}}},
		"do not go with it":     {Observe{Agent: "a", Events: []Event{{What: Began, Said: "a"}}}},
		`is the "child" itself`: {Observe{Agent: "a", Events: []Event{{What: Began, Child: "a", Parent: "a"}}}},
		"for floe to give":      {Observe{Agent: "a", Events: []Event{{What: Asked}}, Question: &Question{ID: "a", Items: []Item{{}}}}},
		`a question needs`:      {Observe{Agent: "a", Events: []Event{{What: Asked}}, Question: &Question{}}},
		`for the action "ask"`:  {Observe{Agent: "a", Events: []Event{{What: Began}}, Call: &Call{Action: "ask"}}},
		"takes neither":         {JobOutput{Job: "a", Task: "b", Before: true}, JobOutput{Job: "a", Task: "b", Criterion: "c"}},
		`needs its "task"`:      {JobOutput{Job: "a", Finding: 1}},
		"twice":                 {ApplyJob{Job: JobSpec{Name: "a"}, Dir: "/", Programs: Programs{Reviewers: []Program{{"a", []string{"/a"}}, {"a", []string{"/b"}}}}}},
		`needs a "command"`:     {ApplyJob{Job: JobSpec{Name: "a"}, Dir: "/", Programs: Programs{Agents: []Program{{Task: "a"}}}}},
	} {
		for _, r := range all {
			if line, err := EncodeRequest(1, r); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%#v: %v, want %q", r, err, want)
			} else if line != nil {
				t.Errorf("%#v has a line as well: %s", r, line)
			}
			// Someone who writes the line by hand gets no further.
			line, err := encode(1, r.name(), r, ofRequest)
			if err != nil {
				t.Fatal(err)
			}
			if _, got, err := DecodeRequest(line); err == nil || got != nil || !strings.Contains(err.Error(), want) {
				t.Errorf("%s is %#v, %v, want %q", line, got, err, want)
			}
		}
	}
}

// A program can print anything, and as much as it likes.
func TestAReplyIsMendedOrRefused(t *testing.T) {
	t.Parallel()
	line, err := EncodeReply(1, Text{Text: "a\xffb"})
	if err != nil {
		t.Fatal(err)
	}
	if _, r, err := DecodeReply(line); err != nil || r != (Text{Text: "a\ufffdb"}) {
		t.Errorf("got %#v, %v", r, err)
	}
	line, err = EncodeReply(1, Text{Text: strings.Repeat("x", MaxReply)})
	if line != nil || refusal(t, err).Code != TooLong {
		t.Errorf("got %d bytes, %v", len(line), err)
	}
}

// The folder of a worktree is called after its branch.
func TestABranchLeadsNowhereElse(t *testing.T) {
	t.Parallel()
	for name, fine := range map[string]bool{
		"": true, "csv-api": true, "me/fix.2": true, "größe": true, "a@b": true,
		"..": false, "a..b": false, "../x": false, "a/../../x": false, "/etc": false, "a//b": false, "a/": false, ".git": false, "a/.git": false,
		"-f": false, "--help": false, "a b": false, "a\tb": false, "a\x00": false, "HEAD~1": false, "a^": false, "a:b": false, "*": false, "a?": false,
		"a[b": false, `a\b`: false, "@": false, "a@{1}": false, "a.lock": false, "a.lock/b": false, "a.": false,
	} {
		for _, r := range []Request{
			OpenWindow{Dir: "/", Worktree: name},
			ApplyJob{Dir: "/", Job: JobSpec{Name: "a", Tasks: []TaskSpec{{Name: "a", Agent: []string{"claude"}, Worktree: name}}}},
		} {
			if _, err := EncodeRequest(1, r); (err == nil) != fine {
				t.Errorf("%s of the branch %q: %v", r.name(), name, err)
			}
		}
	}
}

func TestALineThatIsTooLongEndsTheLines(t *testing.T) {
	t.Parallel()
	full := strings.Repeat("x", 100)
	s := Lines(strings.NewReader(full+"\n"+full+"\r\n"+full+"y\nz\n"), 101)
	for range 2 {
		if !s.Scan() || s.Text() != full {
			t.Fatalf("got %q, %v", s.Text(), s.Err())
		}
	}
	if !s.Scan() || s.Text() != full+"y" || !s.Scan() || s.Text() != "z" || s.Scan() || s.Err() != nil {
		t.Errorf("a line of just the limit: %q, %v", s.Text(), s.Err())
	}
	s = Lines(strings.NewReader(full+"\nz\n"), 99)
	if s.Scan() || !errors.Is(s.Err(), bufio.ErrTooLong) {
		t.Errorf("got %q, %v", s.Text(), s.Err())
	}
}

// Short JSON can stand for much that is large. This one does not run beside others, as it
// goes by all that the process allocates.
func TestALineTakesLittleMemory(t *testing.T) {
	fill := func(before, each, after string) string {
		return before + strings.Repeat(each+",", (MaxRequest-len(before)-len(after))/(len(each)+1)-1) + each + after
	}
	with := func(do, with string) string { return `{"v":1,"id":1,"do":"` + do + `","with":` + with }
	for name, line := range map[string]string{
		"depth":    strings.Repeat("[", MaxRequest),
		"events":   fill(with("observe", `{"agent":"a","events":[`), `{}`, `]}}`),
		"tasks":    fill(with("apply_job", `{"job":{"tasks":[`), `{}`, `]}}}`),
		"keys":     fill(with("send_keys", `{"keys":[`), `{}`, `]}}`),
		"fields":   fill(`{`, `"v":1`, `}`),
		"few":      with("observe", `{"events":[`) + strings.Repeat(`{},`, maxValues-20) + `{}]}}`,
		"text":     with("prompt", `{"text":"`) + strings.Repeat(`\n`, MaxRequest/2-100) + `"}}`,
		"unknown":  `{"v":1,"id":1,"do":"` + strings.Repeat("x", MaxRequest-100) + `"}`,
		"no field": with("prompt", `{"`) + strings.Repeat("x", MaxRequest-100) + `":1}}`,
	} {
		if len(line) > MaxRequest {
			t.Fatalf("%s is no line that is looked at", name)
		}
		data := []byte(line)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, _, err := DecodeRequest(data)
		runtime.ReadMemStats(&after)
		if took := after.TotalAlloc - before.TotalAlloc; took > 24<<20 {
			t.Errorf("%s took %d KiB", name, took>>10)
		}
		if r := refusal(t, err); len(r.Text) > maxRefusal+300 {
			t.Errorf("%s: a refusal of %d bytes", name, len(r.Text))
		}
	}
}

func TestTheDocumentationIsRight(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("../../docs/gate.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(data)
	shown := map[string]bool{}
	for line := range strings.Lines(doc) {
		if !strings.HasPrefix(line, `{"v"`) {
			continue
		}
		if _, r, err := DecodeRequest([]byte(line)); err == nil {
			shown[r.name()] = true
		} else if _, r, again := DecodeReply([]byte(line)); again == nil {
			shown[r.name()] = true
		} else {
			t.Errorf("%s is no request, as %v, and no reply, as %v", line, err, again)
		}
	}
	if len(shown) < 8 {
		t.Errorf("it shows only %v", shown)
	}
	if !strings.Contains(doc, "`\"v\":1`") || Version != 1 {
		t.Error("it is of another version")
	}
	// Each has a row in a table, with all of its fields, and so has each thing in one.
	rows := map[string]string{}
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z_]+)` \\|.*$").FindAllStringSubmatch(doc, -1) {
		rows[m[1]] += m[0]
	}
	check := func(name string, of any) {
		row, ok := rows[name]
		if !ok {
			t.Errorf("%s is in no table", name)
			return
		}
		for f := range reflect.TypeOf(of).Fields() {
			field, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			if !strings.Contains(row, "`"+field+"`") {
				t.Errorf("the row of %s lacks %s", name, field)
			}
		}
	}
	for _, k := range requests {
		r, _ := k.read([]byte("{}"))
		check(k.name, r)
	}
	for _, k := range replies {
		r, _ := k.read([]byte("{}"))
		check(k.name, r)
	}
}
