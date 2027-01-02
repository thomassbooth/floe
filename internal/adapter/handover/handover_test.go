package handover

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
)

func example() State {
	at := func(sec int64) time.Time { return time.Unix(sec, 5).UTC() }
	who := observed.Origin{Process: observed.Process{PID: 7, Started: 70}, Outer: []observed.Process{{PID: 6, Started: 60}}, Conversation: "c1", Window: "9", Harness: "robot"}
	turn := domain.HeldTurn{Agent: "agent-2", Execution: 1, Turn: 3, Conversation: "c1"}
	question := &domain.Question{ID: "q1", Kind: domain.QuestionChoice, Items: []domain.QuestionItem{{Header: "Way", Text: "Which way?", Options: []domain.QuestionOption{{Label: "Left", Description: "It is shorter"}}}}}
	return State{
		Release: "v1.0.0", Socket: "/run/floe/default.sock", Lock: 5, StateLock: -1, Listener: 7,
		SessionsRefused: "permission denied", JobsRefused: "no space left on device",
		Gates: []Gate{{Pane: 3, Path: "/run/floe/gates/a", Listener: 13}, {Pane: 9, Path: "/run/floe/gates/b", Listener: 14}},
		Handover: domain.Handover{
			Sessions: []domain.SavedSession{
				{Name: "work", Area: domain.Rect{W: 80, H: 24}, Page: 1, Windows: []domain.SavedWindow{
					{ID: 1, Page: 1, Pane: 3, Frame: domain.Rect{W: 40, H: 24}, Focused: true, Dir: "/src"},
					{ID: 4, Page: 1, Pane: 9, Frame: domain.Rect{X: 40, W: 40, H: 24}, Name: "api", Conversation: domain.Conversation{Kind: "claude", ID: "c1"}},
				}},
				{Name: "other", Area: domain.Rect{W: 80, H: 24}, Page: 1, Windows: []domain.SavedWindow{{ID: 1, Page: 1, Pane: 4, Frame: domain.Rect{W: 80, H: 24}}}},
			},
			Orders: map[string]domain.HeldSession{"work": {Focused: []domain.WindowID{2, 1}, Minimized: []domain.WindowID{1}, LastWindow: 5, LastPage: 3}},
			Recent: []string{"other", "work"},
			Jobs: domain.HeldJobs{
				Jobs: []domain.Job{{ID: 2, Name: "csv-export", Goal: "Export it", Told: true, Recovering: true, LeaderCut: true, Tasks: []domain.Task{{
					ID: 4, Job: 2, Name: "api", Prompt: "Add it", State: domain.TaskWorking, Recovery: domain.CarriedOn, AgentSeen: true, AgentStarted: at(20),
					Reminded: true, Untold: true, RetryAt: at(90), FailedTurns: 2, TurnFailure: heard.Outside("overloaded"),
				}}}},
				Handed: map[domain.PaneID]domain.TaskID{9: 4}, LastTask: 6, LastJob: 3, Restored: at(10),
				Envs: map[domain.JobID][]string{2: {"PATH=/bin"}},
			},
			Agents: domain.HeldAgents{
				Standing: []observed.Standing{{
					Agent: "agent-2", Execution: 1, Name: "robot", Who: who, Tells: observed.Tells{Events: true, EndsUnsaid: true},
					Turn:     observed.StandingTurn{Number: 3, State: agent.Active, Name: "t3", Conversation: "c1", Lively: at(50), Ended: at(40)},
					Tools:    []observed.OpenTool{{ID: "x-1", Call: "x", Tool: "shell", Marks: []string{"ls"}, Began: at(50)}},
					Requests: []observed.OpenRequest{{ID: "r-1", Asked: observed.Asked{Request: "r", Kind: agent.Input, Text: "Which way?", Call: "x"}, At: at(51), InTurn: true}},
					Answered: at(30), Said: at(31), Prompt: observed.LastPrompt{Text: "Fix it", Conversation: "c1", At: at(41)}, Made: 2,
				}, {
					Agent: "agent-3", Execution: 2, Lead: "agent-2", Parent: "agent-2", Who: observed.Origin{Child: "k", Window: "9", Harness: "robot"},
					Inside:  agent.Place{Execution: agent.ExecutionID{Agent: "agent-2", Number: 1}, Turn: 3},
					Details: observed.Details{Call: "y", Kind: "critic", About: "Looking", Background: true},
					Turn:    observed.StandingTurn{Number: 1, State: agent.Failed, Failure: agent.Failure{Why: "limit", Kind: agent.Limited, Resets: at(99)}, Waits: true},
				}},
				Made: 3, Processes: []observed.Origin{who}, Ahead: time.Second,
				Windows: []domain.HeldWindow{{
					Pane:   9,
					Shown:  domain.HeldAgent{Kind: "robot", State: domain.AgentBlocked, Since: at(51), Message: "Which way?", About: "Fixing it", Question: question, AsksLeader: true, Subagents: []domain.HeldSubagent{{ID: "k", Kind: "critic", State: domain.AgentWorking, Since: at(45)}}},
					Behind: &domain.HeldRest{Agent: domain.HeldAgent{Kind: "robot", State: domain.AgentIdle, Failed: true, Since: at(44)}, Awaited: true},
					Screen: &domain.HeldScreen{
						Notice: domain.PaneNotice{Pane: 9, Kind: domain.NoticeAgent, Text: "robot", Agent: domain.AgentBlocked, Sure: true, Branch: "main", Path: "/src", Dialog: &domain.Dialog{Text: "Which way?", Rows: []domain.DialogRow{{Number: 1, Text: "Left"}}, Cursor: 1}, Conversation: "c1", Process: who.Process},
						Was:    domain.AgentWorking, Since: at(52), Asked: at(53),
					},
					AtPrompt: true, Conversations: []string{"c1"}, Told: []domain.Conversation{{Kind: "robot", ID: "c1"}},
					Calls:    []domain.ToolCall{{ID: "x", New: "ls", Dir: "/src"}},
					Requests: []domain.HeldRequest{{Agent: "agent-2", ID: "r-1", Who: who, Name: "r", Question: question}},
					Keyed:    at(33), Drafted: at(34), Wrote: at(35), First: "Begin", Typed: at(36), Before: turn, Failed: turn, FailedAt: at(37),
					Asks: &domain.HeldAsk{ID: "q1", Requests: "agent-2/r-1", Task: 4, Leader: 3, Since: at(51), Unread: at(52), Standing: domain.Standing{Of: domain.AskedOfLeader, Called: true},
						Told: &domain.HeldTold{Leader: 3, By: turn, At: at(54), Times: 1, Rested: true}},
					Ended:  &domain.HeldEnd{Task: 4, By: turn, At: at(38)},
					Unread: &domain.HeldKey{Call: "x", Dialog: domain.Dialog{Text: "Which way?", Rows: []domain.DialogRow{{Number: 1, Text: "Left"}}, Cursor: 1}},
				}},
			},
			Bells: []domain.PaneID{9}, LastPane: 12,
			Panes:    []domain.HeldPane{{ID: 3, State: []byte("three"), Terminal: 11}, {ID: 9, State: []byte{0, 1}, Terminal: 12}},
			Confined: []domain.HeldConfined{{Pane: 3, Spoke: true, Been: true}, {Pane: 9, Born: true, By: 3, Group: 3, Run: "floe-abc"}},
		},
	}
}

