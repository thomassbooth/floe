package gate

import (
	"bytes"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"
)

// filler fills values of any type by reflection, so that a new request, reply or field is
// covered from the day it is added.
type filler struct{ r *rand.Rand }

// words are for fields that take only some, and ways to start the rest.
var words = map[string][]string{
	"split": {"", "right", "down"}, "form": {"plain", "json"}, "action": {"run", "create", "edit", "use"}, "before": {"", "fails", "passes"},
	"state": {"idle", "working"}, "dir": {"/", "/src/é ü"}, "worktree": {"", "me/fix"}, "command": {"/bin/sh", "/opt/a b"}, "leader": {"/bin/claude"},
}

var someText = []string{"a", "é界👍", "two\nlines\t", `"'\{[,]}<&>`, "a\u2028b", "\ufffd", "null"}

var someLines = []string{"a", "é界👍", `"'\{[,]}<&>`, "a\u2028b", "a b"}

var instant = reflect.TypeFor[time.Time]()

func (f filler) pick(from []string) string { return from[f.r.IntN(len(from))] }

func (f filler) fill(v reflect.Value, field string) {
	switch v.Type() {
	case instant:
		if f.r.IntN(2) == 0 {
			v.Set(reflect.ValueOf(time.Unix(f.r.Int64N(1<<33), f.r.Int64N(1e9)).UTC()))
		}
		return
	case reflect.TypeFor[Event]():
		f.event(v)
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		f.fields(v)
		f.mend(v)
	case reflect.Pointer:
		if f.r.IntN(2) == 0 {
			v.Set(reflect.New(v.Type().Elem()))
			f.fill(v.Elem(), field)
		}
	case reflect.Slice:
		if n := f.r.IntN(4); n > 0 {
			v.Set(reflect.MakeSlice(v.Type(), n, n))
			for i := range n {
				f.fill(v.Index(i), field)
			}
		}
	case reflect.String:
		from := words[field]
		if from == nil {
			from = someLines
		}
		v.SetString(f.pick(from))
	case reflect.Int:
		v.SetInt([]int64{1, 2, 100, 999}[f.r.IntN(4)])
	case reflect.Uint64:
		v.SetUint([]uint64{0, 1, 1<<64 - 1}[f.r.IntN(3)])
	case reflect.Bool:
		v.SetBool(f.r.IntN(2) == 0)
	default:
		panic("the filler does not know " + v.Type().String())
	}
}

func (f filler) fields(v reflect.Value) {
	for i := range v.NumField() {
		name, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ",")
		f.fill(v.Field(i), name)
	}
}

func (f filler) event(v reflect.Value) {
	f.fields(v)
	e := v.Interface().(Event)
	all := []What{Began, Ended, NowIs, PromptTaken, Prompted, TurnEnded, ToolBegan, ToolEnded, Asked, StillWaits, Settled, NobodyWaits, ChildAnnounced, ChildDescribed, ChildrenLeft}
	e.What = all[f.r.IntN(len(all))]
	e.Parent = e.Child + "p"
	e.Failure = f.pick([]string{"", "passing", "limited", "needs_person"})
	switch e.What {
	case Ended:
		e.How = f.pick([]string{"finished", "crashed", "stopped", "unknown"})
	case TurnEnded:
		e.How = f.pick([]string{"completed", "failed", "interrupted", "unknown"})
	case Asked, StillWaits:
		e.Kind = f.pick([]string{"", "input", "permission"})
	}
	e, _ = e.only()
	v.Set(reflect.ValueOf(e))
}

