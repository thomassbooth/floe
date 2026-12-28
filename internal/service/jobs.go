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
	// taskGrace is how long an agent has to start on what floe typed, to say that
	// its task is done once it rests, or to come back, before floe acts on it.
	taskGrace = 10 * time.Second
	// interruptedGrace is longer, as whoever interrupts an agent most often has
	// something to tell it.
	interruptedGrace = 2 * time.Minute
	// draftGrace is how long floe keeps from typing into an agent after someone
	// typed there and did not send it, as it would send that too.
	draftGrace = 2 * time.Minute
	// retryLook is how late floe can be at most in asking an agent to go on after the
	// machine slept.
	retryLook = time.Minute
)

// jobService hands tasks to agents and minds how they get on, by the rules of
// domain.Jobs. It goes only by what any agent's window shows, and by what agents
// say with floe task.
type jobService struct {
	server   *domain.Server
	host     PaneHost
	agents   *agentService
	activity *activityService
	checks   *checkService
	trees    *treeService
	// questions says which of what agents ask their leaders are to be told.
	questions *questionService
	now       func() time.Time
	after     func(time.Duration) <-chan time.Time
	roll      func() float64
	// prompt is promptService's startIf.
	prompt func(domain.ClientID, domain.PromptAgent, func() error, func(domain.Result))
	// open opens a window on the page of a job, in the session of the pane beside or else the
	// one called session.
	open func(job domain.JobID, beside domain.PaneID, session string, c domain.CreateWindow) (domain.WindowInfo, error)
	// reviewers are the panes of the windows that floe opened for the agents that review tasks.
	reviewers map[domain.PaneID]bool

	jobs domain.Jobs
	// first has what agents were started for, while they ask something before they
	// take it.
	first map[domain.PaneID]string
	// typing has the panes that a prompt of floe's own is held for, typed when each was
	// last sent one, and paused until when floe leaves one alone that did not take it.
	typing map[domain.PaneID]bool
	typed  map[domain.PaneID]time.Time
	paused map[domain.PaneID]time.Time
	// before is the last turn of the agent in each pane when floe last typed there, which
	// says nothing of what came of that, and failed the last that counted as failed.
	before map[domain.PaneID]agent.TurnID
	failed map[domain.PaneID]failedTurn
	// gone is since when a pane with a task shows no agent.
	gone map[domain.PaneID]time.Time
	// restored is when jobs were taken over from an earlier run, or zero.
	restored time.Time
	// rested is the stuck task that the agent in each pane has come to rest since.
	rested  map[domain.PaneID]domain.TaskID
	waiting []jobWait
	changed bool
	// sent is what clients were last told.
	sent    []domain.Job
	timer   <-chan time.Time
	timerAt time.Time
}

type jobWait struct {
	client domain.ClientID
	// job is what is waited for, or task if that is 0.
	job   domain.JobID
	task  domain.TaskID
	from  domain.PaneID
	reply func(domain.Result)
}

func newJobService(server *domain.Server, host PaneHost, agents *agentService, activity *activityService, checks *checkService, trees *treeService, now func() time.Time, after func(time.Duration) <-chan time.Time, roll func() float64) *jobService {
	s := &jobService{
		server: server, host: host, agents: agents, activity: activity, checks: checks, trees: trees, now: now, after: after, roll: roll,
		first: make(map[domain.PaneID]string), typing: make(map[domain.PaneID]bool), typed: make(map[domain.PaneID]time.Time),
		paused: make(map[domain.PaneID]time.Time), before: make(map[domain.PaneID]agent.TurnID), failed: make(map[domain.PaneID]failedTurn),
		gone: make(map[domain.PaneID]time.Time), rested: make(map[domain.PaneID]domain.TaskID),
		reviewers: make(map[domain.PaneID]bool),
	}
	s.questions = newQuestionService(server, agents, &s.jobs, now, s.wake)
	return s
}

