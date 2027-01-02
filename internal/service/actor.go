package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/stage"
)

var (
	errNotAttached  = errors.New("not attached to a session")
	errDisconnected = errors.New("client is disconnected")
	errStopped      = errors.New("the floe server stopped")
)

type requestKind int

const (
	requestCommand requestKind = iota
	requestConnect
	requestDisconnect
	requestSilence
	requestLimitChecks
	requestConfined
)

type request struct {
	kind   requestKind
	client domain.ClientID
	handle *Client        // requestConnect
	cmd    domain.Command // requestCommand
	silent bool           // requestSilence
	most   int            // requestLimitChecks
	// do is for requestConfined. It answers by itself, and if stopped is set does no more.
	do func(stopped bool)
	// reply is set only for a command sent with Request.
	reply chan<- domain.Result
}

// Run serves requests until the last session ends or ctx is cancelled. It is
// the only goroutine that touches service state.
func (s *Service) Run(ctx context.Context) error {
	defer close(s.stopped)
	defer s.refuseWaiting()
	defer s.answers.stop()
	defer s.replies.stop()
	defer s.prompts.stop()
	defer s.jobs.stop()
	defer s.refuseOpening()
	if s.from != nil {
		if err := s.takeOver(*s.from); err != nil {
			return err
		}
	} else {
		s.persist.restore()
		saved, boxed := s.persist.loadJobs()
		s.jobs.jobs.KeepSandboxed(boxed)
		s.jobs.restore(saved)
	}
	for !s.lifecycle.done() {
		select {
		case <-ctx.Done():
			// The panes are left running for whoever closes the host, which has to find
			// the programs in them before the shells go.
			s.persist.final()
			s.clients.detachAll(nil)
			return ctx.Err()
		case <-s.persist.due():
			s.persist.save()
		case <-s.persist.failing:
			// Only once until saving works again, or it would be said at
			// every change.
			if err := s.persist.saveErr(); err != nil {
				s.clients.broadcastAttached(domain.CommandFailed{Err: err})
			}
		case <-s.inbox.Ready():
			for _, req := range s.inbox.Drain() {
				s.handle(req)
			}
		case req := <-s.handoversDue():
			req.result <- s.handOver(req)
		case exit := <-s.host.Exited():
			s.paneExited(exit)
		case <-s.host.Changed():
			s.paneOutput()
		case <-s.activity.due():
			for _, sess := range s.activity.settle() {
				s.markDirty(sess.ID())
			}
		case <-s.agents.due():
			s.agentWork("as time passed", s.agents.tick)
		case <-s.answers.due():
			s.agentWork("typing an answer", s.answers.tick)
		case <-s.replies.due():
			s.agentWork("passing an answer on", s.replies.tick)
		case <-s.prompts.due():
			s.agentWork("typing a prompt", s.prompts.tick)
		case <-s.promptTurns.due():
			s.agentWork("waiting on a prompt", s.promptTurns.tick)
		case <-s.host.Notices():
			s.notices(s.host.TakeNotices())
		case <-s.life.ended():
			s.agentWork("as a process ended", s.life.takeEnded)
		case <-s.reconcile.due():
			s.agentWork("reading the screens", s.reconcile.tick)
		case <-s.jobs.due():
			s.agentWork("minding their tasks", s.jobs.tick)
		case <-s.jobs.checks.ended():
			s.agentWork("hearing what came of a check", s.jobs.checked)
		case <-s.jobs.trees.ended():
			s.agentWork("hearing what a task changed", s.jobs.treed)
		}
		s.show()
	}
	// Every session was ended on purpose: save that, so none come back.
	s.persist.final()
	s.clients.detachAll(nil)
	return nil
}

// show has clients see all that came of the last thing that happened.
func (s *Service) show() {
	defer stage.Publish.Begin().End()
	s.agentWork("showing them", s.followAgents)
	s.agentWork("minding their tasks", s.mindTasks)
	s.publish()
}

