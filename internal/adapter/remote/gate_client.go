package remote

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/queue"
)

// GateClient stands in for Client inside a sandbox, where only a window's gate can be reached.
// It puts commands in the words of the gate, and refuses those that there are none for.
type GateClient struct {
	conn net.Conn
	// in and events are as in Client.
	in      *queue.Coalescing[domain.Event, domain.Whole]
	events  chan domain.Event
	changed chan struct{}
	quit    chan struct{}
	done    chan struct{}
	once    sync.Once

	writing sync.Mutex
	mu      sync.Mutex
	nextID  uint64
	// waiting gets every reply to a request, also after the first.
	waiting map[uint64]func(gate.Reply)
	watches bool
	// sessions numbers those heard of, as the gate only names them.
	sessions map[string]domain.SessionID
	screens  map[domain.PaneID]*gateScreen
	// unread has why a window could not be read, unless it has closed.
	unread map[domain.PaneID]error
}

type gateScreen struct {
	state domain.PaneState
	seq   uint64
	// watched is set while a request waits for the screen to change.
	watched bool
}

// OwnWindow is the window whose gate it is, for those that do not know its number. So is any
// pane below 0.
const OwnWindow domain.PaneID = -1

// ErrSandbox refuses what nobody in a sandbox can have floe do.
var ErrSandbox = errors.New("a sandbox does not allow that: from inside one, floe acts only on the sandbox's own windows and agents. Run it outside")

// NewGateClient speaks to the gate at the other end of conn.
func NewGateClient(conn net.Conn) *GateClient {
	c := &GateClient{
		conn: conn, in: queue.NewCoalescing(domain.Supersedes),
		events: make(chan domain.Event), changed: make(chan struct{}, 1), quit: make(chan struct{}), done: make(chan struct{}),
		waiting: make(map[uint64]func(gate.Reply)), sessions: make(map[string]domain.SessionID), screens: make(map[domain.PaneID]*gateScreen),
		unread: make(map[domain.PaneID]error),
	}
	go c.read()
	go c.pump()
	return c
}

// From tells the server which window of its sandbox this runs in, as the window's environment
// has it. The server counts that only among the windows of that sandbox, and a server that
// does not know of it yet refuses it, which changes nothing.
func (c *GateClient) From(window int) {
	if window <= 0 {
		return
	}
	forgets := make(chan func(), 1)
	var once sync.Once
	forget, err := c.send(gate.FromWindow{Window: window}, func(gate.Reply) {
		once.Do(func() { go func() { (<-forgets)() }() })
	})
	if err == nil {
		forgets <- forget
	}
}

// Close ends the connection, and with it all that waits.
func (c *GateClient) Close() {
	c.once.Do(func() { close(c.quit) })
	_ = c.conn.Close()
	<-c.done
}

// Events is as of Client.
func (c *GateClient) Events() <-chan domain.Event { return c.events }

// Changed is as of Client.
func (c *GateClient) Changed() <-chan struct{} { return c.changed }

func (c *GateClient) read() {
	lines := gate.Lines(c.conn, gate.MaxReply)
	for lines.Scan() {
		id, r, err := gate.DecodeReply(lines.Bytes())
		if err != nil {
			break
		}
		c.mu.Lock()
		hears := c.waiting[id]
		c.mu.Unlock()
		if hears != nil {
			hears(r)
		}
	}
	_ = c.conn.Close()
	close(c.done)
	c.in.Push(domain.Detached{Err: ErrLostServer})
}

func (c *GateClient) pump() {
	defer close(c.events)
	for {
		select {
		case <-c.in.Ready():
		case <-c.quit:
			return
		}
		for ev, ok := c.in.Pop(); ok; ev, ok = c.in.Pop() {
			select {
			case c.events <- ev:
			case <-c.quit:
				return
			}
			if _, over := ev.(domain.Detached); over {
				return
			}
		}
	}
}

