package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/thomassbooth/floe/internal/domain"
)

var (
	// errNotAttached is returned for window commands from a client that is
	// not viewing a session.
	errNotAttached = errors.New("not attached to a session")
	// errDisconnected answers a request from a client that has gone.
	errDisconnected = errors.New("client is disconnected")
	// errStopped answers requests still waiting when the service stops.
	errStopped = errors.New("the floe server stopped")
)

type requestKind int

const (
	requestCommand requestKind = iota
	requestConnect
	requestDisconnect
)

// request is one item in the actor's mailbox.
type request struct {
	kind   requestKind
	client domain.ClientID
	handle *Client        // requestConnect
	cmd    domain.Command // requestCommand
	// reply, for a command sent with Request, receives its result.
	reply chan<- domain.Result
}

// Run serves requests until the last session ends or ctx is cancelled. It is
// the only goroutine that touches service state.
func (s *Service) Run(ctx context.Context) error {
	defer s.refuseWaiting()
	s.persist.restore()
	for !s.lifecycle.done() {
		select {
		case <-ctx.Done():
			// Save before the shells stop, so their directories are known.
			s.persist.final()
			s.sessions.killAll()
			s.clients.detachAll(nil)
			return ctx.Err()
		case <-s.persist.due():
			s.persist.save()
		case <-s.inbox.Ready():
			for _, req := range s.inbox.Drain() {
				s.handle(req)
			}
		case exit := <-s.host.Exited():
			s.paneExited(exit)
		case <-s.host.Changed():
			s.paneOutput()
		case <-s.activity.due():
			for _, sess := range s.activity.settle() {
				s.markDirty(sess.ID())
			}
		case <-s.host.Notices():
			s.notices(s.host.TakeNotices())
		}
		s.publish()
	}
	// Every session was ended on purpose: save that, so none come back.
	s.persist.final()
	s.clients.detachAll(nil)
	return nil
}

