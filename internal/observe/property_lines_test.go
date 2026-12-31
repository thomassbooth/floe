package observe

import (
	"encoding/json"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/thomassbooth/floe/internal/observed"
)

// shownOf are the texts of a claim that docs/observe.md says are shown on one line.
func shownOf(what observed.Claim) []string {
	switch what := what.(type) {
	case observed.Prompted:
		return []string{what.Text}
	case observed.TurnEnded:
		return []string{what.Why}
	case observed.Asked:
		return []string{what.Text}
	case observed.NowIs:
		return []string{what.Text}
	case observed.ChildAnnounced:
		return []string{what.About}
	case observed.ChildDescribed:
		return []string{what.About}
	}
	return nil
}

// Any mix of the fields there are is either an error or claims that can have happened, and
// is taken the same with "a field it does not know", which floe ignores.
func TestAnyLineIsAnErrorOrMakesSense(t *testing.T) {
	t.Parallel()
	texts := []string{"", "a", "a\n b\t", "\x1b[31mred\x07", strings.Repeat("é ", 600), strings.Repeat("x", 1001), "\u009b1m\u2028b"}
	ids := []string{"", "c1", "k1", "k2", strings.Repeat("i", 256), strings.Repeat("i", 257)}
	values := map[string][]any{
		"conversation": {"c1", "c2"}, "child": {"k1", "k2"}, "parent": {"k1", "k2", "c1"}, "turn": {"t1"}, "call": {"x1"}, "tool": {"sh"}, "request": {"r1"}, "answer": {"a1"},
		"at": {"2026-01-31T09:30:00.123Z", "now"}, "resets": {"2026-01-31T09:30:00+01:00", ""}, "pane": {1, 0}, "dir": {"/src", "src"},
		"kind": {"input", "permission", "explore"}, "how": {"completed", "failed", "interrupted", "answered", "withdrawn", "accepted", "refused", "gone", "badly"},
		"failure": {"passing", "limited", "needs_person", ""}, "state": {"idle", "working", "blocked", "none"},
		"end_unsaid": {true, false}, "background": {true, false}, "waits": {true}, "running": {[]string{}, []string{"k1"}},
		"answerable": {true}, "items": {[]item{{Text: "Which?", FreeText: true}}, []item{}},
	}
	names := []string{"text", "why", "about", "said"}
	for name := range values {
		names = append(names, name)
	}
	// In an order of their own, as that of a map differs each time.
	slices.Sort(names)
	fine := map[string]int{}
	for seed := range uint64(5000) {
		r := rand.New(rand.NewPCG(seed, 1))
		event := Names()[r.IntN(len(events))]
		line := map[string]any{"event": event}
		// What some events are nothing without, and then any others.
		some := slices.Clone(map[string][]string{
			"answer_result": {"answer", "how"}, "state": {"state"}, "asked": {"request"}, "settled": {"request"},
			"tool_started": {"call"}, "tool_ended": {"call"}, "child_announced": {"call"}, "child_started": {"child"},
			"child_described": {"child"}, "child_ended": {"child"},
		}[event])
		for range r.IntN(5) {
			some = append(some, names[r.IntN(len(names))])
		}
		for _, name := range some {
			switch from := values[name]; {
			case from == nil:
				line[name] = texts[r.IntN(len(texts))]
			case r.IntN(20) == 0 && reflect.TypeOf(from[0]).Kind() == reflect.String:
				line[name] = ids[r.IntN(len(ids))]
			default:
				line[name] = from[r.IntN(len(from))]
			}
		}
		data, err := json.Marshal(line)
		if err != nil {
			t.Fatal(err)
		}
		got, err := Read(data, "c0")
		line["of a later floe"] = []any{1, map[string]any{"text": "\x1b"}}
		more, _ := json.Marshal(line)
		if again, errAgain := Read(more, "c0"); (err == nil) != (errAgain == nil) || !reflect.DeepEqual(got, again) {
			t.Fatalf("seed %d: %s is %+v, %v, and with a field that floe does not know %+v, %v", seed, data, got, err, again, errAgain)
		}
		if err != nil {
			if !reflect.DeepEqual(got, Event{}) {
				t.Fatalf("seed %d: %s is %+v as well as %v", seed, data, got, err)
			}
			continue
		}
		fine[event]++
		if (got.Passed != nil) == (len(got.Observations) > 0) {
			t.Fatalf("seed %d: %s is %+v", seed, data, got)
		}
		for _, o := range got.Observations {
			if !observed.Valid(o.What) {
				t.Fatalf("seed %d: %s says %#v, which cannot have happened", seed, data, o.What)
			}
			if o.Who.Conversation == "" || o.Who.Child != "" && o.Who.Child == o.Who.Parent {
				t.Fatalf("seed %d: %s is of %+v", seed, data, o.Who)
			}
			for _, text := range shownOf(o.What) {
				if utf8.RuneCountInString(text) > 1000 || strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' }) {
					t.Fatalf("seed %d: %s shows %q", seed, data, text)
				}
			}
		}
	}
	for _, name := range Names() {
		if fine[name] < 20 {
			t.Errorf("%s made sense only %d times", name, fine[name])
		}
	}
}