// same takes a list that is empty for one that is not there.
func same(a, b State) bool { return text(a) == text(b) }

// text has what pointers point to as well.
func text(s State) string {
	agents, err := json.Marshal(s.Agents)
	if err != nil {
		panic(err)
	}
	s.Agents = domain.HeldAgents{}
	return fmt.Sprintf("%+v\n%s", s, agents)
}

func TestAStateComesBackFromAFileThatNobodyElseCanRead(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	f, err := Write(dir, example())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("it is there to be found: %v", left)
	}
	if info, err := f.Stat(); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("its mode is %v, %v", info.Mode(), err)
	}
	for range 2 { // who shares the file has read it before
		got, err := Read(f)
		if err != nil {
			t.Fatal(err)
		}
		if want := example(); !same(got, want) {
			t.Fatalf("got\n%s\nwant\n%s", text(got), text(want))
		}
	}
	if files := example().Files(); !reflect.DeepEqual(files, []int{5, 7, 11, 12, 13, 14}) {
		t.Errorf("its files are %v", files)
	}
}

// What an older floe hands over can be taken over. After a change of version,
// FLOE_WRITE_SAVED=1 writes the file for the new one. The others are never to be written
// again.
func TestStatesOfOlderVersionsAreRead(t *testing.T) {
	t.Parallel()
	file := func(version int) string { return filepath.Join("testdata", fmt.Sprintf("state-v%d", version)) }
	if os.Getenv("FLOE_WRITE_SAVED") != "" {
		raw, err := encode(example())
		if err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(file(version), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(raw); err != nil {
			t.Fatal(err)
		}
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for v := 1; v <= version; v++ {
		raw, err := os.ReadFile(file(v))
		if err != nil {
			t.Fatal(err)
		}
		want := example()
		if v < 2 {
			want.Gates, want.Confined = nil, nil
		}
		for i := range want.Confined {
			if v < 3 {
				want.Confined[i].Run = ""
			}
		}
		if got, err := decode(raw); err != nil || !same(got, want) {
			t.Errorf("version %d comes back as %s, %v", v, text(got), err)
		}
	}
}

func TestADamagedStateIsRefused(t *testing.T) {
	t.Parallel()
	raw, err := encode(example())
	if err != nil {
		t.Fatal(err)
	}
	for n := range raw {
		if _, err := decode(raw[:n]); err == nil {
			t.Fatalf("the first %d of %d bytes are taken for all", n, len(raw))
		}
	}
	raw[0]++
	if _, err := decode(raw); err == nil || !strings.Contains(err.Error(), "unknown version") {
		t.Errorf("of another version: %v", err)
	}
}

func TestOnlyAFloeThatSaysSoCanTakeOver(t *testing.T) {
	t.Parallel()
	f, err := Write(t.TempDir(), example())
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for script, want := range map[string]string{
		"test -s /dev/fd/3 && echo ready": "",
		"echo no such flag >&2; exit 2":   "no such flag",
		"echo usage":                      "does not say",
		"echo ready; exit 1":              "exit status 1",
		"exec sleep 600":                  "within 2s",
	} {
		err := Check("/bin/sh", []string{"-c", script}, f, 2*time.Second)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: got %v", script, err)
		}
	}
	if err := Check(filepath.Join(t.TempDir(), "gone"), nil, f, time.Second); err == nil {
		t.Error("a floe that is not there can take over")
	}
}

// stageEnv has the test binary play a server: it runs itself in its own place, and then
// starts a program.
const stageEnv = "HANDOVER_TEST_STAGE"

func TestMain(m *testing.M) {
	kept, other := os.Getenv("HANDOVER_TEST_KEPT"), os.Getenv("HANDOVER_TEST_OTHER")
	open := func() string { return fmt.Sprintf("kept %t other %t", isOpen(kept), isOpen(other)) }
	switch os.Getenv(stageEnv) {
	case "":
		os.Exit(m.Run())
	case "old":
		a, err := os.Open(kept)
		if err != nil {
			panic(err)
		}
		b, err := os.Open(other)
		if err != nil {
			panic(err)
		}
		// As one that whoever started floe left open.
		if err := closeOnExec(int(b.Fd()), false); err != nil {
			panic(err)
		}
		if err := Replace(kept+".gone", nil, []int{int(a.Fd())}); err == nil {
			panic("a floe that is not there runs")
		}
		child("after a failure")
		fmt.Println("pid", os.Getpid())
		_ = os.Setenv(stageEnv, "new")
		panic(Replace(os.Args[0], nil, []int{int(a.Fd())}))
	case "new":
		fmt.Println("pid", os.Getpid())
		fmt.Println("the next:", open())
		if err := KeepToSelf(); err != nil {
			panic(err)
		}
		child("a program of it")
	case "child":
		fmt.Println(open())
	}
}

func child(who string) {
	fmt.Printf("%s: ", who)
	// Of a variable that is there twice the first counts, and this would go on without end.
	if err := os.Setenv(stageEnv, "child"); err != nil {
		panic(err)
	}
	attr := &os.ProcAttr{Files: []*os.File{nil, os.Stdout, os.Stderr}, Env: os.Environ()}
	p, err := os.StartProcess(os.Args[0], os.Args[:1], attr)
	if err != nil {
		panic(err)
	}
	if _, err := p.Wait(); err != nil {
		panic(err)
	}
}

// isOpen reports whether this process has a file open, under any number.
func isOpen(path string) bool {
	var want, got syscall.Stat_t
	if err := syscall.Stat(path, &want); err != nil {
		panic(err)
	}
	for fd := range 256 {
		if syscall.Fstat(fd, &got) == nil && got.Dev == want.Dev && got.Ino == want.Ino {
			return true
		}
	}
	return false
}

func TestOnlyTheFilesToKeepStayOpenAndNoProgramGetsThem(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	kept, other := filepath.Join(dir, "kept"), filepath.Join(dir, "other")
	for _, path := range []string{kept, other} {
		if err := os.WriteFile(path, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	p, err := os.StartProcess(os.Args[0], os.Args[:1], &os.ProcAttr{
		Files: []*os.File{nil, w, w}, Env: append(os.Environ(), stageEnv+"=old", "HANDOVER_TEST_KEPT="+kept, "HANDOVER_TEST_OTHER="+other),
	})
	_ = w.Close()
	if err != nil {
		t.Fatal(err)
	}
	_ = r.SetReadDeadline(time.Now().Add(20 * time.Second))
	_, _ = out.ReadFrom(r)
	if _, err := p.Wait(); err != nil {
		t.Fatal(err)
	}
	pid := fmt.Sprintf("pid %d\n", p.Pid)
	want := "after a failure: kept false other false\n" + pid + pid + "the next: kept true other false\na program of it: kept false other false\n"
	if out.String() != want {
		t.Errorf("got\n%s\nwant\n%s", out.String(), want)
	}
}