// send makes a request, and has hears get every reply to it until forget.
func (c *GateClient) send(r gate.Request, hears func(gate.Reply)) (forget func(), err error) {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	c.waiting[id] = hears
	c.mu.Unlock()
	forget = func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		delete(c.waiting, id)
	}
	line, err := gate.EncodeRequest(id, r)
	if o, ok := r.(gate.Observe); ok && err != nil {
		// What happened matters more than all that was said.
		line, err = gate.EncodeRequest(id, shorter(o))
	}
	if err != nil {
		forget()
		return nil, err
	}
	c.writing.Lock()
	defer c.writing.Unlock()
	if _, err := c.conn.Write(line); err != nil {
		forget()
		return nil, ErrLostServer
	}
	return forget, nil
}

// ask returns the first reply, and has more get those that come later if it is not nil.
func (c *GateClient) ask(r gate.Request, more func(gate.Reply)) (gate.Reply, error) {
	first := make(chan gate.Reply, 1)
	var once sync.Once
	forget, err := c.send(r, func(r gate.Reply) {
		later := true
		once.Do(func() { first <- r; later = false })
		if later && more != nil {
			more(r)
		}
	})
	if err != nil {
		return nil, err
	}
	if more == nil {
		defer forget()
	}
	var got gate.Reply
	select {
	case got = <-first:
	case <-c.done:
		select {
		case got = <-first: // the last thing it said
		default:
			return nil, ErrLostServer
		}
	}
	if no, refused := got.(gate.Refused); refused {
		return nil, unrefused(no)
	}
	return got, nil
}

// refusedError says what the server does, and is what it would be outside a sandbox.
type refusedError struct {
	gate.Refused
	is error
}

func (e refusedError) Unwrap() []error {
	if e.is == nil {
		return []error{e.Refused}
	}
	return []error{e.Refused, e.is}
}

func unrefused(r gate.Refused) error {
	is := map[gate.Code]error{
		gate.OnlyUser: domain.ErrOnlyUser, gate.Blocked: domain.ErrAgentBlocked, gate.Quiet: domain.ErrAgentQuiet, gate.Busy: domain.ErrLineBefore,
	}[r.Code]
	return refusedError{Refused: r, is: is}
}

// Request puts a command to the gate, and returns a channel for its result.
func (c *GateClient) Request(cmd domain.Command) <-chan domain.Result {
	out := make(chan domain.Result, 1)
	go func() {
		r, err := c.carryOut(cmd)
		if err != nil {
			r = domain.Result{Err: err}
		}
		out <- r
	}()
	return out
}

func (c *GateClient) carryOut(cmd domain.Command) (domain.Result, error) {
	simply := func(r gate.Request) (domain.Result, error) {
		_, err := c.ask(r, nil)
		return domain.Result{}, err
	}
	switch cmd := cmd.(type) {
	case domain.ListWindows:
		return c.listWindows()
	case domain.Watch:
		return c.watch()
	case domain.ObserveAgent:
		return c.observe(cmd)
	case domain.AnswerPassed:
		return simply(gate.Answered{Answer: cmd.ID, How: answeredHow[cmd.How], Why: cmd.Why})
	case domain.DescribeAgent:
		return simply(gate.Describe{Text: cmd.Text})
	case domain.Scripted:
		return c.scripted(cmd)
	case domain.PromptAgent:
		return c.prompt(cmd)
	case domain.AnswerAgent:
		return simply(gate.AnswerAgent{Window: windowID(cmd.Pane), Question: cmd.Question, Answers: toGateAnswers(cmd.Answers)})
	case domain.GiveTask:
		return c.task(gate.GiveTask{Window: windowID(cmd.Pane), Name: cmd.Name, Prompt: cmd.Prompt, After: cmd.After})
	case domain.EndTask:
		return c.task(gate.EndTask{Task: cmd.Name, Report: cmd.Report, Stuck: cmd.State == domain.TaskStuck})
	case domain.ShowTask:
		return c.task(gate.ShowTask{Task: cmd.Name, Wait: cmd.Wait})
	case domain.ReviewTask:
		if cmd.Verdict.Pass {
			return c.task(gate.PassTask{})
		}
		return c.task(gate.FailTask{Problem: cmd.Verdict.Problem, Command: cmd.Verdict.Command, Paths: cmd.Verdict.Paths})
	case domain.ShowJob:
		return c.job(gate.ShowJob{Job: cmd.Name, Wait: cmd.Wait})
	case domain.PauseJob:
		return simply(gate.PauseJob{Job: cmd.Name})
	case domain.ResumeJob:
		return simply(gate.ResumeJob{Job: cmd.Name})
	}
	return domain.Result{}, ErrSandbox
}

