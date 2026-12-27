package service

import (
	"cmp"
	"errors"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
)

const (
	// jobGrace is how long an agent has to start on what floe typed, to say that
	// its job is done once it rests, or to come back, before floe acts on it.
	jobGrace = 10 * time.Second
	// interruptedGrace is longer, as whoever interrupts an agent most often has
	// something to tell it.
	interruptedGrace = 2 * time.Minute
	// draftGrace is how long floe keeps from typing into an agent after someone
	// typed there and did not send it, as it would send that too.
	draftGrace = 2 * time.Minute
)

// jobService hands jobs to agents and minds how they get on, by the rules of
// domain.Jobs. It goes only by what any agent's window shows, and by what agents
// say with floe job.
type jobService struct {
	server   *domain.Server
	host     PaneHost
	agents   *agentService
	activity *activityService
	now      func() time.Time
	after    func(time.Duration) <-chan time.Time
	// prompt is promptService's start.
	prompt func(domain.ClientID, domain.PromptAgent, func(domain.Result))

	jobs domain.Jobs
	// first has what agents were started for, while they ask something before they
	// take it.
	first map[domain.PaneID]string
	// typing has the panes that a prompt of floe's own is held for, and typed when
	// each was last sent one.
	typing map[domain.PaneID]bool
	typed  map[domain.PaneID]time.Time
	// gone is since when a pane with a job shows no agent.
	gone map[domain.PaneID]time.Time
	// rested is the stuck job that the agent in each pane has come to rest since.
	rested  map[domain.PaneID]domain.JobID
	waiting []jobWait
	changed bool
	// sent is what clients were last told.
	sent    []domain.Job
	timer   <-chan time.Time
	timerAt time.Time
}

type jobWait struct {
	client domain.ClientID
	job    domain.JobID
	from   domain.PaneID
	reply  func(domain.Result)
}

func newJobService(server *domain.Server, host PaneHost, agents *agentService, activity *activityService, now func() time.Time, after func(time.Duration) <-chan time.Time) *jobService {
	return &jobService{
		server: server, host: host, agents: agents, activity: activity, now: now, after: after,
		first: make(map[domain.PaneID]string), typing: make(map[domain.PaneID]bool), typed: make(map[domain.PaneID]time.Time),
		gone: make(map[domain.PaneID]time.Time), rested: make(map[domain.PaneID]domain.JobID),
	}
}

// restore finds the windows of saved jobs again by their numbers, so an agent
// whose conversation is brought back can still finish its job.
func (s *jobService) restore(saved []domain.Job) {
	if len(saved) == 0 {
		return
	}
	type place struct {
		session string
		window  domain.WindowID
	}
	panes := make(map[place]domain.PaneID)
	for _, w := range s.server.Windows() {
		panes[place{w.SessionName, w.Window}] = w.Pane
	}
	for i := range saved {
		for _, p := range []*domain.Party{&saved[i].Giver, &saved[i].Agent} {
			p.Pane = panes[place{p.Session, p.Window}]
		}
	}
	s.jobs.Restore(saved, s.now())
	s.changed = true
}

func partyOf(w domain.WindowInfo) domain.Party {
	return domain.Party{Pane: w.Pane, Name: cmp.Or(w.Label, w.Agent.Kind, w.Target()), Session: w.SessionName, Window: w.Window}
}

// giver is the agent in a pane that a command came from, or else the user.
func (s *jobService) giver(pane domain.PaneID) domain.Party {
	if w, ok := s.server.WindowOfPane(pane); ok && w.Agent.Active() {
		return partyOf(w)
	}
	return domain.Party{}
}

// list returns the jobs as they are now, with what their windows are called.
func (s *jobService) list() []domain.Job {
	s.jobs.Rename(func(pane domain.PaneID) (domain.Party, bool) {
		w, ok := s.server.WindowOfPane(pane)
		return partyOf(w), ok
	})
	return s.jobs.List()
}

// shown adds what only matters to whoever looks.
func (s *jobService) shown(jobs ...domain.Job) []domain.Job {
	for i := range jobs {
		w, ok := s.server.WindowOfPane(jobs[i].Agent.Pane)
		// One that waits cannot start either while its agent asks something, unless
		// that is about the job it works on now.
		stalls := ok && (jobs[i].State == domain.JobWorking ||
			jobs[i].State == domain.JobWaiting && !s.jobs.Working(w.Pane))
		jobs[i].NeedsYou = stalls && w.Agent.State == domain.AgentBlocked
		jobs[i].Quiet = stalls && w.Agent.State == domain.AgentQuiet
	}
	return jobs
}

