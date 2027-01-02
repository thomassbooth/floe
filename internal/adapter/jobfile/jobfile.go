// Package jobfile reads the files that describe a job, whose format is in
// docs/jobs.md. It is strict, as whoever writes one has to find out what is
// wrong before any agent starts.
package jobfile

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	yaml "go.yaml.in/yaml/v4"

	"github.com/thomassbooth/floe/internal/domain"
)

// maxSize is far more than anyone writes about a job.
const maxSize = 1 << 20

// Read reads a job from YAML. Its error has a line for each mistake, which
// begins with "line N: " and says what to do.
func Read(r io.Reader) (domain.JobSpec, error) {
	text, err := io.ReadAll(io.LimitReader(r, maxSize+1))
	if err != nil {
		return domain.JobSpec{}, fmt.Errorf("reading the job: %w", err)
	}
	if err := readable(text); err != nil {
		return domain.JobSpec{}, err
	}
	root, err := parse(text)
	if err != nil {
		return domain.JobSpec{}, err
	}
	rd := newReader(text, root)
	rd.job(root)
	for _, m := range rd.spec.Validate() {
		at := place{m.Task, m.Field}
		// What could not be read is not missing as well.
		whole, _, _ := strings.Cut(m.Field, ".")
		if rd.broken[at] || rd.partly[at] || rd.broken[place{m.Task, ""}] || rd.broken[place{m.Task, whole}] || at == (place{-1, "tasks"}) && rd.broken[place{-1, "leader"}] {
			continue
		}
		rd.add(rd.line(at), "%s", m.Text)
	}
	if len(rd.mistakes) == 0 {
		return rd.spec, nil
	}
	slices.SortStableFunc(rd.mistakes, func(a, b mistake) int { return a.line - b.line })
	errs := make([]error, len(rd.mistakes))
	for i, m := range rd.mistakes {
		errs[i] = m
	}
	return domain.JobSpec{}, errors.Join(errs...)
}

type mistake struct {
	line int
	text string
}

func (m mistake) Error() string { return fmt.Sprintf("line %d: %s", m.line, m.text) }

// readable refuses what the YAML library would, but cannot say the line of.
func readable(text []byte) error {
	if len(text) > maxSize {
		text = text[:maxSize]
		return mistake{lastLine(text), fmt.Sprintf("the file is over %d KiB by here: keep long texts in files of their own that prompts point to", maxSize>>10)}
	}
	line := 1
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRune(text[i:])
		switch {
		case r == utf8.RuneError && size == 1:
			return mistake{line, "this is not UTF-8 text: save the file as UTF-8"}
		case r == '\n':
			line++
		case unicode.IsControl(r) && r != '\t' && r != '\r':
			return mistake{line, fmt.Sprintf("there is a control character here (%U), which does not show: take it out", r)}
		}
		i += size
	}
	return nil
}

func parse(text []byte) (*yaml.Node, error) {
	loader, err := yaml.NewLoader(bytes.NewReader(text))
	if err != nil {
		return nil, err
	}
	var doc, more yaml.Node
	switch err := loader.Load(&doc); {
	case errors.Is(err, io.EOF):
		return nil, mistake{1, `the file is empty: write at least a job, a goal and tasks or a leader`}
	case err != nil:
		return nil, plain(err, text)
	}
	switch err := loader.Load(&more); {
	case err == nil:
		return nil, mistake{within(text, more.Line), "a second document starts here: a file holds one job, so move it to a file of its own"}
	case !errors.Is(err, io.EOF):
		return nil, plain(err, text)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return nil, mistake{within(text, doc.Line), "there is no job here: write at least a job, a goal and tasks or a leader"}
	}
	return doc.Content[0], nil
}