func (s *Service) handle(req request) {
	defer stage.Handle.Begin().End()
	switch req.kind {
	case requestConnect:
		s.clients.connect(req.handle)
	case requestDisconnect:
		s.steps.unfollow(req.client)
		s.promptTurns.unfollow(req.client)
		s.asks.close(req.client)
		s.jobs.unfollow(req.client)
		s.agents.unreachable(req.client)
		s.replies.unreachable(req.client)
		if old := s.clients.detach(req.client, nil); old != 0 {
			s.listChanged = true
			s.refreshArea(old)
		}
	case requestSilence:
		s.server.SetClientSilent(req.client, req.silent)
	case requestLimitChecks:
		s.jobs.checks.limit(req.most)
	case requestConfined:
		req.do(false)
	case requestCommand:
		if !s.clients.connected(req.client) {
			req.answer(domain.Result{Err: errDisconnected})
			return
		}
		// Backgrounding the terminal is leaving it, not activity, and so is
		// turning to another machine.
		if f, ok := req.cmd.(domain.TerminalFocus); !ok || f.Focused && !f.Aside {
			s.server.Touch(req.client)
		}
		if _, attached := s.clients.session(req.client); attached && userDid(req.cmd) {
			s.userActed(req.client)
		}
		switch c := req.cmd.(type) {
		case domain.SendKey, domain.Paste:
			// It can be unseen still, after a time without a word from the client.
			s.seen(req.client)
		case domain.AnswerAgent:
			// Its result comes later, once the answer is in.
			s.agentRequest("answering one", req, func(reply func(domain.Result)) {
				s.answers.start(c, reply)
			})
			return
		case domain.PromptAgent:
			s.agentRequest("prompting one", req, func(reply func(domain.Result)) {
				if c.Ask {
					if err := s.asks.open(req.client, c); err != nil {
						reply(domain.Result{Err: err})
						return
					}
				}
				// Its result may come later, once the agent is ready.
				if c.First {
					s.driver.promptFirst(req.client, c, reply)
					return
				}
				s.prompts.start(req.client, c, reply)
			})
			return
		case domain.ApplyJob:
			// Its result comes once the agents it opens run.
			s.agentRequest("applying a job", req, func(reply func(domain.Result)) {
				s.applyJob(c, reply)
			})
			return
		case domain.PlantTree:
			s.agentRequest("making a worktree", req, func(reply func(domain.Result)) {
				s.plantTree(c, reply)
			})
			return
		case domain.ShowTask:
			// It can wait until the task is over, as one for a job can.
			s.agentRequest("showing a task", req, func(reply func(domain.Result)) {
				s.jobs.show(req.client, c, reply)
			})
			return
		case domain.ShowJob:
			s.agentRequest("showing a job", req, func(reply func(domain.Result)) {
				s.jobs.showJob(req.client, c, reply)
			})
			return
		}
		res := s.run(req.client, req.cmd)
		switch {
		case req.reply != nil:
			req.answer(res)
		case res.Err != nil:
			s.clients.send(req.client, domain.CommandFailed{Command: req.cmd, Err: res.Err})
		}
		// Any command makes this client the most recently active, which
		// may hand it the session's size.
		if sess, ok := s.clients.session(req.client); ok {
			s.refreshArea(sess.ID())
		}
	}
}

func (req request) answer(r domain.Result) {
	if req.reply != nil {
		req.reply <- r
	}
}

// refuseWaiting closes the inbox when Run returns, answers the requests still
// in it and detaches the clients it never saw, so no one waits forever.
func (s *Service) refuseWaiting() {
	for _, req := range s.inbox.Close() {
		if req.kind == requestConnect {
			req.handle.deliver(domain.Detached{Err: errStopped})
		}
		if req.do != nil {
			req.do(true)
		}
		req.answer(domain.Result{Err: errStopped})
	}
}

