package protocol

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"maps"
	"net"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
)

func pipe(t testing.TB) (*Conn, *Conn) {
	t.Helper()
	a, b := net.Pipe()
	ca, cb := NewConn(a), NewConn(b)
	t.Cleanup(func() {
		_ = ca.Close()
		_ = cb.Close()
	})
	return ca, cb
}

func roundTrip(t *testing.T, m Message) Message {
	t.Helper()
	a, b := pipe(t)
	errc := make(chan error, 1)
	go func() { errc <- a.Send(m) }()
	got, err := b.Receive()
	if err != nil {
		t.Fatalf("receive %T: %v", m, err)
	}
	if err := <-errc; err != nil {
		t.Fatalf("send %T: %v", m, err)
	}
	return got
}

func TestEveryCommandCrosses(t *testing.T) {
	r := domain.Rect{X: 1, Y: 2, W: 30, H: 10}
	samples := []domain.Command{
		domain.IdentifyClient{PID: 4321},
		domain.SetArea{Size: domain.Size{W: 80, H: 23}},
		domain.AttachSession{Name: "work"},
		domain.CreateSession{Name: "play", Dir: "/src", Detached: true},
		domain.SwitchSession{ID: 3},
		domain.CycleSession{Delta: -1},
		domain.RenameSession{Name: "renamed"},
		domain.MoveSession{ID: 3, Before: 2},
		domain.KillSession{ID: 2},
		domain.NewWindow{Frame: r},
		domain.SplitWindow{ID: 2, Dir: domain.Right},
		domain.FocusDirection{ID: 2, Dir: domain.Up},
		domain.FocusWindow{ID: 4},
		domain.ResizeWindow{ID: 2, Dir: domain.Left, Amount: 2},
		domain.MoveWindow{ID: 2, Dir: domain.Down, Amount: 1},
		domain.CycleFocus{Delta: -1},
		domain.CyclePage{Delta: -1},
		domain.MoveToPage{Session: 2, ID: 3, Page: domain.ToPage{New: true, Of: 4, Delta: 1}},
		domain.PlaceWindow{ID: 2, Frame: r},
		domain.ResizeWindowEdge{ID: 2, Edge: domain.Right, Position: 40},
		domain.ToggleMaximize{ID: 1},
		domain.SnapWindow{ID: 1, Zone: domain.ZoneRight},
		domain.Tidy{},
		domain.CloseWindow{Session: 2, ID: 5},
		domain.SendKey{Key: domain.Key{Code: 'é', Text: "é", Mod: domain.ModAlt}, Window: 2},
		domain.SendMouse{Session: 2, Window: 1, Event: domain.MouseEvent{Action: domain.MouseWheel, Button: domain.WheelUp, X: 3, Y: 4, Mod: domain.ModShift}},
		domain.Paste{Text: "pasted\ntext"},
		domain.MinimizeWindow{ID: 3},
		domain.RestoreMinimized{},
		domain.TogglePin{ID: 4},
		domain.RenameWindow{ID: 3, Name: "build"},
		domain.Scripted{Pane: 7, Session: 2, Command: domain.RenameWindow{Name: "logs"}},
		domain.ObserveAgent{
			Pane: 7, Observations: []observed.Observation{{Turn: "p1", What: observed.PromptTaken{}}}, Dir: "/src",
			Call: &domain.ToolCall{ID: "t1", Action: domain.CallRun, New: "make"},
		},
		domain.DescribeAgent{Pane: 7, Text: "Fixing the login"},
		domain.ListWindows{}, domain.FindConversation{Conversation: domain.Conversation{Kind: "codex", ID: "c1"}},
		domain.ListSessions{},
		domain.CreateWindow{Split: true, ID: 2, Side: domain.Down, Dir: "/src", Name: "reviewer", Background: true, Minimized: true, Leader: 3, Page: domain.ToPage{New: true, Of: 4, Delta: 1}, Program: domain.Program{Args: []string{"/bin/claude", "-p"}, Env: []string{"A=1"}}},
		domain.SendKeys{Window: 2, Keys: []domain.Key{{Code: 'c', Mod: domain.ModCtrl}, {Code: 'x', Text: "x"}}},
		domain.RunCommand{Window: 3, Line: "make test"},
		domain.PromptAgent{Pane: 7, Text: "fix it", First: true, Follow: true, Ask: true, Asker: 3},
		domain.FollowSteps{},
		domain.Watch{},
		domain.AnswerAgent{Pane: 7, Question: "q1", Answers: []domain.Answer{{Picks: []int{1, 3}}, {Text: "other"}}},
		domain.AnswerPassed{ID: "a1", How: domain.AnswerLate, Why: "not today"},
		domain.FocusAgent{},
		domain.ShowWindow{Session: 2, Window: 3},
		domain.TerminalFocus{Focused: true},
		domain.PastAgents{},
		domain.GiveTask{Pane: 7, Name: "button", Prompt: "add it", After: []string{"api", "docs"}, From: 3},
		domain.ApplyJob{
			Spec: domain.JobSpec{Name: "csv-export", Goal: "Export", Leader: []string{"claude"}, Check: "make test", Tasks: []domain.TaskSpec{
				{Name: "api", Agent: []string{"codex"}, Prompt: "build it", After: []string{"db"}, Retry: domain.Retry{Set: true}, Worktree: "csv"},
			}},
			From: 3, Lead: true, Session: 2, DryRun: true, Dir: "/src", Env: []string{"A=b"},
			Leader:    domain.AgentStart{Args: []string{"/bin/claude"}, Dir: "/src"},
			Agents:    map[string]domain.AgentStart{"api": {Args: []string{"/bin/codex"}, Dir: "/src-worktrees/csv"}},
			Reviewers: map[string]domain.AgentStart{"api": {Args: []string{"/bin/claude"}}},
		},
		domain.PlantTree{Dir: "/src", Branch: "csv", Sandbox: domain.SandboxOn, Agent: true, Unmake: true, Made: "/src-worktrees/csv", NewBranch: true},
		domain.EndTask{From: 7, Name: "api", State: domain.TaskStuck, Report: "which port?"},
		domain.ReviewTask{From: 9, Verdict: domain.Verdict{Problem: "it loses the last row", Command: "go test ./api"}},
		domain.ShowTask{Name: "api", Wait: true, From: 3},
		domain.DropTask{Name: "api", From: 3},
		domain.ListJobs{},
		domain.ShowJob{Name: "csv-export", Wait: true, From: 3},
		domain.DropJob{Name: "csv-export", From: 3},
		domain.PauseJob{Name: "csv-export", From: 3},
		domain.ResumeJob{Name: "csv-export", From: 3},
	}
	if len(samples) != len(commands) {
		t.Fatalf("%d samples for %d registered commands", len(samples), len(commands))
	}
	for _, cmd := range samples {
		got := roundTrip(t, Apply{Command: cmd})
		if !reflect.DeepEqual(got, Apply{Command: cmd}) {
			t.Errorf("sent %#v, got %#v", cmd, got)
		}
	}
}