func (s *jobService) run(cmd domain.Command) domain.Result {
	one := func(j domain.Job, err error) domain.Result {
		if err != nil {
			return domain.Result{Err: err}
		}
		s.changed = true
		return domain.Result{Jobs: s.shown(j)}
	}
	switch c := cmd.(type) {
	case domain.GiveJob:
		return one(s.give(c))
	case domain.EndJob:
		delete(s.rested, c.From)
		return one(s.jobs.Finish(c.From, c.Name, c.State, c.Report, s.now()))
	case domain.DropJob:
		return one(s.jobs.Drop(c.Name, s.giver(c.From)))
	}
	return domain.Result{Jobs: s.shown(s.list()...)}
}

func (s *jobService) give(c domain.GiveJob) (domain.Job, error) {
	w, ok := s.server.WindowOfPane(c.Pane)
	if !ok {
		return domain.Job{}, errWindowGone
	}
	// One that has only just been started may not have been noticed yet.
	if atPrompt, known := s.host.AtPrompt(c.Pane); !w.Agent.Active() && known && atPrompt {
		return domain.Job{}, errNoAgentRunning
	}
	giver := s.giver(c.From)
	j, err := s.jobs.Give(domain.Job{Name: c.Name, Task: c.Task, Giver: giver, Agent: partyOf(w)}, c.After, s.now())
	if err == nil && !giver.IsUser() {
		s.server.Assign(c.Pane, giver.Pane)
	}
	return j, err
}

func (s *jobService) show(client domain.ClientID, c domain.ShowJob, reply func(domain.Result)) {
	s.list() // brings the names up to date
	j, err := s.jobs.Find(c.Name, c.From)
	if err != nil {
		reply(domain.Result{Err: err})
		return
	}
	w := jobWait{client: client, job: j.ID, from: c.From, reply: reply}
	if c.Wait && !ended(j) {
		s.waiting = append(s.waiting, w)
		return
	}
	s.answer(w, j)
}

// ended reports whether whoever waits for a job, or gave it, should hear of it.
func ended(j domain.Job) bool { return j.Over() || j.State == domain.JobStuck }

func (s *jobService) answer(w jobWait, j domain.Job) {
	if ended(j) && !j.Heard && w.from != 0 && w.from == j.Giver.Pane {
		s.jobs.Hear(j.ID, j.Since)
		s.changed = true
	}
	w.reply(domain.Result{Jobs: s.shown(j)})
}

func (s *jobService) unfollow(client domain.ClientID) {
	s.waiting = slices.DeleteFunc(s.waiting, func(w jobWait) bool { return w.client == client })
}

func (s *jobService) stop() {
	for _, w := range s.waiting {
		w.reply(domain.Result{Err: errStopped})
	}
	s.waiting = nil
}

func (s *jobService) forget(pane domain.PaneID) {
	s.list() // the last chance to see what the window was called
	s.jobs.Closed(pane, s.now())
	delete(s.first, pane)
	delete(s.typing, pane)
	delete(s.typed, pane)
	delete(s.gone, pane)
	delete(s.rested, pane)
	s.changed = true
}

func (s *jobService) takeChanged() bool {
	changed := s.changed
	s.changed = false
	return changed
}

// maxJobText bounds what clients are sent of each task and report. floe job
// show prints all of it.
const maxJobText = 2000

// news returns what clients are to be told of the jobs, if that changed.
func (s *jobService) news() (jobs []domain.Job, changed bool) {
	jobs = s.list()
	for i := range jobs {
		jobs[i].Task = cutShort(jobs[i].Task)
		jobs[i].Report = cutShort(jobs[i].Report)
	}
	if slices.EqualFunc(jobs, s.sent, domain.Job.Equal) {
		return nil, false
	}
	s.sent = jobs
	return jobs, true
}

func cutShort(s string) string {
	if len(s) <= maxJobText {
		return s
	}
	if r := []rune(s); len(r) > maxJobText {
		return string(r[:maxJobText-1]) + "…"
	}
	return s
}