func windowID(pane domain.PaneID) int { return max(int(pane), 0) }

func (c *GateClient) listWindows() (domain.Result, error) {
	r, err := c.ask(gate.ListWindows{}, nil)
	if err != nil {
		return domain.Result{}, err
	}
	list, ok := r.(gate.WindowList)
	if !ok {
		return domain.Result{}, unexpected(r)
	}
	out := domain.Result{}
	for _, w := range list.Windows {
		info := c.windowOf(w)
		out.Windows = append(out.Windows, info)
		if w.Yours {
			out.Session = info.Session
		}
	}
	return out, nil
}

func unexpected(r gate.Reply) error {
	return fmt.Errorf("the floe server replied with an unexpected %T", r)
}

// Own returns the window whose gate it is.
func (c *GateClient) Own() (domain.PaneID, error) {
	r, err := c.ask(gate.ListWindows{}, nil)
	if err != nil {
		return 0, err
	}
	if list, ok := r.(gate.WindowList); ok {
		for _, w := range list.Windows {
			if w.Yours {
				return domain.PaneID(w.ID), nil
			}
		}
	}
	return 0, errors.New("the floe server did not say which window this is")
}

// watch tells of windows and agents whenever they change, beginning with those there are.
func (c *GateClient) watch() (domain.Result, error) {
	c.mu.Lock()
	watches := c.watches
	c.watches = true
	c.mu.Unlock()
	if watches {
		return domain.Result{}, nil
	}
	r, err := c.ask(gate.ListWindows{}, nil)
	if err != nil {
		return domain.Result{}, err
	}
	go func() {
		for {
			list, ok := r.(gate.WindowList)
			if !ok {
				return
			}
			agents := domain.AgentsChanged{}
			counts := map[domain.SessionID]int{}
			all := domain.SessionsChanged{}
			for _, w := range list.Windows {
				info := c.windowOf(w)
				if info.Agent.Active() {
					agents.Agents = append(agents.Agents, info)
				}
				if counts[info.Session]++; counts[info.Session] == 1 {
					all.Sessions = append(all.Sessions, domain.SessionInfo{ID: info.Session, Name: info.SessionName})
				}
			}
			for i := range all.Sessions {
				all.Sessions[i].Windows = counts[all.Sessions[i].ID]
			}
			c.in.Push(all)
			c.in.Push(agents)
			if r, err = c.ask(gate.ListWindows{Since: list.Seq}, nil); err != nil {
				return // the events say so too, if the server is lost
			}
		}
	}()
	return domain.Result{}, nil
}

func (c *GateClient) observe(cmd domain.ObserveAgent) (domain.Result, error) {
	if cmd.Pane == 0 {
		return domain.Result{}, errors.New("from inside a sandbox floe cannot tell of an agent whose process several windows share")
	}
	if cmd.Pane > 0 {
		if own, err := c.Own(); err != nil || own != cmd.Pane {
			return domain.Result{}, cmp.Or(err, errors.New("from inside a sandbox floe can tell only of the agent in this window"))
		}
	}
	if r, ok := reportOf(cmd); ok {
		_, err := c.ask(r, nil)
		return domain.Result{}, err
	}
	o := observeOf(cmd)
	if o.Question == nil {
		r, err := c.ask(o, nil)
		noted, _ := r.(gate.Noted)
		return domain.Result{RunByAnother: noted.ByAnother}, err
	}
	r, err := c.ask(o, func(r gate.Reply) {
		if p, ok := r.(gate.PassAnswer); ok {
			c.in.Push(domain.PassAnswer{ID: p.Answer, Conversation: p.Conversation, Child: p.Child, Request: p.Request, Answers: fromGateAnswers(p.Answers)})
		}
	})
	noted, _ := r.(gate.Noted)
	return domain.Result{RunByAnother: noted.ByAnother}, err
}