func TestEveryEventCrosses(t *testing.T) {
	agent := domain.Agent{
		Kind: "claude", State: domain.AgentIdle, Message: heard.Outside(""),
		Since: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Unseen: true,
		Branch: heard.Outside("main"), Dir: heard.Outside("notes"), Path: heard.Outside("/src/notes"), About: heard.Outside("Fixing the login"),
		Subagents: []domain.Subagent{{
			ID: "a1", Kind: "Explore", Description: heard.Outside("Look"), State: domain.AgentBlocked, Message: heard.Outside("May I?"),
			Since: time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC),
		}},
		Question: heard.Outside(&domain.Question{ID: "q1", Kind: domain.QuestionChoice, Items: []domain.QuestionItem{{
			Header: "Library", Text: "Which one?", Multi: true, FreeText: true,
			Options: []domain.QuestionOption{{Label: "A", Description: "The first"}},
		}}}),
	}
	snap := domain.Snapshot{
		Session: 1,
		Name:    "main",
		Area:    domain.Rect{W: 80, H: 23},
		Windows: []domain.WindowView{{
			ID: 1, Pane: 7, Title: "zsh", Name: "build", Page: 2, Busy: true, Bell: true,
			Frame:   domain.Rect{W: 40, H: 23},
			Content: domain.Rect{X: 1, Y: 1, W: 38, H: 21},
			Focused: true, Maximized: true, Minimized: true, Pinned: true,
			Restore: domain.Rect{X: 2, Y: 2, W: 20, H: 10},
			Agent:   agent,
		}},
		Focused: 1,
		Page:    2,
	}
	samples := []domain.Event{
		domain.LayoutChanged{Snapshot: snap},
		domain.SessionsChanged{Sessions: []domain.SessionInfo{{ID: 1, Name: "main", Windows: 2, Clients: 1}}, Current: 1},
		domain.ClipboardSet{Text: "copied"},
		domain.CommandFailed{Command: domain.FocusWindow{ID: 9}},
		domain.Detached{},
		domain.JobsChanged{Jobs: []domain.Job{{ID: 2, Name: "csv-export", Goal: "Export any report", Leader: domain.Party{Pane: 3, Name: heard.Outside("export")}, Tasks: []domain.Task{
			{ID: 3, Name: "api", Job: 2, Prompt: "add it", Agent: domain.Party{Pane: 7, Name: heard.Outside("server")}, State: domain.TaskStuck, Report: heard.Outside("which port?")},
		}}}},
		domain.AgentsChanged{Agents: []domain.WindowInfo{{Session: 1, SessionName: "main", Window: 1, Pane: 7, Label: heard.Outside("build"), Agent: agent, Leader: 2}}},
		domain.AgentNeedsYou{Agent: domain.WindowInfo{Session: 1, SessionName: "main", Window: 1, Pane: 7, Label: heard.Outside("build"), Agent: agent}},
		domain.AgentStep{
			What: domain.StepAsked, At: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), SessionName: "main", Window: 1, Pane: 7,
			Kind: "claude", Agent: "agent-2", Parent: "agent-1", Subagent: "a1", Turn: "1.2", Call: "t1", Request: "r1", Tool: "Bash",
			Asks: "permission", How: "unknown", Text: "May I?",
		},
		domain.PromptFollowed{Pane: 7, Started: true, Over: true, Agent: agent, Said: heard.Outside("Two\nlines."), Unsure: true},
		domain.CameBack{},
		domain.PassAnswer{ID: "a1", Conversation: "c1", Child: "k1", Request: "r1", Answers: []domain.Answer{{Picks: []int{2}}, {Text: "other"}}},
	}
	if len(samples) != len(events) {
		t.Fatalf("%d samples for %d registered events", len(samples), len(events))
	}
	for _, ev := range samples {
		got := roundTrip(t, Event{Event: ev})
		if !reflect.DeepEqual(got, Event{Event: ev}) {
			t.Errorf("sent %#v, got %#v", ev, got)
		}
	}
}