// run handles the commands that answer with more than an error.
func (s *Service) run(client domain.ClientID, cmd domain.Command) domain.Result {
	switch c := cmd.(type) {
	case domain.ListWindows:
		res := domain.Result{Windows: s.server.Windows()}
		if recent, ok := s.server.MostRecentSession(0); ok {
			res.Session = recent.ID()
		}
		return res
	case domain.FindConversation:
		return s.findConversation(c.Conversation)
	case domain.ListSessions:
		return domain.Result{Sessions: s.server.Infos()}
	case domain.CreateSession:
		if c.Detached {
			return s.createDetached(c)
		}
	case domain.Scripted:
		return s.scripted(c)
	case domain.ObserveAgent:
		var res domain.Result
		if s.agentWork("taking in what one said", func() { res = s.observeAgent(client, c) }) {
			return domain.Result{Err: errAgentsFailed}
		}
		return res
	case domain.AnswerPassed:
		var err error
		if s.agentWork("hearing what came of an answer", func() { err = s.replies.passed(client, c) }) {
			err = errAgentsFailed
		}
		return domain.Result{Err: err}
	case domain.GiveTask, domain.EndTask, endInside, domain.ReviewTask, domain.DropTask, domain.DropJob, domain.PauseJob, domain.ResumeJob, domain.ListJobs:
		var res domain.Result
		if s.agentWork("changing a job or a task", func() { res = s.jobs.run(cmd) }) {
			return domain.Result{Err: errAgentsFailed}
		}
		if give, ok := cmd.(domain.GiveTask); ok && res.Err == nil {
			if w, ok := s.server.WindowOfPane(give.Pane); ok {
				s.markDirty(w.Session) // it may have a leader now
			}
		}
		return res
	case domain.PastAgents:
		past := s.past.tell()
		// Whoever asks is back, and needs no telling.
		s.past.did()
		return domain.Result{Past: past}
	}
	return domain.Result{Err: s.apply(client, cmd)}
}

func (s *Service) apply(client domain.ClientID, cmd domain.Command) error {
	switch c := cmd.(type) {
	case domain.IdentifyClient:
		s.server.SetClientPID(client, c.PID)
		return nil
	case domain.SetArea:
		s.server.SetClientSize(client, c.Size)
		if sess, ok := s.clients.session(client); ok {
			s.refreshArea(sess.ID())
		}
		return nil
	case domain.AttachSession:
		sess, err := s.sessions.find(c.Name)
		if err != nil {
			return err
		}
		return s.attach(client, sess)
	case domain.CreateSession:
		sess, err := s.sessions.create(c.Name, c.Dir)
		if err != nil {
			return err
		}
		return s.attach(client, sess)
	case domain.CycleSession:
		cur, ok := s.clients.session(client)
		if !ok {
			return errNotAttached
		}
		next, _ := s.server.SessionAfter(cur.ID(), c.Delta)
		if next == cur {
			return nil
		}
		return s.attach(client, next)
	case domain.SwitchSession:
		sess, ok := s.server.Session(c.ID)
		if !ok {
			return fmt.Errorf("switch to session %d: %w", c.ID, domain.ErrUnknownSession)
		}
		return s.attach(client, sess)
	case domain.MoveSession:
		if err := s.server.MoveSession(c.ID, c.Before); err != nil {
			return err
		}
		s.listChanged = true
		return nil
	case domain.KillSession:
		id := c.ID
		if id == 0 {
			sess, ok := s.clients.session(client)
			if !ok {
				return errNotAttached
			}
			id = sess.ID()
		}
		return s.killSession(id)
	case domain.Watch:
		if s.clients.watch(client) {
			// Always, even with none, so the client knows which list is its
			// first and does not take it for agents that just changed. Both
			// are as of now, so nothing since what it last asked is missed.
			s.clients.tellSessions(client)
			s.clients.send(client, domain.AgentsChanged{Agents: s.agents.list()})
			if len(s.jobs.sent) > 0 {
				s.clients.send(client, domain.JobsChanged{Jobs: s.jobs.sent})
			}
		}
		return nil
	case domain.FollowSteps:
		s.steps.follow(client)
		return nil
	case domain.DescribeAgent:
		return s.describeAgent(c, s.confined.home(c.Pane))
	case domain.FocusAgent:
		return s.focusAgent(client)
	case domain.ShowWindow:
		return s.showWindow(client, c.Session, c.Window)
	case domain.TerminalFocus:
		s.terminalFocus(client, c)
		return nil
	}

	sess, ok := s.clients.session(client)
	if !ok {
		return errNotAttached
	}
	return s.applyTo(sess, cmd)
}

