package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"path/filepath"
	"runtime/debug"
	"slices"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
	"github.com/thomassbooth/floe/internal/heard"
	"github.com/thomassbooth/floe/internal/observed"
)

// maxConfinedWindows is how many windows those in one sandbox can have open that were opened
// from inside. Each costs programs outside of it.
const maxConfinedWindows = 32

const (
	// All of these are for one sandbox over all its windows, as each thing that somebody in one
	// says has floe go through what there is in the others.
	//
	// maxConfinedLive is how many agents, calls and questions floe follows at once, and
	// maxConfinedOver how many agents are remembered that are over.
	maxConfinedLive = 512
	maxConfinedOver = 500
	// maxConfinedHeld is how much text is held of calls, for floe to answer them: as much as one
	// window can have in the longest.
	maxConfinedHeld = maxHeldOpen * maxConfinedCall
	// maxConfinedPrompts is how many prompts that agents have yet to deal with are followed, and
	// maxConfinedTasks how many tasks that are not over can have been given.
	maxConfinedPrompts = 128
	maxConfinedTasks   = 64
	// maxConfinedJobs is how many jobs one sandbox can have.
	maxConfinedJobs = 16
)

const (
	// maxConfinedText is what is kept of each text that one tells. A window shows less of it,
	// and a prompt is known by less.
	maxConfinedText = 4000
	// maxConfinedCall is how much text a call or a question of one has in all, and
	// maxConfinedItems and maxConfinedParts how many questions, and parts and options of those,
	// for floe to answer it. floe compares each with the window.
	maxConfinedCall  = 16_000
	maxConfinedItems = 10
	maxConfinedParts = 200
)

// confinedService knows which windows have to do with a sandbox, and what those in one may do.
type confinedService struct {
	server *domain.Server
	jobs   *domain.Jobs
	// spoke are the panes of which somebody in a sandbox said what their agent does, since
	// their shell was last at its prompt.
	spoke map[domain.PaneID]bool
	// been are the panes from which somebody in a sandbox has ever spoken. A title that they
	// set can come back when a later program ends.
	been map[domain.PaneID]bool
	// shows reports whether an agent in a pane is known to be in a sandbox. One that was put in
	// the background is there still once its shell is at its prompt.
	shows func(domain.PaneID) bool
	// clipboard is set if the user lets programs in a sandbox set the clipboard.
	clipboard bool
	// waiting are signalled once windows or agents change.
	waiting map[chan struct{}]bool
}

func newConfinedService(server *domain.Server, jobs *domain.Jobs) *confinedService {
	return &confinedService{
		server: server, jobs: jobs,
		shows: func(domain.PaneID) bool { return false },
		spoke: make(map[domain.PaneID]bool), been: make(map[domain.PaneID]bool), waiting: make(map[chan struct{}]bool),
	}
}

// born reports whether floe started the program of a pane in a sandbox. Any other from which
// somebody in a sandbox speaks is a guest: a sandbox in the user's own shell, which could get
// what is typed there once the sandbox ends.
func (s *confinedService) born(pane domain.PaneID) bool { return s.server.SandboxOf(pane).Born() }

// group is the pane that stands for a sandbox, which is that of the window that began its
// run: all windows of one run have the same. A window that is not yet known to be in a run
// stands for itself.
func (s *confinedService) group(pane domain.PaneID) domain.PaneID {
	if b := s.server.SandboxOf(pane); b.Born() && b.Group != 0 {
		return b.Group
	}
	return pane
}

// speaker is the window that somebody speaks from who connected to the gate of a run. The
// gate says which sandbox it is. Within it, the window is the one that the system found the
// speaker's process in, else the one that the speaker names, else that of the gate itself.
// One that is not of the sandbox counts for nothing, so that nobody passes for a window
// of another sandbox or of none.
func (s *confinedService) speaker(gate domain.PaneID, said ...domain.PaneID) (domain.PaneID, bool) {
	group := s.behind(gate)
	for _, pane := range append(said, gate) {
		if _, open := s.server.WindowOfPane(pane); pane != 0 && open && s.group(pane) == group {
			return pane, true
		}
	}
	return 0, false
}

