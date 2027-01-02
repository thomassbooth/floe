package remote

import (
	"fmt"
	"math/rand/v2"
	"net"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
	"github.com/thomassbooth/floe/internal/script"
	"github.com/thomassbooth/floe/internal/service"
)

// The client's half of the words of the gate is in another package than the server's. These
// send what a command of floe says through both.

// gateWords fills values of any type by reflection, so that a new field is covered from the
// day it is added.
type gateWords struct{ r *rand.Rand }

func (f gateWords) fill(v reflect.Value) {
	pick := func(from ...any) { v.Set(reflect.ValueOf(from[f.r.IntN(len(from))]).Convert(v.Type())) }
	switch v.Interface().(type) {
	case heard.Text:
		var text string
		f.fill(reflect.ValueOf(&text).Elem())
		v.Set(reflect.ValueOf(heard.From(7, text)))
		return
	case heard.Heard[*domain.Question]:
		var q *domain.Question
		f.fill(reflect.ValueOf(&q).Elem())
		v.Set(reflect.ValueOf(heard.From(7, q)))
		return
	case time.Time:
		pick(time.Time{}, time.Unix(1700000000, 5).UTC())
		return
	case agent.ExitReason:
		pick(agent.Finished, agent.Crashed, agent.Stopped, agent.ExitUnknown)
		return
	case agent.TurnState:
		pick(agent.Completed, agent.Failed, agent.Interrupted, agent.EndUnknown)
		return
	case agent.RequestKind:
		pick(agent.RequestKind(0), agent.Input, agent.Permission)
		return
	case agent.FailureKind:
		pick(agent.FailureUnknown, agent.Passing, agent.Limited, agent.NeedsPerson)
		return
	case agent.Status:
		pick(agent.StatusIdle, agent.StatusWorking, agent.StatusNeedsInput, agent.StatusNeedsPermission, agent.StatusNeedsSomeone)
		return
	case domain.CallAction:
		pick(domain.CallRun, domain.CallCreate, domain.CallEdit, domain.CallUse)
		return
	case domain.AgentState:
		pick(domain.AgentWorking, domain.AgentBlocked, domain.AgentIdle, domain.AgentQuiet)
		return
	case domain.FailureKind:
		pick(domain.FailureUnknown, domain.FailurePassing, domain.FailureLimited, domain.FailureNeedsPerson)
		return
	case domain.QuestionKind:
		pick(domain.QuestionChoice, domain.QuestionPermission)
		return
	}
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			f.fill(v.Field(i))
		}
	case reflect.Slice:
		if n := f.r.IntN(3); n > 0 {
			v.Set(reflect.MakeSlice(v.Type(), n, n))
			for i := range n {
				f.fill(v.Index(i))
			}
		}
	case reflect.Pointer:
		if f.r.IntN(2) == 0 {
			v.Set(reflect.New(v.Type().Elem()))
			f.fill(v.Elem())
		}
	case reflect.String:
		pick("", "a", "é界👍", `"'\{<&>`, "a b")
	case reflect.Bool:
		v.SetBool(f.r.IntN(2) == 0)
	case reflect.Int, reflect.Int64:
		v.SetInt(f.r.Int64N(100))
	default:
		panic("no words for a " + v.Type().String())
	}
}

func filled[T any](f gateWords) (v T) {
	f.fill(reflect.ValueOf(&v).Elem())
	return v
}

// throughGate has a client ask by a gate, which replies with reply, and returns what arrived.
func throughGate(t *testing.T, cmd domain.Command, reply gate.Reply) (gate.Request, domain.Result) {
	t.Helper()
	near, far := net.Pipe()
	defer far.Close()
	client := NewGateClient(near)
	defer client.Close()
	result := client.Request(cmd)
	got := make(chan gate.Request, 1)
	go func() {
		defer close(got)
		lines := gate.Lines(far, gate.MaxRequest)
		if !lines.Scan() {
			return
		}
		id, r, err := gate.DecodeRequest(lines.Bytes())
		if err != nil {
			t.Errorf("the gate refuses %s: %v", lines.Bytes(), err)
			return
		}
		got <- r
		line, err := gate.EncodeReply(id, reply)
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = far.Write(line)
	}()
	select {
	case r := <-result:
		_ = far.Close() // it may never have been sent
		return <-got, r
	case <-time.After(10 * time.Second):
		t.Fatalf("no result for %+v", cmd)
	}
	return nil, domain.Result{}
}