// createDetached starts the first window at once, laid out in the space the
// session will likely be shown in, so scripts can open windows in it.
func (s *Service) createDetached(c domain.CreateSession) domain.Result {
	sess, err := s.sessions.create(c.Name, c.Dir)
	if err != nil {
		return domain.Result{Err: err}
	}
	s.listChanged = true
	s.layout.setArea(sess, s.server.DetachedArea())
	s.markDirty(sess.ID())
	s.refreshArea(sess.ID())
	for _, info := range s.server.Infos() {
		if info.ID == sess.ID() {
			return domain.Result{Sessions: []domain.SessionInfo{info}}
		}
	}
	return domain.Result{Err: fmt.Errorf("session %q ended as it started", sess.Name())}
}

func (s *Service) killSession(id domain.SessionID) error {
	sess, ok := s.server.Session(id)
	if !ok {
		return fmt.Errorf("kill session %d: %w", id, domain.ErrUnknownSession)
	}
	if s.sessions.kill(sess) {
		s.removeSession(sess, nil)
	}
	return nil
}

// applyTo handles commands that start or stop programs or reach beyond the
// session; the rest only rearrange windows and go to the domain. None of
// them reaches a window of sess that was named as another session's.
func (s *Service) applyTo(sess *domain.Session, cmd domain.Command) error {
	if in, _, ok := domain.WindowOf(cmd); ok && in != 0 && in != sess.ID() {
		return domain.ErrOtherSession
	}
	var err error
	switch c := cmd.(type) {
	case domain.RenameSession:
		if c.ID != 0 {
			var ok bool
			if sess, ok = s.server.Session(c.ID); !ok {
				return fmt.Errorf("rename session %d: %w", c.ID, domain.ErrUnknownSession)
			}
		}
		err = s.sessions.rename(sess, c.Name)
	case domain.SplitWindow:
		err = s.windows.open(sess, c.ID, c.Dir, "")
	case domain.NewWindow:
		err = s.windows.openAt(sess, c.Frame, c.Sandbox)
	case domain.CloseWindow:
		// The window closes once its pane has exited.
		return s.windows.close(sess, c.ID)
	case domain.SendKey:
		return s.input.sendKey(sess, c.Window, c.Key)
	case domain.SendMouse:
		return s.input.sendMouse(sess, c.Window, c.Event)
	case domain.Paste:
		return s.input.paste(sess, c.Window, c.Text)
	default:
		changed, err := sess.Apply(cmd)
		if changed {
			s.markDirty(sess.ID())
		}
		return err
	}
	if err != nil {
		return err
	}
	s.markDirty(sess.ID())
	return nil
}

// terminalFocus marks the focused window, and its agent, seen when the user
// comes back to the terminal.
func (s *Service) terminalFocus(client domain.ClientID, f domain.TerminalFocus) {
	before, _ := s.server.Client(client)
	s.server.SetClientFocus(client, f.Focused, f.Aside)
	if f.Focused && !f.Aside {
		if before.Background || before.Aside {
			s.userActed(client)
		}
		s.seen(client)
	}
}

// userActed is for what only someone at the client's terminal does.
func (s *Service) userActed(client domain.ClientID) {
	if s.past.did() {
		s.clients.send(client, domain.CameBack{})
	}
}