// behind is the sandbox whose run has the gate of a pane. A sandbox has a run, and so a
// gate, for each folder of its project that floe works in. A gate that no run has is that
// of a window which stands for itself.
func (s *confinedService) behind(gate domain.PaneID) domain.PaneID {
	for _, w := range s.server.Windows() {
		if w.Sandbox.Born() && w.Sandbox.Group != 0 && w.Sandbox.Via() == gate {
			return w.Sandbox.Group
		}
	}
	return gate
}

// run is the pane that stands for the run that a pane's program is in, by which whoever
// starts programs knows it. A window that is in none stands for itself.
func (s *confinedService) run(pane domain.PaneID) domain.PaneID {
	if b := s.server.SandboxOf(pane); b.Born() && b.Via() != 0 {
		return b.Via()
	}
	return pane
}

func (s *confinedService) together(a, b domain.PaneID) bool { return s.group(a) == s.group(b) }

// windows are those that somebody in the sandbox of a pane gets to know of.
func (s *confinedService) windows(caller domain.PaneID) []domain.WindowInfo {
	return slices.DeleteFunc(s.server.Windows(), func(w domain.WindowInfo) bool { return !s.together(caller, w.Pane) })
}

// find returns a window that somebody in the sandbox of caller names, which is their own with
// 0. Of those outside it says no more than of those that there are not.
func (s *confinedService) find(caller domain.PaneID, window int) (domain.WindowInfo, error) {
	if window == 0 {
		window = int(caller)
	}
	w, ok := s.server.WindowOfPane(domain.PaneID(window))
	if !ok || !s.together(caller, w.Pane) {
		return domain.WindowInfo{}, refusal(gate.None, "there is no window %d in this sandbox", window)
	}
	return w, nil
}

// inside is find for a window whose program floe started in the sandbox, so that whatever
// is typed there stays inside.
func (s *confinedService) inside(caller domain.PaneID, window int) (domain.WindowInfo, error) {
	w, err := s.find(caller, window)
	if err != nil {
		return w, err
	}
	if !s.born(w.Pane) {
		return w, refusal(gate.NotAllowed, "the sandbox in window %s was started by hand in the user's own shell, so nobody in a sandbox can read it, type into it, close it or ask its agent. floe does that only for windows that it opened in the sandbox itself", w.Target())
	}
	return w, nil
}

// mine is inside for a window that caller may act on: one that was opened from a window of
// its run, or that has an agent of a job that the agent in caller leads. All in one run can
// reach each other inside it anyway, so the run is the line, and not the window. What the
// user opened in it is the user's.
func (s *confinedService) mine(caller domain.PaneID, window int) (domain.WindowInfo, error) {
	w, err := s.inside(caller, window)
	switch {
	case err != nil:
		return w, err
	case w.Pane == caller:
		return w, refusal(gate.NotAllowed, "that is your own window, and you can act only on those that you opened")
	case !s.openedBy(caller, w.Pane) && !s.leads(caller, w.Pane):
		return w, refusal(gate.NotAllowed, "window %s was not opened from this sandbox, and has no agent of a job that you lead", w.Target())
	}
	return w, nil
}

// openedBy reports whether a pane's window was opened from one of caller's run.
func (s *confinedService) openedBy(caller, pane domain.PaneID) bool {
	by := s.server.SandboxOf(pane).By
	return by != 0 && s.sameRun(by, caller) && s.together(caller, pane)
}

// sameRun reports whether two panes are the same or are windows of one run. A sandbox that was
// started by hand is a run apart from the windows that were opened from it.
func (s *confinedService) sameRun(a, b domain.PaneID) bool {
	return a == b || s.born(a) && s.born(b) && s.group(a) == s.group(b)
}

func (s *confinedService) leads(leader, pane domain.PaneID) bool {
	return slices.ContainsFunc(s.jobs.List(), func(j domain.Job) bool {
		return j.Leader.Pane == leader && slices.ContainsFunc(j.Tasks, func(t domain.Task) bool { return t.Agent.Pane == pane })
	})
}

// withoutOthers is a window as those in its sandbox may know it. One that floe did not open
// there is the user's own, with the sandbox in it: it can have an agent or a program of the
// user's in front, which the sandbox could not see otherwise.
func (s *Service) withoutOthers(w domain.WindowInfo) domain.WindowInfo {
	if !s.confined.born(w.Pane) && s.life.life.Origin(s.agents.lead(w.Pane)).Sandbox != paneWindow(w.Pane) {
		w.Agent, w.Label = domain.Agent{}, heard.Text{}
	}
	return w
}