func (c *GateClient) scripted(s domain.Scripted) (domain.Result, error) {
	window := windowID(s.Pane)
	var r gate.Request
	switch cmd := s.Command.(type) {
	case domain.RenameWindow:
		r = gate.RenameWindow{Window: window, Name: cmd.Name}
	case domain.CloseWindow:
		r = gate.CloseWindow{Window: window}
	case domain.RunCommand:
		r = gate.RunCommand{Window: window, Command: cmd.Line}
	case domain.SendKeys:
		for _, some := range inRequests(cmd.Keys) {
			if _, err := c.ask(gate.SendKeys{Window: window, Keys: toGateKeys(some)}, nil); err != nil {
				return domain.Result{}, err
			}
		}
		return domain.Result{}, nil
	case domain.CreateWindow:
		open := gate.OpenWindow{Dir: cmd.Dir, Name: cmd.Name, Command: cmd.Program.Args, NewPage: cmd.Page.New, Helper: cmd.Leader != 0}
		if cmd.Split {
			open.Window, open.Split = window, gate.SplitRight
			if cmd.Side == domain.Down {
				open.Split = gate.SplitDown
			}
		}
		reply, err := c.ask(open, nil)
		if err != nil {
			return domain.Result{}, err
		}
		opened, ok := reply.(gate.Opened)
		if !ok {
			return domain.Result{}, unexpected(reply)
		}
		return domain.Result{Windows: []domain.WindowInfo{c.windowOf(opened.Window)}}, nil
	default:
		return domain.Result{}, ErrSandbox
	}
	_, err := c.ask(r, nil)
	return domain.Result{}, err
}

func (c *GateClient) prompt(cmd domain.PromptAgent) (domain.Result, error) {
	var r gate.Request = gate.PromptAgent{Window: windowID(cmd.Pane), Text: cmd.Text, Follow: cmd.Follow, First: cmd.First}
	if cmd.Ask {
		r = gate.AskAgent{Window: windowID(cmd.Pane), Question: cmd.Text}
	}
	follow := func(r gate.Reply) {
		if f, ok := r.(gate.Followed); ok {
			c.in.Push(domain.PromptFollowed{Pane: cmd.Pane, Started: f.Started, Over: f.Over, Agent: fromGateAgent(f.Agent), Said: heard.Outside(f.Said), Unsure: f.Unsure})
		}
	}
	if !cmd.Follow && !cmd.Ask {
		follow = nil
	}
	reply, err := c.ask(r, follow)
	typed, _ := reply.(gate.Typed)
	return domain.Result{PromptKept: typed.Kept, PromptFollowed: typed.Followed}, err
}

func (c *GateClient) task(r gate.Request) (domain.Result, error) {
	reply, err := c.ask(r, nil)
	if err != nil {
		return domain.Result{}, err
	}
	return c.taskOf(reply)
}

func (c *GateClient) taskOf(reply gate.Reply) (domain.Result, error) {
	switch t := reply.(type) {
	case gate.LeaderAsked:
		return domain.Result{Asked: t.Text}, nil
	case gate.TaskReply:
		state, err := domain.ParseTaskState(t.Task.State)
		if err != nil {
			return domain.Result{}, err
		}
		return domain.Result{Task: &domain.Task{Name: t.Task.Name, State: state, Report: heard.Outside(t.Task.Report), Agent: domain.Party{Name: heard.Outside(t.Task.Agent)}}}, nil
	}
	return domain.Result{}, unexpected(reply)
}

// maxGateLines is how many lines to ask for at once.
const maxGateLines = 1000