func TestErrorsCrossAsText(t *testing.T) {
	got := roundTrip(t, Event{Event: domain.CommandFailed{
		Command: domain.FocusWindow{ID: 9},
		Err:     domain.ErrUnknownWindow,
	}})
	failed := got.(Event).Event.(domain.CommandFailed)
	if failed.Err == nil || failed.Err.Error() != domain.ErrUnknownWindow.Error() {
		t.Fatalf("error = %v, want %v", failed.Err, domain.ErrUnknownWindow)
	}

	got = roundTrip(t, Event{Event: domain.Detached{Err: errors.New("shell would not start")}})
	if err := got.(Event).Event.(domain.Detached).Err; err == nil || err.Error() != "shell would not start" {
		t.Fatalf("detached error = %v", err)
	}
}

// The far side tells what went wrong by errors.Is, as the near side does,
// however the error was wrapped on its way and whatever its words become.
func TestAnErrorTheDomainNamesIsStillItAcrossTheConnection(t *testing.T) {
	sent := fmt.Errorf("work:2: %w, so nothing was typed", domain.ErrAgentBlocked)
	got := roundTrip(t, CommandReply{ID: 1, Result: domain.Result{Err: sent}}).(CommandReply).Result.Err
	if got == nil || got.Error() != sent.Error() {
		t.Fatalf("error = %v, want %v", got, sent)
	}
	if !errors.Is(got, domain.ErrAgentBlocked) {
		t.Errorf("%q is no longer ErrAgentBlocked on the other side", got)
	}
	if errors.Is(got, domain.ErrAgentQuiet) {
		t.Errorf("%q was taken for ErrAgentQuiet", got)
	}

	// Sent on again, as from one machine by way of another, it still is.
	again := roundTrip(t, Event{Event: domain.CommandFailed{Err: got}}).(Event).Event.(domain.CommandFailed).Err
	if !errors.Is(again, domain.ErrAgentBlocked) {
		t.Errorf("%q is no longer ErrAgentBlocked after a second connection", again)
	}

	// One that only reads the same is not it.
	other := roundTrip(t, Event{Event: domain.Detached{Err: errors.New(domain.ErrAgentBlocked.Error())}}).(Event).Event.(domain.Detached).Err
	if errors.Is(other, domain.ErrAgentBlocked) {
		t.Errorf("an error with the same words was taken for ErrAgentBlocked")
	}
}