// plain puts what the YAML library says of a file in words that tell what to do.
func plain(err error, text []byte) error {
	var e *yaml.LoadError
	if !errors.As(err, &e) {
		return mistake{1, "this is not YAML: " + err.Error()}
	}
	line, open := e.Mark.Line, e.ContextMark.Line
	is := func(s string) bool { return strings.Contains(e.Message, s) }
	tabbed := bytes.HasPrefix(bytes.TrimLeft(lineOf(text, line), " "), []byte("\t"))
	advice := ""
	switch {
	case is("unexpected end of stream") && strings.Contains(e.ContextMsg, "quoted"):
		line, advice = open, "a quote that opens here is never closed: add the other one"
	case is("did not find expected ',' or"):
		line, advice = open, "a [ or { that opens here is never closed, or lacks a comma: close it, with commas between what is in it"
	case is("mapping values are not allowed"):
		advice = `a ": " is where none can be: put a text that has one in quotes, or on lines of its own below "|". If it is a key, line it up with the others`
	case is("tab character"), is("cannot start any token") && tabbed:
		advice = "a tab is used to indent: use spaces"
	case is("cannot start any token"):
		advice = "a text cannot start with this character: put the text in quotes"
	case is("unknown escape character"):
		advice = `a backslash means something else in double quotes: write \\ for a real one, or use single quotes`
	case is("unknown anchor"):
		advice = "a text that starts with * has to be in quotes"
	case is("did not find expected key"):
		advice = "this does not line up with what is above it, or follows a text that has ended: give keys that belong together the same indent, and put quotes around the whole text"
	case is("could not find expected ':'"):
		line, advice = open, `there is no ":" after this name: add it, or indent the line if it belongs to the text above`
	default:
		advice = "this is not YAML (" + e.Message + "): check the indentation and the quotes"
	}
	return mistake{within(text, line), advice}
}

// within keeps a line in the text, as the library puts what is missing at the end
// on the line after the last.
func within(text []byte, line int) int { return max(1, min(line, lastLine(text))) }

func lastLine(text []byte) int { return 1 + bytes.Count(text, []byte("\n")) }

// lineOf returns a line of text, counted from 1, or nothing if there is none.
func lineOf(text []byte, line int) []byte {
	if lines := bytes.Split(text, []byte("\n")); line >= 1 && line <= len(lines) {
		return lines[line-1]
	}
	return nil
}

// place is a field of a task, or of the job itself if task is -1. Without a field
// it is all of it.
type place struct {
	task  int
	field string
}

// reader turns the tree of a file into a spec and gathers what is wrong.
type reader struct {
	last     int
	spec     domain.JobSpec
	mistakes []mistake
	lines    map[place]int
	// broken are the places that a mistake was found in already, and partly the criteria
	// with a field that is.
	broken map[place]bool
	partly map[place]bool
	// rows are the lines of the file as the YAML library counts them, and holders where
	// what holds each value begins.
	rows    []string
	holders map[*yaml.Node]holder
}

// holder is the key or the dash of a value: its line, the column after it and how far
// it is indented. What belongs to the value is indented further.
type holder struct{ line, after, indent int }

// lineBreaks are all that YAML knows but U+0085, which no file may have.
var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\u2028", "\n", "\u2029", "\n")

func newReader(text []byte, root *yaml.Node) *reader {
	rd := &reader{
		last: lastLine(text), lines: map[place]int{}, broken: map[place]bool{}, partly: map[place]bool{},
		rows:    strings.Split(lineBreaks.Replace(strings.TrimPrefix(string(text), "\ufeff")), "\n"),
		holders: map[*yaml.Node]holder{},
	}
	rd.hold(root)
	return rd
}

// hold notes the holders of all values below a node, except of those between [ or { and
// its end, where indentation says nothing.
func (rd *reader) hold(n *yaml.Node) {
	if n.Style&yaml.FlowStyle != 0 {
		return
	}
	switch n.Kind {
	case yaml.MappingNode:
		for i := 0; i+1 < len(n.Content); i += 2 {
			k, v := n.Content[i], n.Content[i+1]
			length := utf8.RuneCountInString(k.Value)
			if k.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) != 0 {
				length += 2
			}
			rd.holders[v] = holder{k.Line, k.Column - 1 + length, k.Column - 1}
			rd.hold(v)
		}
	case yaml.SequenceNode:
		for _, item := range n.Content {
			line := item.Line
			for line > n.Line && !strings.HasPrefix(rd.from(line, n.Column), "-") {
				line--
			}
			rd.holders[item] = holder{line, n.Column, n.Column - 1}
			rd.hold(item)
		}
	}
}

// from is the rest of a line from a column on, both counted from 1.
func (rd *reader) from(line, column int) string {
	if line < 1 || line > len(rd.rows) {
		return ""
	}
	row := []rune(rd.rows[line-1])
	return string(row[max(0, min(column-1, len(row))):])
}

func (rd *reader) add(line int, format string, args ...any) {
	rd.mistakes = append(rd.mistakes, mistake{max(1, min(line, rd.last)), fmt.Sprintf(format, args...)})
}

func (rd *reader) bad(at place, line int, format string, args ...any) {
	rd.broken[at] = true
	rd.add(line, format, args...)
}

