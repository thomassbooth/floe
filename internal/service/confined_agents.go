package service

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"hash/fnv"
	"strings"
	"sync"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
)

// confinedRest is how long a wait for news rests after some, so that one in a sandbox that
// asks for all of it costs no more than a few looks a second.
const confinedRest = 100 * time.Millisecond

// askedBefore has the request of the gate in which a question was told, by what its agent calls
// it, so that the answer replies to that.
type askedBefore struct {
	mu   sync.Mutex
	send map[askedKey]func(gate.Reply)
	on   bool
}

type askedKey struct{ conversation, child, request string }

// maxAskedBefore is far more than an agent asks at once.
const maxAskedBefore = 100

func (c *Confined) observe(r gate.Observe) Step {
	who := c.who(r.Agent)
	cmd := ObserveCommand(r, who)
	wait := onActor(c, func(s *Service) (gate.Reply, error) {
		now := s.agents.now()
		for i := range cmd.Observations {
			if at := &cmd.Observations[i].At; at.IsZero() {
				*at = now
			}
		}
		res, err := s.observeConfined(c, cmd)
		return gate.Noted{ByAnother: res.RunByAnother}, err
	})
	return func(ctx context.Context, send func(gate.Reply)) error {
		listens := r.Question != nil && c.passTo(r, send)
		noted, err := wait(ctx)
		if err = sendOne(ctx, send, noted, err); err != nil || !listens {
			return err
		}
		c.passAnswers(ctx)
		return nil
	}
}

// passTo has the answer to what r asks sent as a reply to r, and reports whether this is the
// first of the connection, which then has to passAnswers.
func (c *Confined) passTo(r gate.Observe, send func(gate.Reply)) bool {
	c.asked.mu.Lock()
	defer c.asked.mu.Unlock()
	if c.asked.send == nil || len(c.asked.send) >= maxAskedBefore {
		c.asked.send = make(map[askedKey]func(gate.Reply))
	}
	for _, e := range r.Events {
		if e.What == gate.Asked {
			c.asked.send[askedKey{e.Conversation, e.Child, e.Request}] = send
		}
	}
	first := !c.asked.on
	c.asked.on = true
	return first
}

// passAnswers sends what this connection is to pass on, until it ends.
func (c *Confined) passAnswers(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-c.client.Events():
			if !ok {
				return
			}
			p, ok := ev.(domain.PassAnswer)
			if !ok {
				continue
			}
			k := askedKey{p.Conversation, p.Child, p.Request}
			c.asked.mu.Lock()
			send := c.asked.send[k]
			c.asked.mu.Unlock()
			if send != nil {
				send(gate.PassAnswer{Answer: p.ID, Conversation: p.Conversation, Child: p.Child, Request: p.Request, Answers: toAnswers(p.Answers)})
			}
		}
	}
}

func (c *Confined) report(r gate.Report) Step {
	who := c.who(r.Agent)
	// Any of those above may be the agent, as it can run the command itself or by a script.
	if who.Process.Known() {
		who.Outer = append([]observed.Process{who.Process}, who.Outer...)
		who.Process = observed.Process{}
	}
	who.Harness = r.Agent
	return done(c, func(s *Service) error {
		said := observed.Observation{Who: who, At: s.agents.now(), What: reportClaim(r)}
		_, err := s.observeConfined(c, domain.ObserveAgent{Observations: []observed.Observation{said}})
		return err
	})
}

// observeConfined is observeAgent for what somebody in a sandbox says. That is about the
// window that they are in, whatever they say.
func (s *Service) observeConfined(c *Confined, cmd domain.ObserveAgent) (domain.Result, error) {
	cmd.Pane = c.pane
	// floe would look there for the git branch, which could be any folder of the user's.
	cmd.Dir = ""
	for i := range cmd.Observations {
		cmd.Observations[i].Who.Sandbox = paneWindow(s.confined.group(c.pane))
	}
	s.confined.speaks(c.pane)
	s.life.life.Trim(s.confined.windowsBeside(paneWindow(c.pane)), maxConfinedOver)
	var res domain.Result
	if s.agentWork("taking in what one in a sandbox said", func() { res = s.observeIn(c.client.id, cmd, false) }) {
		return res, errAgentsFailed
	}
	return res, res.Err
}

func (c *Confined) describe(r gate.Describe) Step {
	return done(c, func(s *Service) error {
		return s.describeAgent(domain.DescribeAgent{Pane: c.pane, Text: cutText(r.Text)}, s.confined.source(c.pane))
	})
}

func (c *Confined) answered(r gate.Answered) Step {
	return done(c, func(s *Service) error {
		how := map[string]domain.AnswerOutcome{"accepted": domain.AnswerAccepted, "refused": domain.AnswerRefused, "gone": domain.AnswerLate}[r.How]
		return s.replies.passed(c.client.id, domain.AnswerPassed{ID: r.Answer, How: how, Why: domain.CleanAgentText(cutText(r.Why), maxConfinedWhy)})
	})
}