// restore finds the windows of saved jobs again by their numbers, so an agent
// whose conversation is brought back can still finish its task.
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
		leader := &saved[i].Leader
		leader.Pane = panes[place{leader.Session, leader.Window}]
		for k := range saved[i].Crew {
			agent := &saved[i].Crew[k]
			agent.Pane = panes[place{agent.Session, agent.Window}]
		}
		for k := range saved[i].Tasks {
			agent := &saved[i].Tasks[k].Agent
			agent.Pane = panes[place{agent.Session, agent.Window}]
			// The checkout that a reviewer worked in is gone, and its review begins anew.
			for _, reviewer := range []domain.Party{saved[i].Tasks[k].Round.Reviewer, saved[i].Tasks[k].Finder} {
				if pane := panes[place{reviewer.Session, reviewer.Window}]; pane != 0 && reviewer.Session != "" {
					s.host.Kill(pane)
				}
			}
		}
	}
	s.restored = s.now()
	s.jobs.Restore(saved, s.restored)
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
	for _, j := range jobs {
		for i := range j.Tasks {
			t := &j.Tasks[i]
			w, ok := s.server.WindowOfPane(t.Agent.Pane)
			// One that waits cannot start either while its agent asks something, unless
			// that is about the task it works on now.
			stalls := ok && (t.State == domain.TaskWorking ||
				t.State == domain.TaskWaiting && !s.jobs.Working(w.Pane))
			t.NeedsYou = stalls && w.Agent.AsksUser()
			t.AsksLeader = stalls && w.Agent.AsksLeader
			t.Quiet = stalls && w.Agent.State == domain.AgentQuiet
		}
	}
	return jobs
}

// aboutTask answers a command about a task, with its job if there still is one.
func (s *jobService) aboutTask(t domain.Task) domain.Result {
	job, ok := s.jobs.Job(t.Job)
	if !ok {
		return domain.Result{Task: &t}
	}
	s.shown(job)
	if i := slices.IndexFunc(job.Tasks, func(o domain.Task) bool { return o.ID == t.ID }); i >= 0 {
		t = job.Tasks[i]
	}
	return domain.Result{Task: &t, Jobs: []domain.Job{job}}
}

func (s *jobService) run(cmd domain.Command) domain.Result {
	one := func(t domain.Task, err error) domain.Result {
		if err != nil {
			return domain.Result{Err: err}
		}
		s.changed = true
		return s.aboutTask(t)
	}
	switch c := cmd.(type) {
	case domain.GiveTask:
		return one(s.give(c))
	case domain.EndTask:
		delete(s.rested, c.From)
		delete(s.gone, c.From)
		t, err := s.jobs.Finish(c.From, c.Name, c.State, c.Report, s.now())
		if err == nil {
			s.questions.end(c.From, t.ID)
		}
		return one(t, err)
	case domain.ReviewTask:
		// A finding that is refused is kept too, as one that did not count.
		s.changed = true
		return one(s.jobs.Review(c.From, c.Verdict, s.now()))
	case domain.DropTask:
		return one(s.jobs.Drop(c.Name, s.giver(c.From), s.now()))
	case domain.DropJob:
		s.list() // brings the names up to date
		from := s.giver(c.From)
		if _, t, _ := s.jobs.FindEither(c.Name, from.Pane); t != nil {
			return one(s.jobs.Drop(c.Name, from, s.now()))
		}
		j, err := s.jobs.DropJob(c.Name, from)
		if err != nil {
			return domain.Result{Err: err}
		}
		s.changed = true
		return domain.Result{Jobs: []domain.Job{j}}
	}
	return domain.Result{Jobs: s.shown(s.list()...)}
}

func (s *jobService) give(c domain.GiveTask) (domain.Task, error) {
	w, ok := s.server.WindowOfPane(c.Pane)
	if !ok {
		return domain.Task{}, errWindowGone
	}
	// One that has only just been started may not have been noticed yet.
	if atPrompt, known := s.host.AtPrompt(c.Pane); !w.Agent.Active() && known && atPrompt {
		return domain.Task{}, errNoAgentRunning
	}
	giver := s.giver(c.From)
	if !giver.IsUser() && giver.Pane != c.Pane {
		if err := s.server.MayWorkFor(c.Pane, giver.Pane); err != nil {
			return domain.Task{}, err
		}
	}
	// Its folder is where a check that it takes over from an older one is to run.
	t, err := s.jobs.Give(domain.Task{Name: c.Name, Prompt: c.Prompt, Agent: partyOf(w), Dir: w.Agent.Path}, giver, c.After, s.now())
	if err == nil && !giver.IsUser() {
		s.server.Assign(c.Pane, giver.Pane)
	}
	return t, err
}