// Grid is as of Client, but each line is in one cell, as a gate tells only the text.
func (c *GateClient) Grid(pane domain.PaneID, top int) (domain.Grid, bool) {
	ask := gate.ReadWindow{Window: windowID(pane)}
	if top != domain.Live {
		from := max(top, 0)
		ask.From, ask.Lines = &from, maxGateLines
	}
	r, err := c.ask(ask, nil)
	got, ok := r.(gate.Screen)
	if err != nil || !ok {
		var no gate.Refused
		if errors.As(err, &no) && (no.Code == gate.Gone || no.Code == gate.None) {
			err = nil
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		c.unread[pane] = err
		return domain.Grid{}, false
	}
	g := domain.Grid{Size: domain.Size{W: 1, H: len(got.Lines)}, Top: got.From}
	for _, line := range got.Lines {
		g.Cells = append(g.Cells, domain.Cell{Content: line, Width: 1})
	}
	if top == domain.Live {
		c.follow(pane, got)
	}
	return g, true
}

// follow has Changed signal once a window shows something else than it did.
func (c *GateClient) follow(pane domain.PaneID, got gate.Screen) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.screens[pane]
	if s == nil {
		s = &gateScreen{}
		c.screens[pane] = s
	}
	s.seq = got.Seq
	s.state = domain.PaneState{Dropped: got.Oldest, Scrollback: max(got.Top-got.Oldest, 0)}
	if s.watched {
		return
	}
	s.watched = true
	go func() {
		// It also ends if the window does, which whoever looks again finds out.
		_, _ = c.ask(gate.ReadWindow{Window: windowID(pane), Since: got.Seq}, nil)
		c.mu.Lock()
		s.watched = false
		c.mu.Unlock()
		select {
		case c.changed <- struct{}{}:
		default:
		}
	}()
}

// Unread says why Grid last had nothing of a window, or nil if that has closed.
func (c *GateClient) Unread(pane domain.PaneID) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.unread[pane]
}

// State is as of Client.
func (c *GateClient) State(pane domain.PaneID) (domain.PaneState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s, ok := c.screens[pane]
	if !ok {
		return domain.PaneState{}, false
	}
	return s.state, true
}

func (c *GateClient) windowOf(w gate.Window) domain.WindowInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	id, known := c.sessions[w.Session]
	if !known {
		id = domain.SessionID(len(c.sessions) + 1)
		c.sessions[w.Session] = id
	}
	return domain.WindowInfo{
		Session: id, SessionName: w.Session, Window: domain.WindowID(w.Number), Page: domain.PageID(w.Page),
		Pane: domain.PaneID(w.ID), Label: heard.Outside(w.Name), Agent: fromGateAgent(w.Agent),
	}
}

// Said implements cli.GateServer: what floe prints of jobs and tasks, as the server says it.
func (c *GateClient) Said(what, name string, asJSON bool) (string, error) {
	form := gate.Plain
	if asJSON {
		form = gate.JSON
	}
	var r gate.Request
	switch what {
	case "jobs":
		r = gate.ListJobs{Form: form}
	case "tasks":
		r = gate.ListTasks{Form: form}
	case "job":
		r = gate.ShowJob{Job: name, Form: form}
	case "task":
		r = gate.ShowTask{Task: name, Form: form}
	case "proof":
		r = gate.JobProof{Job: name}
	default:
		return "", ErrSandbox
	}
	reply, err := c.ask(r, nil)
	if err != nil {
		return "", err
	}
	switch t := reply.(type) {
	case gate.Text:
		return t.Text, nil
	case gate.JobReply:
		return t.Text, nil
	case gate.TaskReply:
		return t.Text, nil
	}
	return "", unexpected(reply)
}