// maxConfinedWhy is as much as shows of why an answer was refused.
const maxConfinedWhy = 300

func (c *Confined) listWindows(r gate.ListWindows) Step {
	list := func(s *Service) (gate.WindowList, error) {
		out := gate.WindowList{Windows: []gate.Window{}}
		for _, w := range s.confined.windows(c.pane) {
			out.Windows = append(out.Windows, GateWindow(s.withoutOthers(w), s.confined.of(c.pane), c.pane))
		}
		return out, nil
	}
	numbered := func(wait func(context.Context) (gate.WindowList, error)) func(context.Context) (gate.WindowList, error) {
		return func(ctx context.Context) (gate.WindowList, error) {
			out, err := wait(ctx)
			out.Seq = sequence(out.Windows)
			return out, err
		}
	}
	first := numbered(onActor(c, list))
	return func(ctx context.Context, send func(gate.Reply)) error {
		now, err := first(ctx)
		if err != nil || r.Since == 0 || now.Seq != r.Since {
			return sendOne(ctx, send, now, err)
		}
		news := make(chan struct{}, 1)
		if _, err := onActor(c, func(s *Service) (any, error) { s.confined.waiting[news] = true; return nil, nil })(ctx); err != nil {
			return sendOne(ctx, send, nil, err)
		}
		defer c.svc.inbox.Push(request{kind: requestConfined, client: c.client.id, do: func(bool) { delete(c.svc.confined.waiting, news) }})
		for {
			// Once more at first, for what changed before this was told of any.
			now, err = numbered(onActor(c, list))(ctx)
			if err != nil || now.Seq != r.Since {
				return sendOne(ctx, send, now, err)
			}
			select {
			case <-news:
			case <-ctx.Done():
				return ctx.Err()
			}
			if err := rest(ctx); err != nil {
				return err
			}
		}
	}
}