// of is the sandbox that a caller is in.
func (s *confinedService) of(caller domain.PaneID) heard.Sandbox {
	return heard.Sandbox(s.group(caller))
}

// has reports whether whoever leads the job of a task and all its agents are known to be in the
// sandbox of caller, in windows that floe opened there, or were until those closed.
func (s *confinedService) has(caller domain.PaneID, t domain.Task) bool {
	j, ok := s.jobs.Job(t.Job)
	return ok && s.opened(caller, j.Leader) && s.hasAgents(caller, j)
}

// hasAgents is has for a job that the user may lead, who is typed nothing.
func (s *confinedService) hasAgents(caller domain.PaneID, j domain.Job) bool {
	return !slices.ContainsFunc(j.Tasks, func(t domain.Task) bool { return !s.opened(caller, t.Agent) })
}

// opened reports whether floe opened the window of a party in the sandbox of caller.
func (s *confinedService) opened(caller domain.PaneID, p domain.Party) bool {
	in := s.home(caller)
	if p.Pane == 0 {
		return in != heard.Nowhere && p.Left == in
	}
	return in != heard.Nowhere && s.home(p.Pane) == in
}

// source is the sandbox that what the agent in a pane says may come from, by the pane where
// it began, or 0 for none.
func (s *confinedService) source(pane domain.PaneID) heard.Sandbox {
	if s.born(pane) || s.spoke[pane] || s.shows(pane) {
		return heard.Sandbox(s.group(pane))
	}
	return heard.Nowhere
}

// speaks notes that somebody in a sandbox speaks of the agent in a pane. They can title the
// window as well.
func (s *confinedService) speaks(pane domain.PaneID) {
	s.spoke[pane], s.been[pane] = true, true
	if !s.born(pane) {
		s.server.SetSandbox(pane, domain.Sandbox{Kind: domain.SandboxGuest, Group: pane})
	}
	s.titled(pane)
}

// atPrompt notes that the shell of a pane is at its prompt, so that a sandbox which was
// started in it by hand is over.
func (s *confinedService) atPrompt(pane domain.PaneID) (changed bool) {
	delete(s.spoke, pane)
	return s.server.SandboxOf(pane).Kind == domain.SandboxGuest && s.server.SetSandbox(pane, domain.Sandbox{})
}

func (s *confinedService) titled(pane domain.PaneID) {
	if sess, ok := s.server.SessionForPane(pane); ok {
		sess.TitleHeard(pane, s.source(pane))
		w, _ := s.server.WindowOfPane(pane)
		s.jobs.NameHeard(pane, w.Label.From())
	}
}

// titles is the sandbox that a new title may come from.
func (s *confinedService) titles(n domain.PaneNotice) heard.Sandbox {
	if n.Left && s.been[n.Pane] {
		return heard.Sandbox(s.group(n.Pane))
	}
	return s.source(n.Pane)
}

// beside are the panes of the sandbox of one, itself being one of them.
func (s *confinedService) beside(pane domain.PaneID) []domain.PaneID {
	group := s.group(pane)
	all := []domain.PaneID{group}
	for _, w := range s.server.Windows() {
		if w.Pane != group && s.born(w.Pane) && s.group(w.Pane) == group {
			all = append(all, w.Pane)
		}
	}
	return all
}

// windowsBeside is beside for the lifecycle.
func (s *confinedService) windowsBeside(window string) []string {
	var all []string
	for _, p := range s.beside(paneOf(window)) {
		all = append(all, paneWindow(p))
	}
	return all
}

// most is how much can go on at once in the sandbox of a window, or 0 for any number.
func (s *confinedService) most(window string) int {
	if s.source(paneOf(window)) != heard.Nowhere {
		return maxConfinedLive
	}
	return 0
}

// home is the sandbox that all typed into a pane stays in, or 0 for none.
func (s *confinedService) home(pane domain.PaneID) heard.Sandbox {
	if !s.born(pane) {
		return heard.Nowhere
	}
	return heard.Sandbox(s.group(pane))
}

// crosses reports whether what the agent in one pane says may come from a sandbox that the
// other is not in. floe types none of that there.
func (s *confinedService) crosses(from, to domain.PaneID) bool {
	source := s.source(from)
	return source != heard.Nowhere && source != s.home(to)
}