func (s *jobService) show(client domain.ClientID, c domain.ShowTask, reply func(domain.Result)) {
	s.list() // brings the names up to date
	t, err := s.jobs.Find(c.Name, c.From)
	if err != nil {
		reply(domain.Result{Err: err})
		return
	}
	s.await(jobWait{client: client, task: t.ID, from: c.From, reply: reply}, c.Wait)
}

func (s *jobService) showJob(client domain.ClientID, c domain.ShowJob, reply func(domain.Result)) {
	s.list()
	j, t, err := s.jobs.FindEither(c.Name, c.From)
	if t != nil {
		s.show(client, domain.ShowTask(c), reply)
		return
	}
	if err != nil {
		reply(domain.Result{Err: err})
		return
	}
	s.await(jobWait{client: client, job: j.ID, from: c.From, reply: reply}, c.Wait)
}

// await answers at once, or if until is set as soon as what w is about has ended.
func (s *jobService) await(w jobWait, until bool) {
	if !s.answer(w, !until) {
		s.waiting = append(s.waiting, w)
	}
}

// ended reports whether whoever waits for a task, or gave it, should hear of it.
func ended(t domain.Task) bool { return t.Over() || t.State == domain.TaskStuck }

// answer replies to w if what it is about has ended or is gone, or in any case with
// now set, and reports whether it did.
func (s *jobService) answer(w jobWait, now bool) bool {
	return s.answerEnded(w, now) || s.askWaiting(w)
}

func (s *jobService) answerEnded(w jobWait, now bool) bool {
	if w.job != 0 {
		return s.answerJob(w, now)
	}
	t, ok := s.jobs.Task(w.task)
	switch {
	case !ok:
		w.reply(domain.Result{Err: domain.ErrTaskDropped})
		return true
	case !now && !ended(t):
		return false
	}
	s.heard(w, t)
	w.reply(s.aboutTask(t))
	return true
}

// askWaiting ends the wait of a leader that is asked something, which can take for ever
// otherwise: the leader hears of a question only once it rests.
func (s *jobService) askWaiting(w jobWait) bool {
	if w.from == 0 || !s.questions.any() {
		return false
	}
	s.list() // so that it says what the windows are called now
	asked := s.questions.of(w.from, true)
	if len(asked) == 0 {
		asked = slices.DeleteFunc(s.questions.of(w.from, false), func(a domain.Asked) bool {
			return a.Task.ID != w.task && a.Task.Job != w.job
		})
	}
	if len(asked) == 0 {
		return false
	}
	s.questions.tell(w.from, asked)
	w.reply(domain.Result{Asked: s.jobs.Ask(asked)})
	return true
}

func (s *jobService) answerJob(w jobWait, now bool) bool {
	j, ok := s.jobs.Job(w.job)
	switch {
	case !ok:
		w.reply(domain.Result{Err: domain.ErrJobDropped})
		return true
	case !now && !j.Ended():
		return false
	case !now:
		// Only whoever waited is shown the reports of all tasks.
		for _, t := range j.Tasks {
			s.heard(w, t)
		}
		if w.from != 0 && w.from == j.Leader.Pane {
			s.jobs.Tell(j)
			s.changed = true
		}
	}
	w.reply(domain.Result{Jobs: s.shown(j)})
	return true
}

// heard notes that the leader has been told what came of a task, if it is who asked.
func (s *jobService) heard(w jobWait, t domain.Task) {
	if ended(t) && !t.Heard && w.from != 0 && w.from == s.jobs.Leader(t).Pane {
		s.jobs.Hear(t.ID, t.Since)
		s.changed = true
	}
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
	s.questions.forget(pane)
	delete(s.first, pane)
	delete(s.typing, pane)
	delete(s.typed, pane)
	delete(s.paused, pane)
	delete(s.before, pane)
	delete(s.failed, pane)
	delete(s.gone, pane)
	delete(s.rested, pane)
	delete(s.reviewers, pane)
	s.changed = true
}

// answered keeps, with the job, that an agent answered what the agent of one of its tasks
// asked, in place of the user. Only floe agent answer tells floe of an answer: what an
// agent types into another's window is not known to be one.
func (s *jobService) answered(c domain.AnswerAgent, q *domain.Question) {
	task, ok := s.questions.taskOf(c.Pane)
	if !ok {
		// A question of an agent whose task is stuck is the user's too.
		at := slices.IndexFunc(s.jobs.InHand(), func(t domain.Task) bool { return t.Agent.Pane == c.Pane })
		if at < 0 {
			return
		}
		task = s.jobs.InHand()[at].ID
	}
	by, ok := s.server.WindowOfPane(c.From)
	if !ok {
		return
	}
	if s.jobs.Answered(task, partyOf(by), q, c.Answers, s.now()) {
		s.changed = true
	}
}