// mend puts right what goes together in a request, where any mix of fields does not.
func (f filler) mend(v reflect.Value) {
	switch r := v.Addr().Interface().(type) {
	case *OpenWindow:
		if r.Split != "" {
			r.NewPage, r.Helper = false, false
		} else {
			r.Window = 0
		}
		r.Helper = r.Helper && len(r.Command) > 0
	case *SendKeys:
		r.Keys = append(r.Keys, Key{Text: f.pick(someText)})
	case *Key:
		if f.r.IntN(2) == 0 {
			r.Text = ""
		} else {
			r.Key = ""
		}
	case *ReadWindow:
		if r.From == nil {
			r.Lines = 0
		} else {
			r.Since = 0
		}
	case *AnswerAgent:
		r.Answers = append(r.Answers, Answer{Text: "a"})
	case *Answer:
		if len(r.Picks) > 0 {
			r.Text = ""
		}
	case *Answered:
		r.How = f.pick([]string{"accepted", "refused", "gone"})
	case *Observe:
		r.Events = append(r.Events, Event{What: NobodyWaits})
		if r.Question != nil {
			r.Question.ID, r.Question.Items = "", append(r.Question.Items, Item{Text: f.pick(someText)})
		}
	case *Call:
		if r.Items = nil; f.r.IntN(2) == 0 {
			r.Action, r.Items = "ask", []Item{{Text: f.pick(someText)}}
		}
	case *Programs:
		for _, all := range []*[]Program{&r.Agents, &r.Reviewers} {
			for i := range *all {
				(*all)[i] = Program{Task: fmt.Sprint(i), Command: append((*all)[i].Command, "/bin/sh")}
			}
		}
	case *JobOutput:
		if f.r.IntN(2) == 0 {
			r.Task, r.Finding = "", 0
		} else {
			r.Criterion, r.Before = "", false
		}
	}
}

// sample makes one of a kind and fills it.
func sample[M any](f filler, k kind[M]) reflect.Value {
	empty, _ := k.read([]byte("{}"))
	v := reflect.New(reflect.TypeOf(empty)).Elem()
	f.fill(v, "")
	return v
}

// oneLine reports whether line is one, with its line break.
func oneLine(line []byte) bool { return bytes.IndexByte(line, '\n') == len(line)-1 }

// What is encoded decodes to the same, on one line.
func TestEveryRequestAndReplySurvives(t *testing.T) {
	t.Parallel()
	for seed := range uint64(200) {
		f := filler{rand.New(rand.NewPCG(seed, 1))}
		id := 1 + f.r.Uint64N(maxID)
		for _, k := range requests {
			r := sample(f, k).Interface().(Request)
			line, err := EncodeRequest(id, r)
			if err != nil {
				t.Fatalf("seed %d: %#v: %v", seed, r, err)
			}
			if gotID, got, err := DecodeRequest(line); err != nil || gotID != id || !reflect.DeepEqual(got, r) || !oneLine(line) {
				t.Fatalf("seed %d: %s\nis %d, %#v, %v\nnot %#v", seed, line, gotID, got, err, r)
			}
		}
		for _, k := range replies {
			r := sample(f, k).Interface().(Reply)
			line, err := EncodeReply(id, r)
			if err != nil {
				t.Fatalf("seed %d: %#v: %v", seed, r, err)
			}
			if gotID, got, err := DecodeReply(line); err != nil || gotID != id || !reflect.DeepEqual(got, r) || !oneLine(line) {
				t.Fatalf("seed %d: %s\nis %d, %#v, %v\nnot %#v", seed, line, gotID, got, err, r)
			}
		}
	}
}

// texts calls do with each string and list in a value, by where it is.
func texts(v reflect.Value, at string, do func(at string, v reflect.Value)) {
	switch v.Kind() {
	case reflect.Struct:
		if v.Type() == instant {
			return
		}
		for i := range v.NumField() {
			texts(v.Field(i), at+"."+v.Type().Field(i).Name, do)
		}
	case reflect.Pointer:
		if !v.IsNil() {
			texts(v.Elem(), at, do)
		}
	case reflect.Slice:
		do(at, v)
		for i := range v.Len() {
			texts(v.Index(i), at+"[]", do)
		}
	case reflect.String:
		do(at, v)
	}
}