// line is where a field is, or what it is missing from.
func (rd *reader) line(at place) int {
	if line, ok := rd.lines[at]; ok {
		return line
	}
	// A field of a criterion is missing from that.
	if whole, _, part := strings.Cut(at.field, "."); part {
		if line, ok := rd.lines[place{at.task, whole}]; ok {
			return line
		}
	}
	return rd.lines[place{at.task, ""}]
}

func (rd *reader) job(n *yaml.Node) {
	const job = -1
	fields := []string{"job", "goal", "leader", "sandbox", "check", "criteria", "frozen", "decisions", "tasks"}
	rd.fields(n, job, "the job", fields, func(key string, v *yaml.Node) {
		at := place{job, key}
		switch key {
		case "job":
			rd.spec.Name = rd.text(at, v)
		case "goal":
			rd.spec.Goal = rd.text(at, v)
		case "leader":
			rd.spec.Leader = rd.command(at, v)
		case "sandbox":
			rd.spec.Sandbox = rd.yes(at, v)
		case "check":
			rd.spec.Check = rd.text(at, v)
		case "criteria":
			rd.criteria(at, v)
		case "frozen":
			rd.spec.Frozen = rd.paths(at, v)
		case "decisions":
			rd.decisions(at, v)
		case "tasks":
			rd.tasks(at, v)
		}
	})
}

func (rd *reader) criteria(at place, n *yaml.Node) {
	const job = -1
	if n.Kind != yaml.MappingNode || len(n.Content) == 0 {
		rd.bad(at, n.Line, "criteria has to hold a name for each thing that has to hold in the end, with its says and check indented below: add some, or take out criteria")
		return
	}
	rd.each(n, "a criterion", func(name string, key, v *yaml.Node) {
		i := len(rd.spec.Criteria)
		rd.spec.Criteria = append(rd.spec.Criteria, domain.CriterionSpec{Name: name})
		c := &rd.spec.Criteria[i]
		whole := place{job, domain.CriterionField(i, "")}
		rd.lines[whole], rd.lines[place{job, domain.CriterionField(i, "name")}] = key.Line, key.Line
		fields := []string{"says", "check", "before"}
		if v.Kind != yaml.MappingNode {
			rd.bad(whole, v.Line, "the criterion %q has to be written as fields, such as \"%s: ...\", each on a line of its own", name, fields[0])
			return
		}
		rd.each(v, "a field", func(field string, k, fv *yaml.Node) {
			at := place{job, domain.CriterionField(i, field)}
			if !slices.Contains(fields, field) {
				rd.add(k.Line, "the criterion %q cannot have %q: use only %s", name, field, strings.Join(fields, ", "))
				return
			}
			rd.lines[at] = k.Line
			switch field {
			case "says":
				c.Says = rd.textOf(at, field, fv)
			case "check":
				c.Check = rd.textOf(at, field, fv)
			case "before":
				text := rd.textOf(at, field, fv)
				if rd.broken[at] {
					return
				}
				var ok bool
				if c.Before, ok = domain.ParseBefore(text); !ok {
					rd.bad(at, fv.Line, "before is %q: write fails for a check that the work is to make pass, or passes for one that it must not break", text)
				}
			}
			rd.partly[whole] = rd.partly[whole] || rd.broken[at]
		})
	})
}

func (rd *reader) tasks(at place, n *yaml.Node) {
	if n.Kind != yaml.MappingNode || len(n.Content) == 0 {
		rd.bad(at, n.Line, "tasks has to hold a name for each task, with its agent and prompt indented below: add some, or leave out tasks if a leader is to plan them")
		return
	}
	rd.each(n, "a task", func(name string, key, v *yaml.Node) {
		i := len(rd.spec.Tasks)
		rd.spec.Tasks = append(rd.spec.Tasks, domain.TaskSpec{Name: name})
		rd.lines[place{i, ""}] = key.Line
		rd.task(i, v)
	})
}

func (rd *reader) task(i int, n *yaml.Node) {
	t := &rd.spec.Tasks[i]
	fields := []string{"agent", "prompt", "after", "check", "retry", "worktree", "touches", "review"}
	rd.fields(n, i, fmt.Sprintf("the task %q", t.Name), fields, func(key string, v *yaml.Node) {
		at := place{i, key}
		switch key {
		case "agent":
			t.Agent = rd.command(at, v)
		case "prompt":
			t.Prompt = rd.text(at, v)
		case "after":
			t.After = rd.names(at, v)
		case "check":
			t.Check = rd.text(at, v)
		case "retry":
			t.Retry = rd.retry(at, v)
		case "worktree":
			t.Worktree = rd.text(at, v)
		case "touches":
			t.Touches = rd.paths(at, v)
		case "review":
			t.Review = rd.command(at, v)
		}
	})
}