func TestEveryObservationCrosses(t *testing.T) {
	d := observed.Details{Call: "t1", Kind: "Explore", About: "Look", Background: true}
	samples := []observed.Claim{
		observed.Began{Kind: "Explore", Call: "t1"},
		observed.Ended{Reason: agent.Crashed},
		observed.PromptTaken{},
		observed.Prompted{Text: "Fix the login"},
		observed.TurnEnded{How: agent.Failed, Why: "overloaded", Kind: agent.Limited, Resets: time.Date(2026, 1, 31, 9, 30, 0, 0, time.UTC)},
		observed.ToolBegan{Call: "t1", Tool: "Bash", Mark: "m"},
		observed.ToolEnded{Call: "t1"},
		observed.Asked{Request: "r1", Kind: agent.Permission, Text: "May I?", Call: "t1", Mark: "m"},
		observed.StillWaits{Kind: agent.Input, Text: "Which?"},
		observed.Settled{Request: "r1", Withdrawn: true},
		observed.ChildAnnounced{Details: d},
		observed.ChildDescribed{Child: "c1", Details: d},
		observed.ChildrenLeft{Running: []string{"c1"}},
		observed.NobodyWaits{},
		observed.NowIs{Status: agent.StatusNeedsInput, Text: "Which one?"},
	}
	if len(samples) != len(claims) {
		t.Fatalf("%d samples for %d registered claims", len(samples), len(claims))
	}
	var all []observed.Observation
	for _, c := range samples {
		all = append(all, observed.Observation{
			Who: observed.Origin{
				Process: observed.Process{PID: 10, Started: 7}, Shared: true, Outer: []observed.Process{{PID: 1, Started: 2}},
				Conversation: "c1", Child: "a1", Window: "7", Harness: "claude",
			},
			At: time.Unix(0, 1700000000123456789), Turn: "p1", What: c,
		})
	}
	sent := CommandRequest{ID: 1, Command: domain.ObserveAgent{Observations: all}}
	if got := roundTrip(t, sent); !reflect.DeepEqual(got, sent) {
		t.Errorf("sent %#v\ngot %#v", sent, got)
	}
}

func TestCommandRequestsAndRepliesCross(t *testing.T) {
	req := CommandRequest{ID: 7, Command: domain.RenameSession{Name: "work"}}
	if got := roundTrip(t, req); !reflect.DeepEqual(got, req) {
		t.Fatalf("got %#v, want %#v", got, req)
	}

	got := roundTrip(t, CommandReply{ID: 7, Result: domain.Result{Err: domain.ErrSessionExists}})
	reply := got.(CommandReply)
	if reply.ID != 7 || reply.Result.Err == nil || reply.Result.Err.Error() != domain.ErrSessionExists.Error() {
		t.Fatalf("got %#v, want the error's text under ID 7", reply)
	}

	if got := roundTrip(t, CommandReply{ID: 8}).(CommandReply); got.Result.Err != nil {
		t.Fatalf("a success should cross as no error, got %v", got.Result.Err)
	}

	listed := CommandReply{ID: 9, Result: domain.Result{
		Windows:  []domain.WindowInfo{{Session: 1, SessionName: "main", Window: 2, Pane: 3, Label: heard.Outside("zsh")}},
		Sessions: []domain.SessionInfo{{ID: 1, Name: "main", Windows: 2, Clients: 1}},
	}}
	if got := roundTrip(t, listed); !reflect.DeepEqual(got, listed) {
		t.Fatalf("got %#v, want %#v", got, listed)
	}
}