var someClaims = []observed.Claim{
	observed.Began{}, observed.Ended{}, observed.NowIs{}, observed.PromptTaken{}, observed.Prompted{}, observed.TurnEnded{},
	observed.ToolBegan{}, observed.ToolEnded{}, observed.Asked{}, observed.StillWaits{}, observed.Settled{}, observed.NobodyWaits{},
	observed.ChildAnnounced{}, observed.ChildDescribed{}, observed.ChildrenLeft{},
}

// What an agent's hook says means the same from inside a sandbox, but for whose it is, which is
// for the server to find out.
func TestPropertyWhatAnAgentSaysMeansTheSameByAGate(t *testing.T) {
	t.Parallel()
	here := observed.Origin{Process: observed.Process{PID: 41, Started: 7}, Outer: []observed.Process{{PID: 40, Started: 6}}}
	for seed := range uint64(600) {
		f := gateWords{rand.New(rand.NewPCG(seed, 1))}
		want := domain.ObserveAgent{Dir: []string{"", "/src/é ü"}[seed%2], Call: filled[*domain.ToolCall](f), Question: filled[*domain.Question](f)}
		if c := want.Call; c != nil {
			c.Dir, c.Path, c.Items = "/src", "/src/a", nil
			if seed%3 == 0 {
				c.Action, c.Items = domain.CallAsk, []domain.QuestionItem{filled[domain.QuestionItem](f)}
			}
			for i := range c.Items {
				c.Items[i].Text, c.Items[i].Dir = "Which?", "/src"
			}
		}
		if q := want.Question; q != nil {
			// The server numbers questions, and only says itself whose they are.
			*q = domain.Question{Kind: q.Kind, Items: append(q.Items, filled[domain.QuestionItem](f))}
			for i := range q.Items {
				q.Items[i].Text, q.Items[i].Dir = "Which?", ""
			}
		}
		for i := range 2 {
			claim := reflect.New(reflect.TypeOf(someClaims[(int(seed)+i*7)%len(someClaims)])).Elem()
			f.fill(claim)
			if d, ok := claim.Interface().(observed.ChildDescribed); ok {
				d.Child = "c2"
				claim.Set(reflect.ValueOf(d))
			}
			said := claim.Interface().(observed.Claim)
			who := observed.Origin{Harness: "pi", Conversation: "s1", Child: []string{"", "c1"}[f.r.IntN(2)], Parent: []string{"", "s1"}[f.r.IntN(2)]}
			want.Observations = append(want.Observations, observed.Observation{
				Who: who, At: time.Unix(1700000000+int64(i), 0).UTC(), Turn: filled[string](f), What: said,
			})
		}
		sent := want
		sent.Pane = OwnWindow
		sent.Observations = slices.Clone(want.Observations)
		for i := range sent.Observations {
			// Whoever says it is another process is not believed.
			sent.Observations[i].Who.Process, sent.Observations[i].Who.Window = observed.Process{PID: 1, Started: 1}, "9"
			if left, ok := want.Observations[i].What.(observed.ChildrenLeft); ok {
				var named []string
				for _, id := range left.Running {
					if id != "" {
						named = append(named, id)
					}
				}
				want.Observations[i].What = observed.ChildrenLeft{Running: named}
			}
			want.Observations[i].Who.Process, want.Observations[i].Who.Outer = here.Process, here.Outer
		}
		r, result := throughGate(t, sent, gate.Noted{ByAnother: true})
		o, ok := r.(gate.Observe)
		if !ok || result.Err != nil || !result.RunByAnother {
			t.Fatalf("seed %d: it arrives as %T, with %+v, and was\n%s", seed, r, result, plain(want))
		}
		if got := service.ObserveCommand(o, here); !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: it arrives as\n%s\nand was\n%s", seed, plain(got), plain(want))
		}
	}
}