// room says why no more windows can be opened from a sandbox, if so.
func (s *confinedService) room(caller domain.PaneID) error {
	open := 0
	for _, w := range s.server.Windows() {
		if w.Sandbox.Born() && w.Sandbox.By != 0 && s.together(caller, w.Pane) {
			open++
		}
	}
	if open >= maxConfinedWindows {
		return refusal(gate.TooMany, "this sandbox has opened %d windows, which is as many as it can have: close some first", open)
	}
	return nil
}

// hasJob reports whether a job is of the sandbox of caller: in one, with all its agents in
// windows that floe opened there, and led from there or by the user. One that the user leads
// and that has no task yet is only the user's.
func (s *confinedService) hasJob(caller domain.PaneID, j domain.Job) bool {
	led := s.opened(caller, j.Leader) || j.Leader.IsUser() && len(j.Tasks) > 0
	return j.Sandbox && led && s.hasAgents(caller, j)
}

// roomForJob is room for a job, or for more of one that there is.
func (s *confinedService) roomForJob(caller domain.PaneID, begins bool) error {
	open := 0
	for _, j := range s.jobs.List() {
		if s.hasJob(caller, j) {
			open++
		}
	}
	if begins && open >= maxConfinedJobs {
		return refusal(gate.TooMany, "this sandbox has %d jobs, which is as many as it can have. Only the user can drop one: ask them to run floe job drop for one that is over", open)
	}
	return nil
}

// roomForTask is room for a task.
func (s *confinedService) roomForTask(caller domain.PaneID) error {
	open := 0
	for _, t := range s.jobs.Tasks() {
		if !t.Over() && s.opened(caller, s.jobs.Leader(t)) {
			open++
		}
	}
	if open >= maxConfinedTasks {
		return refusal(gate.TooMany, "%d tasks that were given in this sandbox are not over, which is as many as there can be: wait for some first", open)
	}
	return nil
}