func rest(ctx context.Context) error {
	select {
	case <-time.After(confinedRest):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// sequence is another number, and not 0, for anything else that is shown.
func sequence(shown any) uint64 {
	h := fnv.New64a()
	// None of it can fail to encode.
	_ = json.NewEncoder(h).Encode(shown)
	// So that every reader of JSON can tell it from the next.
	return h.Sum64()>>11 + 1
}

func (c *Confined) readWindow(r gate.ReadWindow) Step {
	allowed := func() func(context.Context) (domain.PaneID, error) {
		return onActor(c, func(s *Service) (domain.PaneID, error) {
			w, err := s.confined.mine(c.pane, r.Window)
			return w.Pane, err
		})
	}
	first := allowed()
	return func(ctx context.Context, send func(gate.Reply)) error {
		pane, err := first(ctx)
		if err != nil {
			return sendOne(ctx, send, nil, err)
		}
		if r.From != nil {
			out, err := c.linesFrom(pane, *r.From, cmp.Or(r.Lines, defaultConfinedLines))
			return sendOne(ctx, send, out, err)
		}
		// One of its own, which hears of the changes of this window alone.
		looks := c.svc.Connect()
		defer looks.Close()
		for {
			g, state, ok := looks.View(pane, domain.Live)
			if !ok {
				return sendOne(ctx, send, nil, domain.ErrPaneGone)
			}
			out := gate.Screen{From: g.Top, Lines: trimmed(rowsOf(g)), Top: g.Top, Oldest: state.Dropped}
			if out.Seq = sequence(out); out.Seq != r.Since {
				return sendOne(ctx, send, out, nil)
			}
			select {
			case <-looks.Changed():
				looks.TakeChanged()
			case <-ctx.Done():
				return ctx.Err()
			}
			if err := rest(ctx); err != nil {
				return err
			}
			// It may have closed, or be out of a job that has ended.
			if _, err := allowed()(ctx); err != nil {
				return sendOne(ctx, send, nil, err)
			}
		}
	}
}

// defaultConfinedLines is how many lines a read from one on has unless it says.
const defaultConfinedLines = 200

// linesFrom reads a screenful at a time, as the host hands them out.
func (c *Confined) linesFrom(pane domain.PaneID, from, most int) (gate.Screen, error) {
	_, state, ok := c.svc.host.View(pane, domain.Live)
	if !ok {
		return gate.Screen{}, domain.ErrPaneGone
	}
	out := gate.Screen{From: max(from, state.Dropped), Lines: []string{}, Top: state.LiveTop(), Oldest: state.Dropped}
	for next := out.From; len(out.Lines) < most; {
		g, _, ok := c.svc.host.View(pane, next)
		if !ok {
			return gate.Screen{}, domain.ErrPaneGone
		}
		rows := rowsOf(g)
		skip := next - g.Top
		if skip < 0 || skip >= len(rows) {
			break
		}
		rows = rows[skip:min(len(rows), skip+most-len(out.Lines))]
		out.Lines = append(out.Lines, rows...)
		next += len(rows)
	}
	out.Seq = sequence(out)
	return out, nil
}

func rowsOf(g domain.Grid) []string {
	rows := make([]string, g.Size.H)
	for y := range rows {
		var b strings.Builder
		for x := range g.Size.W {
			switch cell := g.At(x, y); {
			case cell.Width == 0: // the second half of a wide character
			case cell.Content == "":
				b.WriteByte(' ')
			default:
				b.WriteString(cell.Content)
			}
		}
		rows[y] = strings.TrimRight(b.String(), " ")
	}
	return rows
}

func trimmed(rows []string) []string {
	for len(rows) > 0 && rows[len(rows)-1] == "" {
		rows = rows[:len(rows)-1]
	}
	return rows
}

func (c *Confined) promptAgent(r gate.PromptAgent) Step {
	return c.prompt(func(s *Service) (domain.PromptAgent, error) {
		w, err := s.confined.mine(c.pane, r.Window)
		if err == nil {
			err = s.roomForPrompt(w.Pane)
		}
		return domain.PromptAgent{Pane: w.Pane, Text: domain.CleanAnswer(r.Text), Follow: r.Follow, First: r.First}, err
	})
}

func (c *Confined) askAgent(r gate.AskAgent) Step {
	return c.prompt(func(s *Service) (domain.PromptAgent, error) {
		w, err := s.confined.inside(c.pane, r.Window)
		if err == nil {
			err = s.roomForPrompt(w.Pane)
		}
		if err != nil {
			return domain.PromptAgent{}, err
		}
		me, _ := s.server.WindowOfPane(c.pane)
		return domain.PromptAgent{Pane: w.Pane, Text: me.Asks(domain.CleanAnswer(r.Question)), Follow: true, Ask: true, Asker: c.pane}, nil
	})
}

// roomForPrompt says why no more can be asked of an agent in a sandbox, if so.
func (s *Service) roomForPrompt(pane domain.PaneID) error {
	if s.promptsOpen(pane) >= maxConfinedPrompts {
		return refusal(gate.TooMany, "the agents of this sandbox have yet to deal with %d prompts, which is as many as there can be: wait for some first", maxConfinedPrompts)
	}
	return nil
}

// prompt types into an agent and tells what becomes of it. It has a client of its own, as the
// service tells each client of one prompt, and takes a question to last as long as that.
func (c *Confined) prompt(to func(*Service) (domain.PromptAgent, error)) Step {
	typist := c.svc.Connect()
	typed := make(chan domain.Result, 1)
	begun := onActor(c, func(s *Service) (heard.Sandbox, error) {
		cmd, err := to(s)
		if err == nil {
			s.handle(request{kind: requestCommand, client: typist.id, cmd: cmd, reply: typed})
		}
		return s.confined.of(c.pane), err
	})
	return func(ctx context.Context, send func(gate.Reply)) error {
		defer typist.Close()
		in, err := begun(ctx)
		if err != nil {
			return sendOne(ctx, send, nil, err)
		}
		var res domain.Result
		select {
		case res = <-typed:
		case <-ctx.Done():
			return ctx.Err()
		}
		if res.Err != nil {
			return sendOne(ctx, send, nil, res.Err)
		}
		send(gate.Typed{Kept: res.PromptKept, Followed: res.PromptFollowed})
		for res.PromptFollowed {
			select {
			case ev, ok := <-typist.Events():
				if !ok {
					return nil
				}
				f, ok := ev.(domain.PromptFollowed)
				if !ok {
					continue
				}
				send(gate.Followed{Started: f.Started, Over: f.Over, Agent: gateAgent(f.Agent, in), Said: f.Said.Or(in, ""), Unsure: f.Unsure})
				if f.Over {
					return nil
				}
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	}
}

func (c *Confined) answerAgent(r gate.AnswerAgent) Step {
	return c.later(func(s *Service) (domain.Command, error) {
		w, err := s.confined.mine(c.pane, r.Window)
		if err != nil {
			return nil, err
		}
		if q, ok := w.Agent.Question.Within(s.confined.of(c.pane)); !ok || q == nil || q.ID != r.Question {
			return nil, domain.ErrQuestionGone
		}
		// From would only count if floe sees an agent in the caller's window.
		if s.agents.asked(w.Pane) != askedChoice {
			return nil, domain.ErrOnlyUser
		}
		return domain.AnswerAgent{Pane: w.Pane, Question: r.Question, Answers: fromAnswers(r.Answers), From: c.pane}, nil
	}, func(domain.Result, heard.Sandbox) gate.Reply { return gate.Done{} })
}

// later carries out a command whose result can take a while.
func (c *Confined) later(what func(*Service) (domain.Command, error), tell func(r domain.Result, in heard.Sandbox) gate.Reply) Step {
	came := make(chan domain.Result, 1)
	begun := onActor(c, func(s *Service) (heard.Sandbox, error) {
		cmd, err := what(s)
		if err == nil {
			s.handle(request{kind: requestCommand, client: c.client.id, cmd: cmd, reply: came})
		}
		return s.confined.of(c.pane), err
	})
	return func(ctx context.Context, send func(gate.Reply)) error {
		in, err := begun(ctx)
		if err != nil {
			return sendOne(ctx, send, nil, err)
		}
		select {
		case res := <-came:
			if res.Err != nil {
				return sendOne(ctx, send, nil, res.Err)
			}
			return sendOne(ctx, send, tell(res, in), nil)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

var errTaskOutside = refusal(gate.None, "there is no such task in this sandbox")

func (c *Confined) giveTask(r gate.GiveTask) Step {
	return c.later(func(s *Service) (domain.Command, error) {
		me, err := s.confined.inside(c.pane, 0)
		if err != nil {
			return nil, errGuestLeads
		}
		// Else it would count as the user's.
		if !me.Agent.Active() {
			return nil, refusal(gate.NotAllowed, "only an agent can give tasks from inside a sandbox, and floe sees none in your window")
		}
		w, err := s.confined.mine(c.pane, r.Window)
		if err == nil {
			err = s.confined.roomForTask(c.pane)
		}
		if err != nil {
			return nil, err
		}
		for _, name := range r.After {
			if t, err := s.jobs.jobs.Find(name, c.pane); err != nil || !s.confined.has(c.pane, t) {
				return nil, errTaskOutside
			}
		}
		return domain.GiveTask{Pane: w.Pane, Name: r.Name, Prompt: r.Prompt, After: r.After, From: c.pane}, nil
	}, c.taskReply)
}

func (c *Confined) endTask(r gate.EndTask) Step {
	return c.later(func(s *Service) (domain.Command, error) {
		// What it reports is typed into the agents of its job.
		for _, t := range s.jobs.jobs.Tasks() {
			if t.Agent.Pane != c.pane {
				continue
			}
			j, _ := s.jobs.jobs.Job(t.Job)
			if !s.confined.hasAgents(c.pane, j) || !j.Leader.IsUser() && !s.confined.opened(c.pane, j.Leader) {
				return nil, refusal(gate.NotAllowed, "your task is from outside this sandbox, and floe types nothing from a sandbox into an agent outside. Say what came of it in your last message: whoever gave you the task can read that")
			}
		}
		s.confined.speaks(c.pane)
		state := domain.TaskDone
		if r.Stuck {
			state = domain.TaskStuck
		}
		return endInside{domain.EndTask{From: c.pane, Name: r.Task, State: state, Report: r.Report}}, nil
	}, c.taskReply)
}

func (c *Confined) showTask(r gate.ShowTask) Step {
	what := func(s *Service) (domain.Command, error) {
		t, err := s.jobs.jobs.Find(r.Task, c.pane)
		if err != nil || !s.confined.has(c.pane, t) {
			return nil, errTaskOutside
		}
		return domain.ShowTask{Name: r.Task, Wait: r.Wait, From: c.pane}, nil
	}
	if r.Form == gate.NoForm {
		return c.later(what, c.taskReply)
	}
	return c.then(what, func(s *Service, res domain.Result, in heard.Sandbox) (gate.Reply, error) {
		reply := c.taskReply(res, in)
		t, ok := reply.(gate.TaskReply)
		if !ok {
			return reply, nil
		}
		if s.words == nil {
			return nil, errNoWords
		}
		var err error
		t.Text, err = s.words.Task(res, s.jobsOf(c.pane), r.Form == gate.JSON)
		return t, err
	})
}

func (c *Confined) taskReply(r domain.Result, in heard.Sandbox) gate.Reply {
	if r.Asked != "" {
		return gate.LeaderAsked{Text: r.Asked}
	}
	if r.Task == nil {
		return refused(errors.New("floe did not say what came of the task"))
	}
	out := gate.Task{Name: r.Task.Name, State: r.Task.State.String(), Status: r.Task.State.String(), Report: r.Task.Report.Or(in, ""), Agent: r.Task.Agent.Name.Or(in, r.Task.Agent.Target())}
	if len(r.Jobs) == 1 && r.Jobs[0].Paused() {
		out.Paused = cmp.Or(r.Jobs[0].Why, "paused")
	}
	return gate.TaskReply{Task: out}
}