// Whatever is over a limit is refused, in every field that there is.
func TestEveryFieldHasALimit(t *testing.T) {
	t.Parallel()
	tried := map[string]bool{}
	for seed := range uint64(30) {
		f := filler{rand.New(rand.NewPCG(seed, 2))}
		for _, k := range requests {
			v := sample(f, k)
			texts(v, k.name, func(at string, part reflect.Value) {
				if tried[at] || part.Len() == 0 {
					return
				}
				tried[at] = true
				was := reflect.New(part.Type()).Elem()
				was.Set(part)
				try := func(what string, bad reflect.Value) {
					part.Set(bad)
					if line, err := EncodeRequest(1, v.Interface().(Request)); err == nil {
						t.Errorf("%s can be %s: %.200s", at, what, line)
					}
					part.Set(was)
				}
				if part.Kind() == reflect.String {
					long := was.String() + strings.Repeat("x", maxText)
					try("too long", reflect.ValueOf(long).Convert(part.Type()))
					try("no UTF-8", reflect.ValueOf(was.String()+"\xff").Convert(part.Type()))
					return
				}
				many := was
				for many.Len() <= max(MaxKeys, maxArgs) {
					many = reflect.AppendSlice(many, was)
				}
				try("too many", many)
			})
			if _, err := EncodeRequest(1, v.Interface().(Request)); err != nil {
				t.Fatalf("seed %d: it was not put back: %v", seed, err)
			}
		}
	}
	if len(tried) < 100 {
		t.Errorf("only %d fields were tried", len(tried))
	}
}

// Whatever anyone writes is a request that can be made again, or a refusal that can be sent.
func FuzzDecode(f *testing.F) {
	for seed := range uint64(3) {
		fill := filler{rand.New(rand.NewPCG(seed, 3))}
		for _, k := range requests {
			line, err := EncodeRequest(1, sample(fill, k).Interface().(Request))
			if err != nil {
				f.Fatal(err)
			}
			f.Add(line)
		}
		for _, k := range replies {
			line, err := EncodeReply(1, sample(fill, k).Interface().(Reply))
			if err != nil {
				f.Fatal(err)
			}
			f.Add(line)
		}
	}
	f.Add([]byte(`{"v":1,"id":1,"do":"observe","with":{"agent":"\ud800","events":[null,{"what":"began","at":"9999-12-31T23:59:59-23:59"}]}}`))
	f.Add([]byte(`{"V":1,"v":1,"Id":1,"DO":"run","with":null,"with":{"command":"a","Command":"b"}}`))
	f.Add([]byte("{\"v\":1,\"id\":1,\"do\":\"run\",\"with\":{\"command\":\"\xff\\"))
	f.Fuzz(func(t *testing.T, line []byte) {
		refused := func(err error) {
			r := refusal(t, err)
			if back, err := EncodeReply(0, r); err != nil || len(back) > 16*maxRefusal {
				t.Fatalf("%q is refused with what cannot be sent: %v", line, err)
			}
		}
		id, r, err := DecodeRequest(line)
		switch {
		case err != nil:
			if refused(err); r != nil {
				t.Fatalf("%q is %#v as well as %v", line, r, err)
			}
		default:
			again, err := EncodeRequest(id, r)
			if err != nil {
				t.Fatalf("%q is %#v, which cannot be made: %v", line, r, err)
			}
			if gotID, got, err := DecodeRequest(again); err != nil || gotID != id || !same(got, r) {
				t.Fatalf("%q is %#v, and made again %#v, %v", line, r, got, err)
			}
		}
		if _, _, err := DecodeReply(line); err != nil {
			refused(err)
		}
	})
}

// same goes by the line, in which an empty list is none and a time is the same in any zone.
func same(a, b Request) bool {
	x, errX := EncodeRequest(1, a)
	y, errY := EncodeRequest(1, b)
	return errX == nil && errY == nil && bytes.Equal(x, y)
}
