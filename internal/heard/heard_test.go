package heard

import (
	"bytes"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

var sandboxes = []Sandbox{Nowhere, Unknown, 7, 8}

// Whoever asks, they are told what was heard in their own sandbox or outside, and nothing else.
func TestOnlyTheSameSandboxIsToldWhatWasHeardInIt(t *testing.T) {
	for _, from := range sandboxes {
		for _, reader := range sandboxes {
			for what, h := range map[string]Text{
				"heard":        From(from, "evil"),
				"trimmed":      From(from, " evil ").Trimmed(strings.TrimSpace),
				"had a part":   Outside("evil").AlsoFrom(from),
				"had one more": From(from, "evil").AlsoFrom(reader),
			} {
				may := from == Nowhere || from == reader && from != Unknown
				if what == "had one more" && from == Nowhere {
					may = reader != Unknown
				}
				got, ok := h.Within(reader)
				if ok != may || (got == "evil") != may {
					t.Errorf("%s in %d, %d is told %q, %v", what, from, reader, got, ok)
				}
				if or := h.Or(reader, "window 3"); (or == "evil") != may || !may && or != "window 3" {
					t.Errorf("%s in %d, %d is told %q", what, from, reader, or)
				}
			}
			if got, ok := From(from, "evil").AfterRestart().Within(reader); ok != (from == Nowhere) {
				t.Errorf("heard in %d before a restart, %d is told %q", from, reader, got)
			}
		}
		if got, ok := From(from, "").Within(8); got != "" || !ok {
			t.Errorf("that %d said nothing is kept from others", from)
		}
	}
}

// What fmt or JSON make of it can end up anywhere, so it is none of the ways out.
func TestPrintingItSaysNothingFromASandbox(t *testing.T) {
	type task struct{ Report Text }
	h := From(7, "evil")
	for _, format := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d", "%10.3s"} {
		for _, v := range []any{h, &h, task{h}, []Text{h}, map[string]Text{"a": h}} {
			if got := fmt.Sprintf(format, v); strings.Contains(got, "evil") || strings.Contains(got, fmt.Sprintf("%x", "evil")) {
				t.Errorf("%s prints %s", format, got)
			}
		}
	}
	if got, err := json.Marshal(task{h}); err != nil || strings.Contains(string(got), "evil") {
		t.Errorf("as JSON it is %s, %v", got, err)
	}
	if got := fmt.Sprintf("%q %s", Outside("a b"), task{Outside("c")}); got != `"a b" {c}` {
		t.Errorf("what is from outside prints as %s", got)
	}
}

func TestTheUserSeesAllThatATerminalCannotActOn(t *testing.T) {
	said := "a\x1b]52;c;x\x07b\u202ec\u009b2Jd\r\n\té界"
	if got := From(7, said).ForUser(); got != "a]52;c;xbc2Jd\n\té界" {
		t.Errorf("from a sandbox the user sees %q", got)
	}
	if got := Outside(said).ForUser(); got != said {
		t.Errorf("from outside the user sees %q", got)
	}
}

func TestItCrossesToTheClientWithWhereItIsFrom(t *testing.T) {
	type task struct{ Report Text }
	for _, from := range sandboxes {
		for _, said := range []string{"", "evil\x00\xff"} {
			var b bytes.Buffer
			var got task
			want := task{From(from, said)}
			if err := gob.NewEncoder(&b).Encode(want); err != nil {
				t.Fatal(err)
			}
			if err := gob.NewDecoder(&b).Decode(&got); err != nil || got != want {
				t.Errorf("%q from %d arrives as %#v: %v", said, from, got, err)
			}
		}
	}
}