// fields calls set for each known field of the job or a task, once.
func (rd *reader) fields(n *yaml.Node, task int, whose string, known []string, set func(key string, v *yaml.Node)) {
	all := place{task, ""}
	if _, ok := rd.lines[all]; !ok {
		rd.lines[all] = n.Line
	}
	if n.Kind != yaml.MappingNode {
		rd.bad(all, n.Line, "%s has to be written as fields, such as \"%s: ...\", each on a line of its own", whose, known[0])
		return
	}
	rd.each(n, "a field", func(key string, k, v *yaml.Node) {
		if !slices.Contains(known, key) {
			rd.add(k.Line, "%s cannot have %q: use only %s", whose, key, strings.Join(known, ", "))
			return
		}
		rd.lines[place{task, key}] = k.Line
		set(key, v)
	})
}

// each calls do for what a mapping holds, in order, and refuses keys that are
// repeated or no text.
func (rd *reader) each(n *yaml.Node, what string, do func(name string, key, value *yaml.Node)) {
	first := map[string]int{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		if k.Kind != yaml.ScalarNode || k.Style&yaml.TaggedStyle != 0 {
			rd.add(k.Line, "the name of %s has to be plain text: write it as \"name:\"", what)
			continue
		}
		if line, again := first[k.Value]; again {
			rd.add(k.Line, "%q is here twice, first on line %d: take one out or rename it", k.Value, line)
			continue
		}
		first[k.Value] = k.Line
		do(k.Value, k, v)
	}
}

// text returns a value as it was written: a name such as 1.0 or yes is text too.
func (rd *reader) text(at place, n *yaml.Node) string { return rd.textOf(at, at.field, n) }

// textOf is text for a field that the file calls something else than its place.
func (rd *reader) textOf(at place, field string, n *yaml.Node) string {
	lost, whole := rd.lost(n)
	switch {
	case n.Kind == yaml.AliasNode || n.Kind == yaml.ScalarNode && strings.IndexAny(rd.from(n.Line, n.Column), "&!") == 0:
		rd.bad(at, n.Line, "%s uses a *, & or ! of YAML, which a job cannot: put the text in quotes, or write it out", field)
	case n.Kind != yaml.ScalarNode:
		rd.bad(at, n.Line, "%s has to be text, not a list or fields: put it in quotes if it starts with [ or {", field)
	case lost > 0 && whole:
		rd.bad(at, lost, "%s loses this line, as YAML takes what starts with a # for a comment: put the text in quotes, or a space after the # if it is a comment", field)
	case lost > 0:
		rd.bad(at, lost, "%s ends at the \" #\", as YAML takes the rest for a comment: put the text in quotes, or a space after the # if it is a comment", field)
	case n.Tag == "!!null" || strings.TrimSpace(n.Value) == "":
		rd.bad(at, n.Line, "%s is empty: write something after it, or take it out if it is not needed", field)
	default:
		return strings.TrimSpace(n.Value)
	}
	return ""
}

// lost returns the line on which a text loses something to what looks less like a
// comment than like part of it, as in "Fix issue #12", and whether all of the line, or 0.
func (rd *reader) lost(n *yaml.Node) (int, bool) {
	if h, ok := rd.holders[n]; ok {
		if line, whole := rd.lostBelow(h, n); line > 0 {
			return line, whole
		}
	}
	if n.Style&(quotedStyle|blockStyle) == 0 && likeText(n.LineComment) {
		return n.Line, false
	}
	return 0, false
}

const (
	quotedStyle = yaml.SingleQuotedStyle | yaml.DoubleQuotedStyle
	blockStyle  = yaml.LiteralStyle | yaml.FoldedStyle
)

// lostBelow is lost by the lines of the file, as the YAML library hangs a comment on one
// of several nodes, or drops it, depending on what follows. A comment that is indented no
// further than the text's holder is a real one, such as a setting taken out below a prompt.
func (rd *reader) lostBelow(h holder, n *yaml.Node) (int, bool) {
	// blockIndent is how far the text below a | or > is indented, once that is known.
	blockIndent := -1
	for line := h.line; line <= len(rd.rows); line++ {
		if n.Style&quotedStyle != 0 && line >= n.Line {
			break // a quote says where it ends
		}
		row := rd.rows[line-1]
		if line == h.line {
			row = rd.from(line, h.after+1)
		}
		text := strings.TrimLeft(row, " \t")
		if text == "" {
			continue
		}
		spaces := len(row) - len(strings.TrimLeft(row, " "))
		if line > h.line && spaces <= h.indent && row[spaces] != '\t' {
			break
		}
		if n.Style&blockStyle != 0 && line >= n.Line {
			if line == n.Line {
				if strings.ContainsAny(strings.Fields(rd.from(line, n.Column))[0], "123456789") {
					break // it says how far itself, which nobody does by mistake
				}
				continue
			}
			if blockIndent < 0 {
				blockIndent = spaces
			}
			if spaces >= blockIndent {
				continue
			}
		}
		if at := commentAt(row); at >= 0 && likeText(row[at:]) {
			return line, line > h.line && row[at:] == text
		}
	}
	return 0, false
}