// Output implements cli.GateServer. The server sends what a check printed a part at a time.
func (c *GateClient) Output(job, criterion, task string, before bool, finding int) (what, text string, err error) {
	var all strings.Builder
	for from := 0; ; {
		reply, err := c.ask(gate.JobOutput{Job: job, Criterion: criterion, Before: before, Task: task, Finding: finding, From: from}, nil)
		if err != nil {
			return "", "", err
		}
		out, ok := reply.(gate.Output)
		if !ok {
			return "", "", unexpected(reply)
		}
		all.WriteString(out.Text)
		if what = out.What; out.Next <= from {
			return what, all.String(), nil
		}
		from = out.Next
	}
}

// Apply implements cli.GateServer: it asks what applying the job comes to, has programs
// look up what that names, and applies it.
func (c *GateClient) Apply(spec domain.JobSpec, dir string, lead bool, programs func(dir string, leader bool, agents, reviewers []string) (domain.ApplyJob, error)) (string, error) {
	ask := gate.ApplyJob{Job: toGateSpec(spec), Dir: dir, Lead: lead, Plan: true}
	reply, err := c.ask(ask, nil)
	if err != nil {
		return "", err
	}
	plan, ok := reply.(gate.Planned)
	if !ok {
		return "", unexpected(reply)
	}
	found, err := programs(plan.Dir, plan.Leader, plan.Agents, plan.Reviewers)
	if err != nil {
		return "", err
	}
	ask.Plan, ask.Programs.Leader = false, found.Leader.Args
	for _, name := range plan.Agents {
		ask.Programs.Agents = append(ask.Programs.Agents, gate.Program{Task: name, Command: found.Agents[name].Args})
	}
	for _, name := range plan.Reviewers {
		ask.Programs.Reviewers = append(ask.Programs.Reviewers, gate.Program{Task: name, Command: found.Reviewers[name].Args})
	}
	if reply, err = c.ask(ask, nil); err != nil {
		return "", err
	}
	applied, ok := reply.(gate.JobReply)
	if !ok {
		return "", unexpected(reply)
	}
	return applied.Text, nil
}

func toGateSpec(j domain.JobSpec) gate.JobSpec {
	out := gate.JobSpec{Name: j.Name, Goal: j.Goal, Leader: j.Leader, Check: j.Check, Frozen: j.Frozen, Decisions: j.Decisions}
	for _, c := range j.Criteria {
		before := map[domain.Before]string{domain.BeforeFails: "fails", domain.BeforePasses: "passes"}[c.Before]
		out.Criteria = append(out.Criteria, gate.Criterion{Name: c.Name, Says: c.Says, Check: c.Check, Before: before})
	}
	for _, t := range j.Tasks {
		spec := gate.TaskSpec{Name: t.Name, Agent: t.Agent, Prompt: t.Prompt, After: t.After, Check: t.Check, Worktree: t.Worktree, Touches: t.Touches, Review: t.Review}
		if t.Retry.Set {
			times := t.Retry.Times
			spec.Retry = &times
		}
		out.Tasks = append(out.Tasks, spec)
	}
	return out
}

// job asks for a job, which with wait answers once it is over. Of the job only what the
// gate tells is known here: its tasks, and how its check failed.
func (c *GateClient) job(r gate.ShowJob) (domain.Result, error) {
	reply, err := c.ask(r, nil)
	if err != nil {
		return domain.Result{}, err
	}
	j, ok := reply.(gate.JobReply)
	if !ok {
		return c.taskOf(reply)
	}
	out := domain.Job{Name: j.Job.Name, Why: j.Job.Paused}
	if j.Job.Paused != "" {
		out.State = domain.JobPaused
	}
	for _, t := range j.Job.Tasks {
		state, err := domain.ParseTaskState(t.State)
		if err != nil {
			return domain.Result{}, err
		}
		out.Tasks = append(out.Tasks, domain.Task{Name: t.Name, State: state, Report: heard.Outside(t.Report)})
	}
	if j.Job.Failure != "" {
		out.Criteria = []domain.Criterion{{CriterionSpec: domain.CriterionSpec{Check: "its check"}, State: domain.CheckFailed, Failure: domain.CheckFailure{How: j.Job.Failure}}}
	}
	return domain.Result{Jobs: []domain.Job{out}}, nil
}