func plain(c domain.ObserveAgent) string {
	return fmt.Sprintf("dir %q, call %+v, question %+v, %+v", c.Dir, c.Call, c.Question, c.Observations)
}

// What the server says of an agent in sandbox 7 shows in there as it does outside, as far as it
// is told there. In another sandbox no word of it shows.
func TestPropertyAnAgentLooksTheSameByAGate(t *testing.T) {
	t.Parallel()
	for seed := range uint64(400) {
		f := gateWords{rand.New(rand.NewPCG(seed, 2))}
		w := domain.WindowInfo{Session: 4, SessionName: "main", Window: 2, Page: 1, Pane: 9, Label: heard.From(7, "fix"), Agent: filled[domain.Agent](f)}
		w.Agent.Kind, w.Agent.Failed = "pi", w.Agent.Failed && w.Agent.State == domain.AgentIdle
		_, result := throughGate(t, domain.ListWindows{}, gate.WindowList{Seq: 1, Windows: []gate.Window{service.GateWindow(w, 7, 9)}})
		if result.Err != nil || len(result.Windows) != 1 {
			t.Fatalf("seed %d: %+v", seed, result)
		}
		got, want := result.Windows[0], w
		if got.Target() != want.Target() || got.Label != heard.Outside("fix") || got.Pane != want.Pane || got.Page != want.Page {
			t.Fatalf("seed %d: the window is %+v, and was %+v", seed, got, want)
		}
		if got.Agent.Status() != want.Agent.Status() {
			t.Fatalf("seed %d: it is %q, and was %q: %+v", seed, got.Agent.Status(), want.Agent.Status(), want.Agent)
		}
		// Of these a sandbox is not told, or only by the status.
		a, b := got.Agent, unmarked(want.Agent)
		for _, x := range []*domain.Agent{&a, &b} {
			x.Unseen, x.AsksLeader, x.Hushed, x.Checked, x.Reviewed, x.Prompt, x.Dir, x.Branch = false, false, false, false, false, heard.Outside(""), heard.Outside(""), heard.Outside("")
			if x.Question.Any() {
				x.Question = heard.Outside(&domain.Question{ID: x.Question.ForUser().ID, Kind: x.Question.ForUser().Kind, Items: x.Question.ForUser().Items})
			}
		}
		if !reflect.DeepEqual(a, b) {
			t.Fatalf("seed %d: the agent is\n%+v\nand was\n%+v", seed, a.Held(), b.Held())
		}
		if elsewhere := service.GateWindow(w, 8, 9).Agent; elsewhere != nil {
			silent := service.GateWindow(w, 8, 9).Name == "" && elsewhere.Message == "" && elsewhere.Dir == "" && elsewhere.About == "" && elsewhere.Question == nil
			for _, s := range elsewhere.Subagents {
				silent = silent && s.About == "" && s.Message == ""
			}
			if !silent {
				t.Fatalf("seed %d: in another sandbox the agent is %+v", seed, elsewhere)
			}
		}
	}
}

// unmarked is the agent as if it were outside.
func unmarked(a domain.Agent) domain.Agent {
	h := a.Held()
	h.From = heard.Nowhere
	return h.Agent()
}