// seen marks the window that a client has focused as seen.
func (s *Service) seen(client domain.ClientID) {
	sess, ok := s.clients.session(client)
	if !ok {
		return
	}
	if w, ok := sess.Focused(); ok && sess.MarkSeen(w.ID) {
		s.markDirty(sess.ID())
	}
}

func (s *Service) attach(client domain.ClientID, sess *domain.Session) error {
	old, err := s.clients.attach(client, sess.ID())
	if err != nil {
		return err
	}
	if old != 0 && old != sess.ID() {
		s.refreshArea(old)
	}
	s.listChanged = true
	// Whoever attaches sees the focused window, and its agent with it.
	if w, ok := sess.Focused(); ok {
		sess.MarkSeen(w.ID)
	}
	s.markDirty(sess.ID())
	s.refreshArea(sess.ID())
	// Not on connecting: scripts and hooks connect too, and would drop it.
	err = s.persist.takeErr()
	if err == nil && old == 0 {
		err = s.persist.saveErr()
	}
	if err != nil {
		s.clients.send(client, domain.CommandFailed{Err: err})
	}
	return nil
}

func (s *Service) refreshArea(id domain.SessionID) {
	sess, ok := s.server.Session(id)
	if !ok {
		return
	}
	if size, ok := s.server.AreaFor(id); ok && s.layout.setArea(sess, size) {
		s.markDirty(id)
	}
	opened, err := s.sessions.ensureStarted(sess)
	switch {
	case err != nil:
		s.removeSession(sess, fmt.Errorf("start session %q: %w", sess.Name(), err))
	case opened:
		s.markDirty(id)
	}
}

func (s *Service) paneExited(exit domain.PaneExit) {
	// Last, once the window is gone.
	defer s.openedExited(exit)
	s.activity.forget(exit.Pane)
	s.agents.forget(exit.Pane)
	s.reconcile.forget(exit.Pane)
	s.place.forget(exit.Pane)
	s.answers.forget(exit.Pane)
	s.replies.forget(exit.Pane)
	s.prompts.forget(exit.Pane)
	s.driver.forget(exit.Pane)
	s.jobs.forget(exit.Pane)
	s.confined.forget(exit.Pane)
	s.clients.outdate(exit.Pane)
	s.steps.closing(exit.Pane)
	sess, closed := s.windows.paneExited(exit.Pane)
	if !closed {
		return
	}
	s.markDirty(sess.ID())
	clients := s.server.ClientsOf(sess.ID())
	if exit.Err != nil && len(clients) == 0 {
		// No one is looking, as when restoring at startup: tell whoever
		// attaches next.
		s.persist.fail(exit.Err)
	}
	if sess.Len() == 0 {
		s.removeSession(sess, exit.Err)
		return
	}
	if exit.Err != nil {
		for _, c := range clients {
			s.clients.send(c, domain.CommandFailed{Err: exit.Err})
		}
	}
}

func (s *Service) removeSession(sess *domain.Session, cause error) {
	clients := s.server.ClientsOf(sess.ID())
	s.sessions.remove(sess)
	delete(s.dirty, sess.ID())
	s.listChanged = true

	for _, c := range clients {
		next, ok := s.server.MostRecentSession(0)
		if !ok {
			s.clients.detach(c, cause)
			continue
		}
		if cause != nil {
			s.clients.send(c, domain.CommandFailed{Err: cause})
		}
		_ = s.attach(c, next)
	}
	s.lifecycle.check()
}