func (s *confinedService) changed() {
	for c := range s.waiting {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (s *confinedService) forget(pane domain.PaneID) {
	delete(s.spoke, pane)
	delete(s.been, pane)
}

func (s *confinedService) handOver() []domain.HeldConfined {
	panes := maps.Clone(s.been)
	for _, w := range s.server.Windows() {
		if w.Sandbox.Born() {
			panes[w.Pane] = true
		}
	}
	var out []domain.HeldConfined
	for _, pane := range slices.Sorted(maps.Keys(panes)) {
		b := s.server.SandboxOf(pane)
		h := domain.HeldConfined{Pane: pane, Born: b.Born(), Spoke: s.spoke[pane], Been: s.been[pane]}
		if h.Born {
			h.By, h.Group, h.Run, h.Gate = b.By, b.Group, b.Run, b.Gate
		}
		out = append(out, h)
	}
	return out
}

func (s *confinedService) takeOver(held []domain.HeldConfined) {
	for _, h := range held {
		if h.Born {
			s.server.SetSandbox(h.Pane, domain.Sandbox{Kind: domain.SandboxBorn, By: h.By, Group: h.Group, Run: h.Run, Gate: h.Gate})
		}
		if h.Spoke {
			s.spoke[h.Pane] = true
			if !h.Born {
				s.server.SetSandbox(h.Pane, domain.Sandbox{Kind: domain.SandboxGuest, Group: h.Pane})
			}
		}
		if h.Been {
			s.been[h.Pane] = true
		}
		// Until the terminal says again whose title it is.
		if sess, ok := s.server.SessionForPane(h.Pane); ok {
			sess.TitleHeard(h.Pane, heard.Sandbox(s.group(h.Pane)))
		}
	}
}

// Confined is a connection from somebody in the sandbox of a window. It is trusted with
// nothing: what it can do is in this file and the next, whatever a Client could.
type Confined struct {
	svc *Service
	// gate is the pane whose gate this came by, which stands for a run of a sandbox. seen is
	// the pane in which the system found the process that connected, or 0, and named the one
	// that it says it is in. pane is the window that it speaks from, which only the actor
	// sets and reads: see confinedService.speaker.
	gate, seen, named, pane domain.PaneID
	who                     func(kind string) observed.Origin
	// client tells of agents and passes answers on.
	client *Client
	asked  askedBefore
}

// Confine returns a connection for somebody who connected to the gate of a pane, which is in
// the sandbox whose run that pane began. seen is the pane in which the system found the
// process that connected, or 0 if it is in none that is known. who says, by that process,
// which one an agent of a kind is and those above it.
func (s *Service) Confine(gate, seen domain.PaneID, who func(kind string) observed.Origin) *Confined {
	return &Confined{svc: s, gate: gate, seen: seen, pane: gate, who: who, client: s.Connect()}
}

// Close ends the connection, and what it waits for.
func (c *Confined) Close() { c.client.Close() }

// ErrBroken ends the connection whose request ran into a bug.
var ErrBroken = errors.New("floe failed at that request")

// Step is the rest of a request, after Begin. It waits if it has to, until ctx ends, and sends
// the replies. An error ends the connection.
type Step = func(ctx context.Context, send func(gate.Reply)) error

// Begin takes a request in its turn, without waiting for anything.
func (c *Confined) Begin(r gate.Request) Step {
	switch r := r.(type) {
	case gate.Observe:
		return c.observe(r)
	case gate.Report:
		return c.report(r)
	case gate.Describe:
		return c.describe(r)
	case gate.Answered:
		return c.answered(r)
	case gate.FromWindow:
		return c.fromWindow(r)
	case gate.ListWindows:
		return c.listWindows(r)
	case gate.RenameWindow:
		return c.renameWindow(r)
	case gate.OpenWindow:
		return c.openWindow(r)
	case gate.CloseWindow:
		return c.closeWindow(r)
	case gate.RunCommand:
		return c.run(r)
	case gate.SendKeys:
		return c.sendKeys(r)
	case gate.ReadWindow:
		return c.readWindow(r)
	case gate.PromptAgent:
		return c.promptAgent(r)
	case gate.AskAgent:
		return c.askAgent(r)
	case gate.AnswerAgent:
		return c.answerAgent(r)
	case gate.GiveTask:
		return c.giveTask(r)
	case gate.EndTask:
		return c.endTask(r)
	case gate.ShowTask:
		return c.showTask(r)
	case gate.PassTask:
		return c.reviewTask(domain.Verdict{Pass: true})
	case gate.FailTask:
		return c.reviewTask(domain.Verdict{Problem: r.Problem, Command: r.Command, Paths: r.Paths})
	case gate.ListTasks:
		return c.listTasks(r)
	case gate.ApplyJob:
		return c.applyJob(r)
	case gate.ListJobs:
		return c.listJobs(r)
	case gate.ShowJob:
		return c.showJob(r)
	case gate.PauseJob:
		return c.switchJob(r.Job, func(from domain.PaneID) domain.Command { return domain.PauseJob{Name: r.Job, From: from} })
	case gate.ResumeJob:
		return c.switchJob(r.Job, func(from domain.PaneID) domain.Command { return domain.ResumeJob{Name: r.Job, From: from} })
	case gate.JobOutput:
		return c.jobOutput(r)
	case gate.JobProof:
		return c.jobProof(r)
	}
	return refuse(refusal(gate.NotAllowed, "floe cannot do that from inside a sandbox: run it outside"))
}

func refusal(code gate.Code, format string, args ...any) error {
	return gate.Refused{Code: code, Text: fmt.Sprintf(format, args...)}
}

// refused puts an error in the words of the gate.
func refused(err error) gate.Refused {
	var r gate.Refused
	if errors.As(err, &r) {
		return r
	}
	code := gate.Failed
	for _, c := range []struct {
		err  error
		code gate.Code
	}{
		{domain.ErrOnlyUser, gate.OnlyUser}, {domain.ErrAgentBlocked, gate.Blocked}, {domain.ErrAgentQuiet, gate.Quiet},
		{domain.ErrLineBefore, gate.Busy}, {domain.ErrQuestionGone, gate.Gone}, {domain.ErrTaskDropped, gate.Gone},
		{domain.ErrPaneGone, gate.Gone}, {errWindowGone, gate.Gone}, {domain.ErrUnknownWindow, gate.None},
	} {
		if errors.Is(err, c.err) {
			code = c.code
			break
		}
	}
	return gate.Refused{Code: code, Text: err.Error()}
}

func refuse(err error) Step {
	return func(_ context.Context, send func(gate.Reply)) error {
		send(refused(err))
		return nil
	}
}

// outcome is what came of something on the actor.
type outcome[T any] struct {
	value T
	err   error
}

// onActor has do run on the actor, in turn with all other requests of this connection, if
// the caller's window is still there. A panic in it ends the connection and nothing else.
func onActor[T any](c *Confined, do func(s *Service) (T, error)) (wait func(context.Context) (T, error)) {
	done := make(chan outcome[T], 1)
	ok := c.svc.inbox.Push(request{kind: requestConfined, client: c.client.id, do: func(stopped bool) {
		var r outcome[T]
		defer func() {
			if v := recover(); v != nil {
				log.Printf("a request from the sandbox of pane %d failed: %v\n%s", c.gate, v, debug.Stack())
				r.err = ErrBroken
			}
			done <- r
		}()
		if stopped {
			r.err = errStopped
			return
		}
		pane, open := c.svc.confined.speaker(c.gate, c.seen, c.named)
		if !open {
			r.err = errWindowGone
			return
		}
		c.pane = pane
		r.value, r.err = do(c.svc)
	}})
	if !ok {
		done <- outcome[T]{err: errStopped}
	}
	return func(ctx context.Context) (T, error) {
		select {
		case r := <-done:
			return r.value, r.err
		case <-ctx.Done():
			var none T
			return none, ctx.Err()
		}
	}
}

// reply is a Step that sends the one reply there is.
func reply(wait func(context.Context) (gate.Reply, error)) Step {
	return func(ctx context.Context, send func(gate.Reply)) error {
		r, err := wait(ctx)
		return sendOne(ctx, send, r, err)
	}
}

func sendOne(ctx context.Context, send func(gate.Reply), r gate.Reply, err error) error {
	switch {
	case errors.Is(err, ErrBroken), ctx.Err() != nil:
		return cmpErr(err, ctx.Err())
	case err != nil:
		send(refused(err))
	default:
		send(r)
	}
	return nil
}

func cmpErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// done is for what has nothing to tell but whether it was done.
func done(c *Confined, do func(s *Service) error) Step {
	return reply(onActor(c, func(s *Service) (gate.Reply, error) { return gate.Done{}, do(s) }))
}

// fromWindow takes the caller's word for which window of its run it is in. It is asked of
// the actor like all else, so that the requests after it come from there.
func (c *Confined) fromWindow(r gate.FromWindow) Step {
	return done(c, func(s *Service) error {
		c.named = domain.PaneID(r.Window)
		if pane, ok := s.confined.speaker(c.gate, c.seen, c.named); ok {
			c.pane = pane
		}
		return nil
	})
}

func (c *Confined) renameWindow(r gate.RenameWindow) Step {
	return done(c, func(s *Service) error {
		w, err := s.confined.find(c.pane, r.Window)
		if err == nil && w.Pane != c.pane {
			w, err = s.confined.mine(c.pane, r.Window)
		}
		if err != nil {
			return err
		}
		if err := s.onWindow(w, domain.RenameWindow{ID: w.Window, Name: r.Name}); err != nil {
			return err
		}
		if sess, ok := s.server.Session(w.Session); ok {
			sess.NameHeard(w.Window, s.confined.of(c.pane))
		}
		return nil
	})
}

// onWindow carries out a command that names the window.
func (s *Service) onWindow(w domain.WindowInfo, cmd domain.Command) error {
	sess, ok := s.server.Session(w.Session)
	if !ok {
		return errWindowGone
	}
	return s.applyTo(sess, cmd)
}

func (c *Confined) closeWindow(r gate.CloseWindow) Step {
	return done(c, func(s *Service) error {
		w, err := s.confined.mine(c.pane, r.Window)
		if err != nil {
			return err
		}
		return s.onWindow(w, domain.CloseWindow{ID: w.Window})
	})
}

func (c *Confined) run(r gate.RunCommand) Step {
	return done(c, func(s *Service) error {
		w, err := s.confined.mine(c.pane, r.Window)
		if err != nil {
			return err
		}
		sess, _ := s.server.Session(w.Session)
		return s.input.run(sess, w.Window, r.Command)
	})
}

func (c *Confined) sendKeys(r gate.SendKeys) Step {
	if err := gate.CheckKeys(r.Keys); err != nil {
		return refuse(err)
	}
	keys, err := keysOf(r.Keys)
	if err != nil {
		return refuse(refusal(gate.BadRequest, "%v", err))
	}
	return done(c, func(s *Service) error {
		w, err := s.confined.mine(c.pane, r.Window)
		if err != nil {
			return err
		}
		// From would only count if floe sees an agent in the caller's window.
		if w.Agent.State == domain.AgentBlocked {
			return domain.ErrOnlyUser
		}
		sess, _ := s.server.Session(w.Session)
		return s.input.sendKeys(sess, domain.SendKeys{Window: w.Window, Keys: keys, From: c.pane})
	})
}

// openWindow has the program started by the sandbox port, and never by itself.
func (c *Confined) openWindow(r gate.OpenWindow) Step {
	if c.svc.sandbox == nil {
		return refuse(refusal(gate.NotAllowed, "this floe has no way to start a sandbox, so it cannot open windows from inside one: ask the user to open one"))
	}
	if r.Worktree != "" {
		return refuse(refusal(gate.NotAllowed, "floe cannot make a worktree from inside a sandbox yet: open the window without one"))
	}
	dir := filepath.Clean(r.Dir)
	type from struct{ pane, run domain.PaneID }
	place := onActor(c, func(s *Service) (from, error) {
		_, err := s.confinedPlace(c.pane, r)
		return from{c.pane, s.confined.run(c.pane)}, err
	})
	return func(ctx context.Context, send func(gate.Reply)) error {
		in, err := place(ctx)
		if err != nil {
			return sendOne(ctx, send, nil, err)
		}
		prog, err := c.svc.sandbox.Inside(in.run, dir, domain.Program{Args: r.Command})
		if err == nil && (!prog.Sandbox || prog.Join != in.run) {
			err = errNoWayInside
		}
		if err != nil {
			return sendOne(ctx, send, nil, err)
		}
		opened, err := onActor(c, func(s *Service) (gate.Reply, error) { return s.openConfined(c.pane, r, dir, prog) })(ctx)
		return sendOne(ctx, send, opened, err)
	}
}

// confinedPlace says whether a window can be opened from caller's sandbox, and returns the one
// beside which it opens.
func (s *Service) confinedPlace(caller domain.PaneID, r gate.OpenWindow) (domain.WindowInfo, error) {
	if err := s.confined.room(caller); err != nil {
		return domain.WindowInfo{}, err
	}
	if r.Helper {
		if _, err := s.confined.inside(caller, 0); err != nil {
			return domain.WindowInfo{}, errGuestLeads
		}
	}
	w, err := s.confined.find(caller, r.Window)
	if err == nil && w.Pane != caller {
		w, err = s.confined.mine(caller, r.Window)
	}
	return w, err
}

var errNoWayInside = errors.New("floe found no way to start that in the sandbox")

var errGuestLeads = refusal(gate.NotAllowed, "an agent in a sandbox that was started by hand cannot lead others: they could not tell it anything, as nothing from a sandbox is typed into the user's own shell. Have floe start the agent in the sandbox instead")

// openConfined opens a window for prog, which starts it in the sandbox. Whoever types elsewhere
// keeps the focus.
func (s *Service) openConfined(caller domain.PaneID, r gate.OpenWindow, dir string, prog domain.Program) (gate.Reply, error) {
	beside, err := s.confinedPlace(caller, r)
	if err != nil {
		return nil, err
	}
	sess, _ := s.server.Session(beside.Session)
	create := domain.CreateWindow{Dir: dir, Program: prog, Name: r.Name, Background: true}
	switch {
	case r.Split != "":
		create.Split, create.ID, create.Side = true, beside.Window, domain.Right
		if r.Split == gate.SplitDown {
			create.Side = domain.Down
		}
	case r.NewPage:
		create.Page = domain.ToPage{New: true}
	default:
		create.Page = domain.ToPage{Of: beside.Window}
	}
	if r.Helper {
		create.Minimized, create.Leader = true, caller
	}
	w, err := s.createWindow(sess, create)
	if err != nil {
		return nil, err
	}
	// Where nothing had focus, whatever shows has it.
	if cur, ok := sess.Focused(); ok && cur.ID == w.Window {
		sess.StartMinimized(w.Window, sess.Page())
	}
	in := s.server.SandboxOf(caller)
	s.server.SetSandbox(w.Pane, domain.Sandbox{Kind: domain.SandboxBorn, By: caller, Group: s.confined.group(caller), Run: in.Run, Gate: in.Gate})
	s.confined.titled(w.Pane)
	sess.NameHeard(w.Window, s.confined.source(w.Pane))
	return gate.Opened{Window: gateWindow(w, s.confined.of(caller), caller)}, nil
}