func TestGridsAndStatesCross(t *testing.T) {
	grid := domain.Grid{
		Size: domain.Size{W: 3, H: 1},
		Cells: []domain.Cell{
			{Content: "a", Width: 1, Style: domain.Style{Fg: domain.BasicColor(1), Attrs: domain.AttrBold}},
			{Content: "界", Width: 2, Style: domain.Style{Bg: domain.RGBColor(1, 2, 3), Underline: domain.UnderlineCurly, UnderlineColor: domain.IndexedColor(99)}},
			{Width: 0},
		},
		Top:           7,
		Cursor:        domain.Point{X: 2},
		CursorVisible: true,
		Links:         []domain.Link{{URL: "https://example.com/a", ID: "x"}},
	}
	grid.Cells[0].Link = 1
	grid.Cells[1].Link = 1
	for _, m := range []Message{
		Hello{Version: Version, Build: "abc"},
		Welcome{Err: "different build", Release: "v1.2.3"},
		ScreenUpdate{Pane: 2, Seq: 9, State: domain.PaneState{Scrollback: 3, Dropped: 4}, Patch: Diff(domain.Grid{}, grid)},
		ScreenUpdate{Pane: 2, Gone: true},
		Seen{Pane: 2, Seq: 9},
		GridRequest{ID: 1, Pane: 2, Top: 3},
		GridReply{ID: 1, Pane: 2, Top: 3, Seq: 8, Grid: grid, State: domain.PaneState{Scrollback: 10, Dropped: 4, AltScreen: true, Mouse: domain.MouseReportDrags}, OK: true},
		StateRequest{ID: 2, Pane: 2},
		StateReply{ID: 2, State: domain.PaneState{Scrollback: 10, Dropped: 4, AltScreen: true, Mouse: domain.MouseReportDrags}, OK: true},
	} {
		if got := roundTrip(t, m); !reflect.DeepEqual(got, m) {
			t.Errorf("sent %#v, got %#v", m, got)
		}
	}
}