// commentAt is where a comment starts in a line that has no quotes, or -1.
func commentAt(row string) int {
	for i := range len(row) {
		if row[i] == '#' && (i == 0 || row[i-1] == ' ' || row[i-1] == '\t') {
			return i
		}
	}
	return -1
}

// likeText reports whether a comment, if there is one, starts with a word, as in "#12".
func likeText(comment string) bool {
	rest, ok := strings.CutPrefix(comment, "#")
	return ok && rest != "" && !strings.ContainsAny(rest[:1], " \t#\r\n")
}

func (rd *reader) command(at place, n *yaml.Node) []string {
	line := rd.text(at, n)
	words, err := splitCommand(line)
	if err != nil {
		rd.bad(at, n.Line, "%s %v", at.field, err)
	}
	return words
}

func (rd *reader) names(at place, n *yaml.Node) []string {
	if n.Kind != yaml.SequenceNode {
		rd.bad(at, n.Line, "after has to be a list of tasks, even of one: write it as \"after: [name]\"")
		return nil
	}
	var out []string
	for _, item := range n.Content {
		if name := rd.text(at, item); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// paths reads a list of globs, which is never empty: nothing to say is left out.
func (rd *reader) paths(at place, n *yaml.Node) []string {
	if n.Kind != yaml.SequenceNode || len(n.Content) == 0 {
		rd.bad(at, n.Line, "%s has to be a list of paths, even of one: write it as \"%s: [docs/**]\", or take it out", at.field, at.field)
		return nil
	}
	var out []string
	for _, item := range n.Content {
		if p := rd.text(at, item); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// decisions reads a list of texts, and notes the line of each for what is wrong with it.
func (rd *reader) decisions(at place, n *yaml.Node) {
	if n.Kind != yaml.SequenceNode || len(n.Content) == 0 {
		rd.bad(at, n.Line, `decisions has to be a list of what is settled already, even of one, each after "- " on a line of its own: add some, or take out decisions`)
		return
	}
	for i, item := range n.Content {
		one := place{at.task, domain.DecisionField(i)}
		rd.lines[one] = item.Line
		rd.spec.Decisions = append(rd.spec.Decisions, rd.textOf(one, "a decision", item))
	}
}

// Place says where in a job's text mistakes are that Read cannot know of, in the same
// form. The text is one that Read took.
func Place(text []byte, mistakes []domain.SpecMistake) error {
	root, err := parse(text)
	if err != nil {
		return err
	}
	rd := newReader(text, root)
	rd.job(root)
	rd.mistakes = nil
	for _, m := range mistakes {
		rd.add(rd.line(place{m.Task, m.Field}), "%s", m.Text)
	}
	slices.SortStableFunc(rd.mistakes, func(a, b mistake) int { return a.line - b.line })
	errs := make([]error, len(rd.mistakes))
	for i, m := range rd.mistakes {
		errs[i] = m
	}
	return errors.Join(errs...)
}

// yes reads true or false. Nothing else will do, as a job that was to be in a sandbox
// must not begin outside of one over a word that YAML reads another way.
func (rd *reader) yes(at place, n *yaml.Node) bool {
	if n.Kind == yaml.ScalarNode && n.Tag == "!!bool" && (n.Value == "true" || n.Value == "false") {
		return n.Value == "true"
	}
	rd.bad(at, n.Line, "%s has to be true or false: write %s: true to have the job's agents and checks run in a sandbox, or take it out", at.field, at.field)
	return false
}

func (rd *reader) retry(at place, n *yaml.Node) domain.Retry {
	text := rd.text(at, n)
	if rd.broken[at] {
		return domain.Retry{}
	}
	times, err := strconv.Atoi(text)
	if err != nil {
		rd.bad(at, n.Line, "retry is %q, which is no whole number: write how often to try again, such as 3, or 0 for never", text)
	}
	return domain.Retry{Set: err == nil, Times: times}
}