func (s *jobService) takeChanged() bool {
	changed := s.changed
	s.changed = false
	return changed
}

// maxTaskText bounds what clients are sent of each prompt and report. floe task
// show prints all of it.
const maxTaskText = 2000

// checked takes in what came of the checks that have ended.
func (s *jobService) checked() {
	for _, end := range s.checks.take() {
		if s.jobs.Checked(end, s.now()) {
			s.changed = true
		}
	}
}

// treed takes in what git said of the worktrees of tasks.
func (s *jobService) treed() {
	for _, r := range s.trees.take() {
		switch id, begins := s.trees.begins(r.ID); {
		case begins:
			s.trees.grounded(id, s.jobs.Ground(id, r, s.now()))
			s.changed = true
		case s.jobs.Scoped(r, s.now()), s.jobs.Scratched(r, s.now()):
			s.changed = true
		}
	}
}

// news returns what clients are to be told of the jobs, if that changed.
func (s *jobService) news() (jobs []domain.Job, changed bool) {
	jobs = s.list()
	for i := range jobs {
		jobs[i].Criteria = slices.Clone(jobs[i].Criteria)
		for k := range jobs[i].Criteria {
			c := &jobs[i].Criteria[k]
			c.Failure.Output = endOf(c.Failure.Output)
		}
		jobs[i].Decisions = slices.Clone(jobs[i].Decisions)
		for k, d := range jobs[i].Decisions {
			jobs[i].Decisions[k] = cutShort(d)
		}
		for k := range jobs[i].Tasks {
			t := &jobs[i].Tasks[k]
			t.Prompt, t.Filed, t.Report = cutShort(t.Prompt), "", cutShort(t.Report)
			t.Failure.Output = endOf(t.Failure.Output)
			t.Round.Paths, t.Round.Finding.Command = nil, cutShort(t.Round.Finding.Command)
			t.Reviews.Findings = slices.Clone(t.Reviews.Findings)
			for f := range t.Reviews.Findings {
				finding := &t.Reviews.Findings[f]
				finding.Command, finding.Output = cutShort(finding.Command), endOf(finding.Output)
			}
		}
	}
	if slices.EqualFunc(jobs, s.sent, domain.Job.Equal) {
		return nil, false
	}
	s.sent = jobs
	return jobs, true
}

func cutShort(s string) string {
	if len(s) <= maxTaskText {
		return s
	}
	if r := []rune(s); len(r) > maxTaskText {
		return string(r[:maxTaskText-1]) + "…"
	}
	return s
}