func TestConcurrentSendsArriveWhole(t *testing.T) {
	a, b := pipe(t)
	const senders, each = 4, 50
	var wg sync.WaitGroup
	for s := range senders {
		wg.Go(func() {
			for i := range each {
				if err := a.Send(GridRequest{ID: uint64(s*each + i)}); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	seen := make(map[uint64]bool)
	for range senders * each {
		m, err := b.Receive()
		if err != nil {
			t.Fatal(err)
		}
		seen[m.(GridRequest).ID] = true
	}
	wg.Wait()
	if len(seen) != senders*each {
		t.Fatalf("got %d distinct messages, want %d", len(seen), senders*each)
	}
}

func TestReceiveReportsEOFWhenClosed(t *testing.T) {
	a, b := pipe(t)
	_ = a.Close()
	if _, err := b.Receive(); !errors.Is(err, io.EOF) {
		t.Fatalf("err = %v, want EOF", err)
	}
}

// A window's number alone would mean another window once the client is shown
// another session.
func TestEveryCommandThatNamesAWindowNamesItsSession(t *testing.T) {
	// A script's are inside a Scripted, which names the session, and
	// ShowWindow goes to the one it names.
	elsewhere := []string{"CreateWindow", "SendKeys", "RunCommand", "ShowWindow"}
	for _, cmd := range commands {
		v := reflect.New(reflect.TypeOf(cmd)).Elem()
		names := false
		for i := range v.NumField() {
			if f := v.Field(i); f.Type() == reflect.TypeFor[domain.WindowID]() {
				f.SetInt(3)
				names = true
			}
		}
		name := v.Type().Name()
		if !names || slices.Contains(elsewhere, name) {
			continue
		}
		session := v.FieldByName("Session")
		if !session.IsValid() {
			t.Errorf("%s has no Session", name)
			continue
		}
		if in, id, _ := domain.WindowOf(domain.ForWindow(reflect.Zero(v.Type()).Interface().(domain.Command), 7, 3)); in != 7 || id != 3 {
			t.Errorf("ForWindow leaves %s for session %d, window %d", name, in, id)
		}
		session.SetInt(7)
		if in, id, ok := domain.WindowOf(v.Interface().(domain.Command)); !ok || in != 7 || id != 3 {
			t.Errorf("WindowOf(%s) = session %d, window %d, %v", name, in, id, ok)
		}
	}
}

// An unregistered command or event type would fail to send at run time.
func TestEveryDomainTypeIsRegistered(t *testing.T) {
	implementers := map[string][]string{}
	pkgs := map[string]*ast.Package{}
	for _, dir := range []string{"../domain", "../observed"} {
		found, err := parser.ParseDir(token.NewFileSet(), dir, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		maps.Copy(pkgs, found)
	}
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			for _, d := range f.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok || fn.Recv == nil {
					continue
				}
				if ident, ok := fn.Recv.List[0].Type.(*ast.Ident); ok {
					implementers[fn.Name.Name] = append(implementers[fn.Name.Name], ident.Name)
				}
			}
		}
	}
	check := func(method string, registered []string) {
		want := implementers[method]
		slices.Sort(want)
		slices.Sort(registered)
		if !slices.Equal(want, registered) {
			t.Errorf("types with %s(): %v\nregistered: %v", method, want, registered)
		}
	}
	check("command", typeNames(commands))
	check("event", typeNames(events))
	check("Begins", typeNames(claims))
}

func typeNames[T any](values []T) []string {
	var names []string
	for _, v := range values {
		names = append(names, reflect.TypeOf(v).Name())
	}
	return names
}

func TestGridRepliesSurviveEdgeCases(t *testing.T) {
	for _, g := range []domain.Grid{
		{},
		{Size: domain.Size{W: 2, H: 2}, Cells: []domain.Cell{
			{Content: " ", Width: 1},
			{Content: "", Width: 1},
			{Content: "👍", Width: 2, Style: domain.Style{Fg: domain.RGBColor(255, 255, 255)}},
			{Content: "", Width: 0, Style: domain.Style{Fg: domain.RGBColor(255, 255, 255)}},
		}, Cursor: domain.Point{X: -1, Y: 5}},
		// Links that start, change and stop between cells, the first on the
		// very first cell.
		{Size: domain.Size{W: 4, H: 1}, Cells: []domain.Cell{
			{Content: "a", Width: 1, Link: 1},
			{Content: "b", Width: 1, Link: 2},
			{Content: "c", Width: 1},
			{Content: "d", Width: 1, Link: 2},
		}, Links: []domain.Link{{URL: "https://a.example"}, {URL: "file:///b", ID: "é"}}},
	} {
		m := GridReply{ID: 1 << 40, Grid: g, OK: true}
		if got := roundTrip(t, m); !reflect.DeepEqual(got, m) {
			t.Errorf("sent %#v, got %#v", m, got)
		}
	}
}

func TestGridRepliesRejectCorruptData(t *testing.T) {
	good, err := GridReply{Grid: domain.Grid{Size: domain.Size{W: 1, H: 1}, Cells: []domain.Cell{{Content: "x", Width: 1}}}}.GobEncode()
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{
		good[:len(good)-1],
		append(good, 0),
		{0, 0, 0, 0xfe, 0xff, 0xff, 0xff, 0x0f, 2, 0, 0},                                      // huge width
		{0, 0, 0, 2, 2, 0, 0, 0xff, 0xff, 0xff, 0xff, 0x0f},                                   // huge link count
		{0, 0, 0, 2, 2, 0, 0, 0, cellBlank | cellStyle | cellLink, 0, 0, 0, 0, 0, 0, 0, 0, 1}, // link 1 of none
	} {
		var r GridReply
		if err := r.GobDecode(data); err == nil {
			t.Errorf("decoded %v without error", data)
		}
	}
	if _, err := (GridReply{Grid: domain.Grid{Size: domain.Size{W: 2, H: 2}}}).GobEncode(); err == nil {
		t.Error("encoded a grid whose cells do not match its size")
	}
}