// Every key that floe send-keys can name is the same key once it is through.
func TestPropertyKeysAreTheSameByAGate(t *testing.T) {
	t.Parallel()
	names := []string{"enter", "ctrl+c", "alt+x", "shift+tab", "up", "f5", "space", "a", "é", "界", "hello world", "ctrl+shift+up", "esc", "-", "+", "A"}
	for seed := range uint64(300) {
		r := rand.New(rand.NewPCG(seed, 3))
		var args []string
		for range 1 + r.IntN(6) {
			args = append(args, names[r.IntN(len(names))])
		}
		keys, err := script.ParseKeys(args, false)
		if err != nil {
			t.Fatal(err)
		}
		got, result := throughGate(t, domain.Scripted{Pane: 3, Command: domain.SendKeys{Keys: keys}}, gate.Done{})
		sent, ok := got.(gate.SendKeys)
		if !ok || result.Err != nil || sent.Window != 3 {
			t.Fatalf("%q arrive as %+v: %v", args, got, result.Err)
		}
		if back, err := service.KeysOf(sent.Keys); err != nil || !reflect.DeepEqual(back, keys) {
			t.Fatalf("%q arrive as %+v, and were %+v (%v)", args, back, keys, err)
		}
	}
}

// A job's file says the same job by a gate as it does outside, but that it is in a sandbox,
// which is not for the file to say there.
func TestPropertyAJobFileMeansTheSameByAGate(t *testing.T) {
	t.Parallel()
	for seed := range uint64(600) {
		f := gateWords{rand.New(rand.NewPCG(seed, 4))}
		want := filled[domain.JobSpec](f)
		// A file has no empty name or entry in a list, and the gate takes none.
		noEmpty(reflect.ValueOf(&want).Elem())
		for i := range want.Criteria {
			want.Criteria[i].Before = []domain.Before{0, domain.BeforeFails, domain.BeforePasses}[f.r.IntN(3)]
		}
		for i := range want.Tasks {
			// The gate takes no other words for a branch, which is for another test.
			want.Tasks[i].Worktree = []string{"", "side", "fix/é"}[f.r.IntN(3)]
			// Without retry: N, a file has no number of times.
			if !want.Tasks[i].Retry.Set {
				want.Tasks[i].Retry.Times = 0
			}
		}
		lead := seed%2 == 0
		near, far := net.Pipe()
		client := NewGateClient(near)
		arrived := make(chan gate.Request, 1)
		go func() {
			defer close(arrived)
			// Closed whatever comes, or the client waits for an answer without end.
			defer far.Close()
			lines := gate.Lines(far, gate.MaxRequest)
			if !lines.Scan() {
				return
			}
			id, r, err := gate.DecodeRequest(lines.Bytes())
			if err != nil {
				t.Errorf("seed %d: the gate refuses %s: %v", seed, lines.Bytes(), err)
				return
			}
			arrived <- r
			// Not the answer that it waits for, so that it asks no more.
			line, _ := gate.EncodeReply(id, gate.Done{})
			_, _ = far.Write(line)
		}()
		_, err := client.Apply(want, "/src", lead, nil)
		client.Close()
		r, sent := <-arrived
		if !sent {
			t.Fatalf("seed %d: nothing arrives, as %v, of\n%+v", seed, err, want)
		}
		got, ok := r.(gate.ApplyJob)
		if !ok || !got.Plan || got.Lead != lead || got.Dir != "/src" {
			t.Fatalf("seed %d: it arrives as %+v", seed, r)
		}
		want.Sandbox = true
		if back := service.SpecOf(got.Job); !reflect.DeepEqual(back, want) {
			t.Fatalf("seed %d: it arrives as\n%+v\nand was\n%+v", seed, back, want)
		}
	}
}

// noEmpty gives every name and every string in a list of v some text.
func noEmpty(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		for i := range v.NumField() {
			if f := v.Field(i); v.Type().Field(i).Name == "Name" && f.String() == "" {
				f.SetString("x")
			} else {
				noEmpty(f)
			}
		}
	case reflect.Slice:
		for i := range v.Len() {
			if e := v.Index(i); e.Kind() == reflect.String && e.String() == "" {
				e.SetString("x")
			} else {
				noEmpty(e)
			}
		}
	}
}