func (s *Service) handle(req request) {
	switch req.kind {
	case requestConnect:
		s.clients.connect(req.handle)
		// Always, even with none, so the client knows which list is its
		// first and does not take it for agents that just changed.
		s.clients.send(req.client, domain.AgentsChanged{Agents: s.agents.list()})
		if err := s.persist.takeErr(); err != nil {
			s.clients.send(req.client, domain.CommandFailed{Err: err})
		}
	case requestDisconnect:
		if old := s.clients.detach(req.client, nil); old != 0 {
			s.listChanged = true
			s.refreshArea(old)
		}
	case requestCommand:
		if !s.clients.connected(req.client) {
			req.answer(domain.Result{Err: errDisconnected})
			return
		}
		// A terminal going to the background is the user leaving it, not
		// using it, so it is the one command that does not count as
		// activity.
		if f, ok := req.cmd.(domain.TerminalFocus); !ok || f.Focused {
			s.server.Touch(req.client)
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

// answer gives a requested command its result. Commands sent with Apply
// have no one waiting.
func (req request) answer(r domain.Result) {
	if req.reply != nil {
		req.reply <- r
	}
}

// refuseWaiting closes the inbox when Run returns and answers the requests
// still in it, so no client waits for a result forever.
func (s *Service) refuseWaiting() {
	for _, req := range s.inbox.Close() {
		req.answer(domain.Result{Err: errStopped})
	}
}

// run carries out a client's command and gives its result: those that
// answer with more than whether they worked here, the rest through apply.
func (s *Service) run(client domain.ClientID, cmd domain.Command) domain.Result {
	switch c := cmd.(type) {
	case domain.ListWindows:
		res := domain.Result{Windows: s.server.Windows()}
		if recent, ok := s.server.MostRecentSession(0); ok {
			res.Session = recent.ID()
		}
		return res
	case domain.ListSessions:
		return domain.Result{Sessions: s.server.Infos()}
	case domain.CreateSession:
		if c.Detached {
			return s.createDetached(c)
		}
	case domain.Scripted:
		return s.scripted(c)
	}
	return domain.Result{Err: s.apply(client, cmd)}
}

// apply hands a client's command to the service responsible for it.
func (s *Service) apply(client domain.ClientID, cmd domain.Command) error {
	switch c := cmd.(type) {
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
	case domain.WatchPane:
		if _, ok := s.server.SessionForPane(c.Pane); !ok {
			return errWindowGone
		}
		s.clients.watch(client, c.Pane)
		return nil
	case domain.ReportAgent:
		sess, changed, err := s.agents.report(c)
		if changed {
			s.markDirty(sess.ID())
		}
		return err
	case domain.PromptAgent:
		return s.promptAgent(c)
	case domain.FocusAgent:
		return s.focusAgent(client)
	case domain.ShowWindow:
		return s.showWindow(client, c.Session, c.Window)
	case domain.TerminalFocus:
		s.terminalFocus(client, c.Focused)
		return nil
	}

	sess, ok := s.clients.session(client)
	if !ok {
		return errNotAttached
	}
	return s.applyTo(sess, cmd)
}

// createDetached makes a session that no one is attached to, laid out in
// the space it will likely be shown in, and starts its first window, so
// scripts can open windows in it straight away.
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

// killSession ends a session and every window in it.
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

// applyTo carries out a command that acts on one session. Those that start
// or stop programs, or reach beyond the session, are handled here; the rest
// only rearrange its windows and go to the domain.
func (s *Service) applyTo(sess *domain.Session, cmd domain.Command) error {
	var err error
	switch c := cmd.(type) {
	case domain.RenameSession:
		err = s.sessions.rename(sess, c.Name)
	case domain.SplitWindow:
		err = s.windows.open(sess, c.ID, c.Dir, "")
	case domain.NewWindow:
		err = s.windows.openAt(sess, c.Frame)
	case domain.CloseWindow:
		// The window closes once its pane has exited.
		return s.windows.close(sess, c.ID)
	case domain.SendKey:
		return s.input.sendKey(sess, c.Window, c.Key)
	case domain.SendMouse:
		return s.input.sendMouse(sess, c.Window, c.Event)
	case domain.Paste:
		s.input.paste(sess, c.Text)
		return nil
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

// terminalFocus records whether a client's terminal has the desktop's
// focus. Coming back to it, the user sees the focused window, and its
// agent with it.
func (s *Service) terminalFocus(client domain.ClientID, focused bool) {
	s.server.SetClientFocus(client, focused)
	if !focused {
		return
	}
	sess, ok := s.clients.session(client)
	if !ok {
		return
	}
	if w, ok := sess.Focused(); ok && sess.MarkSeen(w.ID) {
		s.markDirty(sess.ID())
	}
}

// attach moves a client to a session, resizing both the session it left and
// the one it joined.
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
	return nil
}

// refreshArea lays a session out in the space its clients give it, and
// starts its first window once it has space.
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

// paneExited closes the window of a pane whose process ended. One that
// never started says why to the session's clients; when it was the
// session's last window, the session ends with that reason.
func (s *Service) paneExited(exit domain.PaneExit) {
	s.activity.forget(exit.Pane)
	s.agents.forget(exit.Pane)
	s.clients.forgetPane(exit.Pane)
	sess, closed := s.windows.paneExited(exit.Pane)
	if !closed {
		return
	}
	s.markDirty(sess.ID())
	clients := s.server.ClientsOf(sess.ID())
	if exit.Err != nil && len(clients) == 0 {
		// No one is looking, as when restoring at startup: tell whoever
		// connects next.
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

// removeSession deletes a session and moves its clients to the most
// recently used remaining session, detaching them if there is none.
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

// notices handles what panes' programs reported.
func (s *Service) notices(notices []domain.PaneNotice) {
	for _, n := range notices {
		sess, ok := s.server.SessionForPane(n.Pane)
		if !ok {
			continue
		}
		switch n.Kind {
		case domain.NoticeTitle:
			if s.windows.retitle(sess, n.Pane, n.Text) {
				s.markDirty(sess.ID())
			}
		case domain.NoticeBell:
			if sess.MarkBell(n.Pane) {
				s.markDirty(sess.ID())
			}
		case domain.NoticeAgent:
			if sess, changed := s.agents.sighted(n); changed {
				s.markDirty(sess.ID())
			}
		case domain.NoticeClipboard:
			for _, c := range s.server.ClientsOf(sess.ID()) {
				s.clients.send(c, domain.ClipboardSet{Text: n.Text})
			}
		}
	}
}

// paneOutput tells the clients viewing changed panes to redraw, and marks
// panes whose programs are printing as busy.
func (s *Service) paneOutput() {
	sessions := map[domain.SessionID]bool{}
	for _, p := range s.host.TakeChanged() {
		sess, ok := s.server.SessionForPane(p)
		if !ok {
			continue
		}
		sessions[sess.ID()] = true
		s.clients.signalWatchers(p)
		if s.activity.printed(sess, p) {
			s.markDirty(sess.ID())
		}
	}
	for id := range sessions {
		for _, c := range s.server.ClientsOf(id) {
			s.clients.signalChanged(c)
		}
	}
}

func (s *Service) markDirty(id domain.SessionID) {
	s.dirty[id] = true
}

// publish brings pane sizes in line with each changed layout and tells the
// clients about it.
func (s *Service) publish() {
	if len(s.dirty) == 0 && !s.listChanged {
		return
	}
	s.persist.changed()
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
	if agents, needy, changed := s.agents.changes(); changed {
		s.clients.broadcast(domain.AgentsChanged{Agents: agents})
		for _, w := range needy {
			if c, ok := s.agents.notifyAbout(w); ok {
				s.clients.send(c, domain.AgentNeedsYou{Agent: w})
			}
		}
	}
}