func (s *jobService) due() <-chan time.Time { return s.timer }

// tick leaves it to the next refresh to look.
func (s *jobService) tick() { s.timer = nil }

func (s *jobService) wake(at time.Time) {
	if s.timer == nil || at.Before(s.timerAt) {
		s.timer, s.timerAt = s.after(at.Sub(s.now())), at
	}
}

// refresh acts on what the windows show now.
func (s *jobService) refresh() {
	// Whoever started an agent meant this to come before any job.
	for pane := range s.first {
		s.handFirst(pane)
	}
	if !s.jobs.Open() && len(s.waiting) == 0 {
		return
	}
	for _, j := range s.jobs.List() {
		switch j.State {
		case domain.JobWorking:
			s.mind(j)
		case domain.JobStuck:
			s.watchHelp(j)
		}
	}
	// Those that wait for a job hear of it before floe would type it to them.
	s.waiting = slices.DeleteFunc(s.waiting, func(w jobWait) bool {
		j, ok := s.jobs.Job(w.job)
		switch {
		case !ok:
			w.reply(domain.Result{Err: domain.ErrJobDropped})
		case ended(j):
			s.answer(w, j)
		default:
			return false
		}
		return true
	})
	seen := make(map[domain.PaneID]bool)
	for _, j := range s.jobs.List() {
		if pane := j.Giver.Pane; pane != 0 && !j.Heard && ended(j) && !seen[pane] {
			seen[pane] = true
			s.tell(pane)
		}
		if pane := j.Agent.Pane; pane != 0 && j.State == domain.JobWaiting {
			s.hand(pane)
		}
	}
}

// mind follows the agent that works on a job.
func (s *jobService) mind(j domain.Job) {
	pane, now := j.Agent.Pane, s.now()
	w, ok := s.server.WindowOfPane(pane)
	if !ok {
		return
	}
	if w.Agent.State == domain.AgentNone {
		// A new conversation can take an agent away for a moment.
		since, ok := s.gone[pane]
		if !ok {
			since = now
			s.gone[pane] = now
		}
		if at := since.Add(jobGrace); now.Before(at) {
			s.wake(at)
			return
		}
		s.end(j, "its agent exited")
		return
	}
	delete(s.gone, pane)
	if w.Agent.State != domain.AgentIdle || s.typing[pane] {
		return
	}
	since, afresh := w.Agent.Since, true
	if typed := s.typed[pane]; typed.After(since) {
		since, afresh = typed, false
	}
	interrupted := afresh && s.agents.interrupted(pane)
	if afresh && w.Agent.Failed {
		s.end(j, "its turn failed: "+cmp.Or(w.Agent.Message, "it did not say why"))
		return
	}
	at := since.Add(jobGrace)
	if interrupted {
		at = since.Add(interruptedGrace)
	}
	if now.Before(at) {
		s.wake(at)
		return
	}
	switch {
	case interrupted:
		s.end(j, "it was interrupted")
	case j.Reminded && s.agents.waits(pane):
		// It knows that the job is open, and its next turn shows when it is back.
	case j.Reminded:
		s.end(j, "its agent came to rest without saying that it is done")
	case s.free(w):
		s.send(pane, s.jobs.Reminder(j), func() { s.jobs.Remind(j.ID) }, nil)
	}
}

func (s *jobService) end(j domain.Job, why string) {
	s.jobs.Stop(j.ID, why, s.now())
	delete(s.gone, j.Agent.Pane)
	s.changed = true
}

// watchHelp takes a stuck job up again once its agent, having come to rest,
// works again.
func (s *jobService) watchHelp(j domain.Job) {
	pane := j.Agent.Pane
	w, ok := s.server.WindowOfPane(pane)
	switch {
	case !ok:
	case w.Agent.State == domain.AgentIdle:
		s.rested[pane] = j.ID
	// While floe is about to type, that can be the next job.
	case w.Agent.State == domain.AgentWorking && s.rested[pane] == j.ID && !s.typing[pane]:
		delete(s.rested, pane)
		if s.jobs.Resume(j.ID, s.now()) {
			s.changed = true
		}
	}
}