// endOf is cutShort for output, whose end says what went wrong.
func endOf(s string) string {
	if r := []rune(s); len(r) > maxTaskText {
		return "…" + string(r[len(r)-maxTaskText+1:])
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
	checks, begun := s.jobs.ToCheck()
	s.checks.keepTo(checks, s.jobs.Has)
	s.trees.keepTo(s.jobs.ToScope(), func(id domain.TaskID) bool {
		t, ok := s.jobs.Task(id)
		return ok && t.State == domain.TaskWaiting
	})
	s.changed = s.changed || begun
	s.reviews()
	// Whoever started an agent meant this to come before any task.
	for pane := range s.first {
		s.handFirst(pane)
	}
	if !s.jobs.Open() && len(s.waiting) == 0 {
		if s.questions.route(); !s.questions.any() {
			return
		}
	}
	for _, t := range s.jobs.Tasks() {
		switch t.State {
		case domain.TaskWorking:
			s.mind(t)
		case domain.TaskStuck:
			s.watchHelp(t)
		}
	}
	s.questions.route()
	// Those that wait for one hear of it before floe would type it to them.
	s.waiting = slices.DeleteFunc(s.waiting, func(w jobWait) bool { return s.answer(w, false) })
	seen := make(map[domain.PaneID]bool)
	for _, t := range s.jobs.Tasks() {
		if pane := s.jobs.Leader(t).Pane; pane != 0 && !t.Heard && ended(t) && !seen[pane] {
			seen[pane] = true
			s.tell(pane)
		}
		if pane := t.Agent.Pane; pane != 0 && t.State == domain.TaskWaiting {
			s.hand(pane)
		}
	}
	for _, j := range s.jobs.List() {
		if pane := j.Leader.Pane; pane != 0 && !seen[pane] && (len(s.jobs.Finished(pane)) > 0 || len(s.questions.of(pane, true)) > 0) {
			seen[pane] = true
			s.tell(pane)
		}
	}
}

// mind follows the agent that works on a task.
func (s *jobService) mind(t domain.Task) {
	pane, now := t.Agent.Pane, s.now()
	w, ok := s.server.WindowOfPane(pane)
	if !ok {
		return
	}
	w = s.agents.actual(w)
	if w.Agent.State == domain.AgentNone {
		// A new conversation can take an agent away for a moment.
		since, ok := s.gone[pane]
		if !ok {
			since = now
			s.gone[pane] = now
		}
		at := since.Add(taskGrace)
		// After a restart its conversation has yet to be brought back.
		if back := s.restored.Add(interruptedGrace); back.After(at) {
			at = back
		}
		if now.Before(at) {
			s.wake(at)
			return
		}
		s.end(t, "its agent exited")
		return
	}
	delete(s.gone, pane)
	if t.Retrying() {
		if !s.calledOff(t, w) {
			s.retry(t, w)
			return
		}
		t, _ = s.jobs.Task(t.ID)
		if t.State != domain.TaskWorking {
			return
		}
	}
	if w.Agent.State != domain.AgentIdle || s.typing[pane] {
		return
	}
	since := w.Agent.Since
	if typed := s.typed[pane]; typed.After(since) {
		since = typed
	}
	// Not by Since, as the turn that floe asked for can be over by the time it is heard of.
	turn := s.agents.turn(pane)
	afresh := turn.id != s.before[pane]
	interrupted := afresh && s.agents.interrupted(pane)
	counted := turn.id == s.failed[pane].id
	passes := w.Agent.Failure == domain.FailurePassing || w.Agent.Failure == domain.FailureLimited
	switch {
	// One that said it was done and then failed is told that its check failed, unless it
	// has to wait before it can take that in.
	case w.Agent.Failed && afresh && (t.Untold && passes || !t.Untold && !counted):
		s.turnFailed(t, w, turn, counted)
		return
	case !w.Agent.Failed && !interrupted && s.jobs.TurnWentWell(t.ID):
		s.changed = true
	}
	if t.Untold {
		// It rests as it took the task to be done.
		if s.freeFor(t, w) {
			s.sendAbout(t, s.jobs.Setback(t), func() { s.jobs.ToldFailure(t) })
		}
		return
	}
	at := since.Add(taskGrace)
	if interrupted {
		at = since.Add(interruptedGrace)
	}
	if now.Before(at) {
		s.wake(at)
		return
	}
	switch {
	case interrupted:
		s.end(t, "it was interrupted")
	case t.Reminded && s.agents.waits(pane):
		// It knows that the task is open, and its next turn shows when it is back.
	case t.Reminded:
		s.end(t, "its agent came to rest without saying that it is done")
	case s.freeFor(t, w):
		s.sendAbout(t, s.jobs.Reminder(t), func() { s.jobs.Remind(t.ID) })
	}
}

// turnFailed has the task try again later, if that can help, and else stops it.
// counted is set for a turn that took one of its tries already.
func (s *jobService) turnFailed(t domain.Task, w domain.WindowInfo, turn agentTurn, counted bool) {
	a := w.Agent
	s.jobs.TurnFailed(t.ID, domain.TurnFailure{Why: a.Message, Kind: a.Failure, Resets: a.Resets, At: a.Since, Counted: counted}, s.roll(), s.now())
	s.changed = true
	s.failed[w.Pane] = failedTurn{agentTurn: turn, at: a.Since}
	if t, _ = s.jobs.Task(t.ID); t.Retrying() {
		s.wakeToRetry(t)
	}
}

// calledOff reports whether a task no longer waits to be tried again, as its agent has
// gone on since its turn failed or is another one, whose task it is not.
func (s *jobService) calledOff(t domain.Task, w domain.WindowInfo) bool {
	failed, now := s.failed[w.Pane], s.agents.turn(w.Pane)
	switch {
	case !failed.sameAgent(now):
		s.end(t, replaced)
	case now.id == failed.id:
		s.failed[w.Pane] = failedTurn{agentTurn: now, at: failed.at} // it may have told its conversation only now
		return false
	case s.steppedIn(w.Pane):
		s.jobs.CallOffRetry(t.ID)
	default:
		// That it began by itself is no help if it goes on failing.
		s.jobs.Retried(t.ID)
	}
	s.changed = true
	return true
}

// steppedIn reports whether anyone but floe has written to the agent in a pane since the
// turn failed that is to be tried again. Keys that write nothing say nothing of that.
func (s *jobService) steppedIn(pane domain.PaneID) bool {
	wrote := s.activity.wrote[pane]
	return !wrote.Before(s.failed[pane].at) && wrote.After(s.typed[pane])
}

// retry asks an agent whose turn failed to go on, once it is time.
func (s *jobService) retry(t domain.Task, w domain.WindowInfo) {
	if s.now().Round(0).Before(t.RetryAt) {
		s.wakeToRetry(t)
		return
	}
	if !s.freeFor(t, w) {
		return
	}
	s.sendAbout(t, s.jobs.Resumption(t), func() {
		s.jobs.Retried(t.ID)
		if t.Untold {
			s.jobs.ToldFailure(t)
		}
	})
}

// wakeToRetry looks every so often, as a timer stands still while the machine sleeps.
func (s *jobService) wakeToRetry(t domain.Task) {
	now := s.now()
	at := now.Add(retryLook)
	if left := t.RetryAt.Sub(now.Round(0)); left < retryLook {
		at = now.Add(left)
	}
	s.wake(at)
}

func (s *jobService) end(t domain.Task, why string) {
	s.jobs.Stop(t.ID, why, s.now())
	delete(s.gone, t.Agent.Pane)
	s.changed = true
}

// watchHelp takes a stuck task up again once its agent, having come to rest,
// works again.
func (s *jobService) watchHelp(t domain.Task) {
	pane := t.Agent.Pane
	w, ok := s.server.WindowOfPane(pane)
	switch {
	case !ok:
	case w.Agent.State == domain.AgentIdle:
		s.rested[pane] = t.ID
	// While floe is about to type, that can be the next task.
	case w.Agent.State == domain.AgentWorking && s.rested[pane] == t.ID && !s.typing[pane]:
		delete(s.rested, pane)
		if s.jobs.Resume(t.ID, s.now()) {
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
		from = typed.Add(taskGrace)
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
	if paused := s.paused[w.Pane]; paused.After(from) {
		from = paused
	}
	if now.Before(from) {
		s.wake(from)
		return false
	}
	return true
}

// freeFor is free for what floe has to say to the agent about the task it works on. The task
// stops if text that nobody sent is still there by then, as floe would send that along.
func (s *jobService) freeFor(t domain.Task, w domain.WindowInfo) bool {
	if !s.free(w) {
		return false
	}
	if _, drafted := s.activity.drafted[w.Pane]; drafted {
		s.end(t, "text that nobody sent is in its agent's window, so floe typed nothing there")
		return false
	}
	return true
}

// promptFirst types what an agent was started for, or keeps it while the agent
// asks something first. The client need not stay for that.
func (s *jobService) promptFirst(client domain.ClientID, c domain.PromptAgent, reply func(domain.Result)) {
	s.prompt(client, c, nil, func(r domain.Result) {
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
	t, ok := s.jobs.Next(pane)
	if !ok {
		return
	}
	w, ok := s.server.WindowOfPane(pane)
	if !ok {
		return
	}
	if !w.Agent.Active() {
		if atPrompt, known := s.host.AtPrompt(pane); known && atPrompt {
			s.end(t, "no agent is running in its window")
		}
		return
	}
	if !s.free(w) {
		return
	}
	// Only now, so that the commit it begins from is the one that its agent finds.
	if t.Unbased() && !s.trees.ground(t, s.jobs.BaseRequest) {
		return
	}
	s.list() // so that it says what the windows are called now
	t, _ = s.jobs.Task(t.ID)
	s.sendAbout(t, s.jobs.Brief(t), func() { s.jobs.Begin(t.ID, s.now()) })
}

func (s *jobService) tell(pane domain.PaneID) {
	w, ok := s.server.WindowOfPane(pane)
	if !ok || !s.free(w) {
		return
	}
	s.list()
	news, asked, finished := s.jobs.News(pane), s.questions.of(pane, true), s.jobs.Finished(pane)
	// Without the reason the rest is told in the next round.
	still := func() bool { return s.questions.still(pane, asked) }
	s.sendWhile(still, pane, s.jobs.Tidings(news, asked, finished, s.now()), func() {
		s.questions.tell(pane, asked)
		for _, t := range news {
			s.jobs.Hear(t.ID, t.Since)
		}
		for _, j := range finished {
			s.jobs.Tell(j)
		}
	}, nil)
}

var (
	errMoot     = errors.New("there is no reason to type that any more")
	errReplaced = errors.New(replaced)
)

const replaced = "another agent or conversation took the place of its own"

// sendAbout types text about a task into the agent whose it is, unless anything has become
// of the task by the time that the agent can take it. One that waits for its turn can also
// have changed, and is as well done by an agent that took the place of the first.
func (s *jobService) sendAbout(t domain.Task, text string, typed func()) {
	waits := t.State == domain.TaskWaiting
	same := func() bool {
		if waits {
			next, ok := s.jobs.Next(t.Agent.Pane)
			return ok && next.ID == t.ID && s.jobs.Brief(next) == text
		}
		now, ok := s.jobs.Task(t.ID)
		return ok && now.State == t.State && now.Tries == t.Tries && now.RetryAt.Equal(t.RetryAt) &&
			now.Untold == t.Untold && now.Reminded == t.Reminded
	}
	s.sendWhile(same, t.Agent.Pane, text, typed, func(err error) {
		switch {
		case waits && errors.Is(err, errNoAgentRunning):
			s.end(t, "no agent is running in its window")
		case !waits && errors.Is(err, errReplaced) && same():
			s.end(t, replaced)
		}
	})
}

// send types text into an agent, for which it may have to wait. What fails is
// tried again after a while, if there is still reason to.
func (s *jobService) send(pane domain.PaneID, text string, typed func(), failed func(error)) {
	s.sendWhile(func() bool { return true }, pane, text, typed, failed)
}

// sendWhile is send for what is typed only if reason still holds once the agent is ready.
// Nothing is typed if the agent has begun a turn by then or is another one, or if anyone
// has typed there.
func (s *jobService) sendWhile(reason func() bool, pane domain.PaneID, text string, typed func(), failed func(error)) {
	s.typing[pane] = true
	at, keyed := s.agents.turn(pane), s.activity.keyed[pane]
	still := func() error {
		switch now := s.agents.turn(pane); {
		case !reason():
			return errMoot
		case now.id.Execution.Agent != "" && !at.sameAgent(now):
			return errReplaced
		case now.id != at.id, !s.activity.keyed[pane].Equal(keyed):
			return errMoot
		}
		return nil
	}
	s.prompt(0, domain.PromptAgent{Pane: pane, Text: text}, still, func(r domain.Result) {
		delete(s.typing, pane)
		if errors.Is(r.Err, errWindowGone) || errors.Is(r.Err, errStopped) {
			return
		}
		s.changed = true
		s.wake(s.now().Add(taskGrace))
		if r.Err != nil {
			// What made it moot shows by now, so there is nothing to wait for.
			if !errors.Is(r.Err, errMoot) && !errors.Is(r.Err, errReplaced) {
				s.paused[pane] = s.now().Add(taskGrace)
			}
			if failed != nil {
				failed(r.Err)
			}
			return
		}
		s.typed[pane], s.before[pane] = s.now(), at.id
		typed()
	})
}

// failedTurn is a turn that failed, and since when that shows.
type failedTurn struct {
	agentTurn
	at time.Time
}

// agentTurn is a turn of an agent in a conversation, which is "" if it does not tell.
type agentTurn struct {
	id           agent.TurnID
	conversation string
}

// sameAgent reports whether now is a turn of the same agent in the same conversation,
// which it may have told only since.
func (t agentTurn) sameAgent(now agentTurn) bool {
	return now.id.Execution.Agent == t.id.Execution.Agent && (now.conversation == t.conversation || t.conversation == "")
}

// turn is the last one of the agent shown in a pane.
func (a *agentService) turn(pane domain.PaneID) agentTurn {
	lead := a.lead(pane)
	known, _ := a.life.life.Agent(lead)
	return agentTurn{
		id:           agent.TurnID{Execution: agent.ExecutionID{Agent: lead, Number: known.Execution.ID.Number}, Number: known.Execution.Turn.Number},
		conversation: a.life.life.Conversation(lead),
	}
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