func (s *Service) notices(notices []domain.PaneNotice) {
	for _, n := range notices {
		sess, ok := s.server.SessionForPane(n.Pane)
		if !ok {
			continue
		}
		switch n.Kind {
		case domain.NoticeTitle:
			titled := s.windows.retitle(sess, n.Pane, n.Text)
			if sess.TitleHeard(n.Pane, s.confined.titles(n)) || titled {
				s.markDirty(sess.ID())
			}
		case domain.NoticeStarted:
			s.paneStarted(n.Pane)
		case domain.NoticeNoSandbox:
			// Only for a window that floe was to start in one: nothing in a sandbox runs there.
			if s.server.SandboxOf(n.Pane).Born() && s.server.SetSandbox(n.Pane, domain.Sandbox{Kind: domain.SandboxWithout}) {
				s.confined.changed()
				s.markDirty(sess.ID())
			}
		case domain.NoticeBell:
			if sess.MarkBell(n.Pane) {
				s.markDirty(sess.ID())
			}
		case domain.NoticeAgent:
			if n.AtPrompt && s.confined.atPrompt(n.Pane) {
				s.markDirty(sess.ID())
			}
			// It need not have said a word to floe to be in a sandbox: what floe reads of it
			// counts as from there, and the window shows it.
			if n.Guest && s.server.SandboxOf(n.Pane).Kind == domain.SandboxNone {
				s.confined.speaks(n.Pane)
				s.confined.changed()
				s.markDirty(sess.ID())
			}
			held := s.place.sighted(n)
			s.reconcile.sighted(n)
			s.agents.sighted(n)
			if len(held.observations) > 0 {
				s.agents.observed(domain.ObserveAgent{Pane: n.Pane}, s.life.observe(held.observations), 0)
				for i := range held.calls {
					s.agents.observed(domain.ObserveAgent{Pane: n.Pane, Call: &held.calls[i]}, false, 0)
				}
			}
			// Each counts, even if the next one is here already.
			s.followAgents()
		case domain.NoticeClipboard:
			// What is copied is pasted elsewhere later, such as into a shell.
			if s.confined.source(n.Pane) != heard.Nowhere && !s.confined.clipboard {
				continue
			}
			for _, c := range s.server.ClientsOf(sess.ID()) {
				s.clients.send(c, domain.ClipboardSet{Text: n.Text})
			}
		}
	}
}

func (s *Service) paneOutput() {
	for _, p := range s.host.TakeChanged() {
		s.clients.outdate(p)
		sess, ok := s.server.SessionForPane(p)
		if !ok {
			continue
		}
		s.agentWork("typing to one", func() {
			s.answers.advance(p)
			s.prompts.advance(p)
		})
		if s.activity.printed(sess, p) {
			s.markDirty(sess.ID())
		}
	}
}

func (s *Service) tellJobs() {
	if jobs, changed := s.jobs.news(); changed {
		s.clients.broadcast(domain.JobsChanged{Jobs: jobs})
	}
}

func (s *Service) markAllDirty() {
	for _, sess := range s.server.Sessions() {
		s.markDirty(sess.ID())
	}
}

func (s *Service) markDirty(id domain.SessionID) {
	s.dirty[id] = true
}

func (s *Service) publish() {
	if s.jobs.takeChanged() {
		s.persist.changed()
		if s.jobs.takeStanding() {
			// A crash is to lose none of it.
			s.persist.save()
		}
		s.agentWork("telling of their jobs", s.tellJobs)
	}
	if len(s.dirty) == 0 && !s.listChanged {
		return
	}
	s.persist.changed()
	s.confined.changed()
	// The session list goes first so clients never draw a layout next to a
	// stale list.
	s.clients.broadcastSessions()
	for id := range s.dirty {
		sess, ok := s.server.Session(id)
		if !ok {
			continue
		}
		ev := domain.LayoutChanged{Snapshot: s.layout.sync(sess)}
		for _, c := range s.server.ClientsOf(id) {
			s.clients.send(c, ev)
		}
	}
	clear(s.dirty)
	s.listChanged = false
	// A window may have a new name.
	s.agentWork("telling of their jobs", s.tellJobs)
	if agents, needy, changed := s.agents.changes(); changed {
		s.past.changed(agents)
		s.clients.broadcast(domain.AgentsChanged{Agents: agents})
		for _, w := range needy {
			if c, ok := s.agents.notifyAbout(w); ok {
				s.clients.send(c, domain.AgentNeedsYou{Agent: w})
			}
		}
	}
}