// free reports whether floe may type into an agent on its own account: it
// rests, nothing that floe typed is still to be taken in, and nobody seems to be
// writing to it. If only time is missing, it sees to it that floe looks again.
func (s *jobService) free(w domain.WindowInfo) bool {
	now := s.now()
	if w.Agent.State != domain.AgentIdle || s.typing[w.Pane] {
		return false
	}
	var from time.Time
	if typed, ok := s.typed[w.Pane]; ok && !w.Agent.Since.After(typed) {
		from = typed.Add(jobGrace)
	}
	if keyed := s.activity.keyed[w.Pane]; keyed.After(w.Agent.Since) && keyed.After(s.typed[w.Pane]) {
		if at := keyed.Add(draftGrace); at.After(from) {
			from = at
		}
	}
	// A draft from while the agent worked is as fresh to its writer as the rest.
	if drafted := s.activity.drafted[w.Pane]; drafted.After(s.typed[w.Pane]) && w.Agent.Since.After(drafted) {
		if at := w.Agent.Since.Add(draftGrace); at.After(from) {
			from = at
		}
	}
	if now.Before(from) {
		s.wake(from)
		return false
	}
	return true
}

// promptFirst types what an agent was started for, or keeps it while the agent
// asks something first. The client need not stay for that.
func (s *jobService) promptFirst(client domain.ClientID, c domain.PromptAgent, reply func(domain.Result)) {
	s.prompt(client, c, func(r domain.Result) {
		if errors.Is(r.Err, domain.ErrAgentBlocked) {
			s.first[c.Pane] = c.Text
			r = domain.Result{PromptKept: true}
		}
		reply(r)
	})
}

func (s *jobService) handFirst(pane domain.PaneID) {
	if w, ok := s.server.WindowOfPane(pane); ok && s.free(w) {
		s.send(pane, s.first[pane], func() { delete(s.first, pane) }, nil)
	}
}

func (s *jobService) hand(pane domain.PaneID) {
	j, ok := s.jobs.Next(pane)
	if !ok {
		return
	}
	w, ok := s.server.WindowOfPane(pane)
	if !ok {
		return
	}
	if !w.Agent.Active() {
		if atPrompt, known := s.host.AtPrompt(pane); known && atPrompt {
			s.end(j, "no agent is running in its window")
		}
		return
	}
	if !s.free(w) {
		return
	}
	s.list() // so that it says what the windows are called now
	j, _ = s.jobs.Job(j.ID)
	s.send(pane, s.jobs.Brief(j), func() { s.jobs.Begin(j.ID, s.now()) }, func(err error) {
		if errors.Is(err, errNoAgentRunning) {
			s.end(j, "no agent is running in its window")
		}
	})
}

func (s *jobService) tell(pane domain.PaneID) {
	w, ok := s.server.WindowOfPane(pane)
	if !ok || !s.free(w) {
		return
	}
	s.list()
	news := s.jobs.News(pane)
	s.send(pane, s.jobs.Tidings(pane, news), func() {
		for _, j := range news {
			s.jobs.Hear(j.ID, j.Since)
		}
	}, nil)
}

// send types text into an agent, for which it may have to wait. What fails is
// tried again after a while, if there is still reason to.
func (s *jobService) send(pane domain.PaneID, text string, typed func(), failed func(error)) {
	s.typing[pane] = true
	s.prompt(0, domain.PromptAgent{Pane: pane, Text: text}, func(r domain.Result) {
		delete(s.typing, pane)
		if errors.Is(r.Err, errWindowGone) || errors.Is(r.Err, errStopped) {
			return
		}
		s.typed[pane] = s.now()
		s.changed = true
		s.wake(s.now().Add(jobGrace))
		switch {
		case r.Err == nil:
			typed()
		case failed != nil:
			failed(r.Err)
		}
	})
}

// waits reports whether the agent shown in a pane rests only until something
// that it left running ends.
func (a *agentService) waits(pane domain.PaneID) bool {
	lead := a.lead(pane)
	return lead != "" && a.life.life.Waits(lead)
}

// interrupted reports whether the last turn of the agent shown in a pane was
// cut short by someone.
func (a *agentService) interrupted(pane domain.PaneID) bool {
	lead := a.lead(pane)
	if lead == "" {
		return false
	}
	known, ok := a.life.life.Agent(lead)
	return ok && known.Execution.Turn.State == agent.Interrupted
}
