package service

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/heard"
)

// jobService carries out what domain.Jobs decide. It tells them how their agents get on,
// does what they want done, and says what came of that. It goes only by what any agent's
// window shows, and by what agents say with floe task.
type jobService struct {
	server *domain.Server
	host   PaneHost
	agents *agentService
	driver *driverService
	checks *checkService
	trees  *treeService
	// questions says which of what agents ask their leaders are to be told.
	questions *questionService
	now       func() time.Time
	after     func(time.Duration) <-chan time.Time
	roll      func() float64
	// open opens a window on the page of a job, in the session of the pane beside or else the
	// one called session.
	open func(job domain.JobID, beside domain.PaneID, session string, c domain.CreateWindow) (domain.WindowInfo, error)
	// reviewers are the panes of the windows that floe opened for the agents that review tasks.
	reviewers map[domain.PaneID]bool
	// returned is persistenceService's.
	returned func(domain.PaneID) domain.Return
	// sandbox is the one that what the agent in a pane says may come from, or 0.
	sandbox func(domain.PaneID) heard.Sandbox

	// trials and asks are the checks and the requests to git that floe runs itself for a
	// job in a sandbox before that begins. Each is told what came of it, in place of the jobs.
	trials map[domain.CheckID]trial
	asks   map[domain.CheckID]func(domain.TreeResult)

	jobs domain.Jobs
	// failed is the last turn of the agent in each pane that counted as failed.
	failed map[domain.PaneID]failedTurn
	// gone is since when a pane with a task shows no agent.
	gone map[domain.PaneID]time.Time
	// rested is the stuck task that the agent in each pane has come to rest since.
	rested  map[domain.PaneID]domain.TaskID
	waiting []jobWait
	changed bool
	// stood is what takeStanding last returned news of.
	stood []standing
	// sent is what clients were last told.
	sent    []domain.Job
	timer   <-chan time.Time
	timerAt time.Time
}

type trial struct {
	check domain.Check
	ended func(domain.CheckEnd)
}

type jobWait struct {
	client domain.ClientID
	// job is what is waited for, or task if that is 0.
	job   domain.JobID
	task  domain.TaskID
	from  domain.PaneID
	reply func(domain.Result)
}

func newJobService(server *domain.Server, host PaneHost, agents *agentService, driver *driverService, checks *checkService, trees *treeService, now func() time.Time, after func(time.Duration) <-chan time.Time, roll func() float64) *jobService {
	s := &jobService{
		server: server, host: host, agents: agents, driver: driver, checks: checks, trees: trees, now: now, after: after, roll: roll,
		failed: make(map[domain.PaneID]failedTurn),
		gone:   make(map[domain.PaneID]time.Time), rested: make(map[domain.PaneID]domain.TaskID),
		reviewers: make(map[domain.PaneID]bool),
		trials:    make(map[domain.CheckID]trial), asks: make(map[domain.CheckID]func(domain.TreeResult)),
	}
	s.questions = newQuestionService(server, agents, &s.jobs, now, s.wake)
	return s
}

// restore goes on with saved jobs. An agent whose conversation is brought back can still
// finish its task.
func (s *jobService) restore(saved []domain.Job) {
	if len(saved) > 0 {
		s.begin(saved, func() []domain.Party { return s.jobs.Restore(saved, s.now()) })
	}
}

// takeOver goes on with the jobs of another server, whose agents run on.
func (s *jobService) takeOver(held domain.HeldJobs) {
	s.begin(held.Jobs, func() []domain.Party { return s.jobs.TakeOver(held, s.now()) })
	for job, env := range held.Envs {
		s.checks.applied(job, env)
	}
	s.agents.awaited = s.jobs.Awaited()
}

// begin finds the windows of jobs again by their numbers, and closes those of the
// reviewers that take returns.
func (s *jobService) begin(saved []domain.Job, take func() []domain.Party) {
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
		}
	}
	for _, reviewer := range take() {
		if pane := panes[place{reviewer.Session, reviewer.Window}]; pane != 0 {
			s.host.Kill(pane)
		}
	}
	s.changed = true
}

func partyOf(w domain.WindowInfo) domain.Party {
	name := w.Label
	if !name.Any() {
		name = heard.Outside(cmp.Or(w.Agent.Kind, w.Target()))
	}
	return domain.Party{Pane: w.Pane, Name: name, Session: w.SessionName, Window: w.Window}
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
	for k := range jobs {
		jobs[k].MarkQueued(s.checks.waits)
		j := jobs[k]
		for i := range j.Tasks {
			// Without a window there is no agent either.
			w, _ := s.server.WindowOfPane(j.Tasks[i].Agent.Pane)
			j.Tasks[i] = s.jobs.Shown(j.Tasks[i], w.Agent)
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
	job = s.shown(job)[0]
	if i := slices.IndexFunc(job.Tasks, func(o domain.Task) bool { return o.ID == t.ID }); i >= 0 {
		t = job.Tasks[i]
	}
	return domain.Result{Task: &t, Jobs: []domain.Job{job}}
}

// endInside is an EndTask that came by the gate of a window. What comes by floe's own socket is
// from outside, whatever else speaks in that window, unless floe opened it in a sandbox.
type endInside struct{ domain.EndTask }

func (s *jobService) end(c domain.EndTask, from heard.Sandbox) (domain.Task, error) {
	delete(s.rested, c.From)
	delete(s.gone, c.From)
	t, err := s.jobs.Finish(c.From, c.Name, c.State, heard.From(from, c.Report), s.now())
	if err == nil {
		s.questions.end(c.From, t.ID)
	}
	return t, err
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
		return one(s.end(c, s.jobs.SandboxOf(c.From)))
	case endInside:
		return one(s.end(c.EndTask, s.sandbox(c.From)))
	case domain.ReviewTask:
		// A finding that is refused is kept too, as one that did not count.
		s.changed = true
		return one(s.jobs.Review(c.From, c.Verdict, s.now()))
	case domain.DropTask:
		return one(s.jobs.Drop(c.Name, s.giver(c.From), s.now()))
	case domain.DropJob:
		s.list() // brings the names up to date
		j, t, err := s.jobs.DropEither(c.Name, s.giver(c.From), s.now())
		if t != nil {
			return one(*t, err)
		}
		if err != nil {
			return domain.Result{Err: err}
		}
		s.changed = true
		return domain.Result{Jobs: []domain.Job{j}}
	case domain.PauseJob:
		return s.switched(s.jobs.PauseJob, c.Name, c.From)
	case domain.ResumeJob:
		return s.switched(s.jobs.ResumeJob, c.Name, c.From)
	}
	return domain.Result{Jobs: s.shown(s.list()...)}
}

// switched pauses or resumes a job.
func (s *jobService) switched(to func(string, domain.Party, time.Time) (domain.Job, error), name string, from domain.PaneID) domain.Result {
	s.list() // brings the names up to date
	j, err := to(name, s.giver(from), s.now())
	if err != nil {
		return domain.Result{Err: err}
	}
	s.changed = true
	return domain.Result{Jobs: s.shown(j)}
}

// mixes refuses a task that someone in a sandbox gives across its line: floe types nothing
// that comes from a sandbox into a window that is not in it. Its gate refuses that already,
// and this holds whatever the task came by.
func (s *jobService) mixes(giver domain.Party, to domain.WindowInfo) error {
	source := s.sandbox(giver.Pane)
	if giver.IsUser() || source == heard.Nowhere || s.jobs.SandboxOf != nil && s.jobs.SandboxOf(to.Pane) == source {
		return nil
	}
	return fmt.Errorf("%s is not a window that floe opened in your sandbox, and floe types nothing that comes from a sandbox anywhere else. Give the task to an agent in a window that you opened from here", to.Target())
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
	// Its folder is where a check that it takes over from an older one is to run. From a
	// sandbox it could be that of a job outside, whose worktree git would then look into.
	dir := w.Agent.Path.Or(heard.Nowhere, "")
	// What a sandbox gives, or whoever is in one works on, is never checked outside it.
	inside := s.sandbox(c.From) != 0
	if err := s.mixes(giver, w); err != nil {
		return domain.Task{}, err
	}
	t, err := s.jobs.Give(domain.Task{Name: c.Name, Prompt: c.Prompt, Agent: partyOf(w), Dir: dir, Inside: inside, Sandbox: inside || s.sandbox(c.Pane) != 0}, giver, c.After, s.now())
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
	if err != nil {
		reply(domain.Result{Err: err})
		return
	}
	w := jobWait{client: client, job: j.ID, from: c.From, reply: reply}
	if t != nil {
		w.task = t.ID
	}
	s.await(w, c.Wait)
}

// await answers at once, or if until is set as soon as what w is about has ended.
func (s *jobService) await(w jobWait, until bool) {
	if !s.answer(w, !until) {
		s.waiting = append(s.waiting, w)
	}
}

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
	case !now && !t.Ended() && !s.jobs.Paused(t):
		return false
	}
	s.changed = s.jobs.Reported(t, w.from) || s.changed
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
	asked := domain.EndsWait(s.questions.of(w.from, true), s.questions.of(w.from, false), w.task, w.job)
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
		s.changed = s.jobs.ReportedAll(j, w.from) || s.changed
	}
	w.reply(domain.Result{Jobs: s.shown(j)})
	return true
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
	delete(s.failed, pane)
	delete(s.gone, pane)
	delete(s.rested, pane)
	delete(s.reviewers, pane)
	s.changed = true
}

// answered keeps, with the job, that an agent answered what the agent of one of its tasks
// asked, in place of the user. Only floe agent answer tells floe of an answer: what an
// agent types into another's window is not known to be one.
func (s *jobService) answered(c domain.AnswerAgent, q heard.Heard[*domain.Question]) {
	by, ok := s.server.WindowOfPane(c.From)
	if !ok {
		return
	}
	task := s.jobs.AskedFor(c.Pane, s.questions.taskOf(c.Pane))
	if s.jobs.Answered(task, partyOf(by), q, c.Answers, s.now()) {
		s.changed = true
	}
}

// standing is what of a task, or of a job if that has no task, is not to be lost in a crash.
type standing struct {
	job      domain.JobID
	paused   domain.JobState
	task     domain.TaskID
	state    domain.TaskState
	revivals int
}

// takeStanding reports whether any task or job came to another state since it was last asked.
func (s *jobService) takeStanding() bool {
	var now []standing
	for _, j := range s.jobs.List() {
		now = append(now, standing{job: j.ID, paused: j.State})
		for _, t := range j.Tasks {
			now = append(now, standing{job: j.ID, task: t.ID, state: t.State, revivals: t.Revivals})
		}
	}
	changed := !slices.Equal(now, s.stood)
	s.stood = now
	return changed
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
		if t, ok := s.trials[end.ID]; ok {
			delete(s.trials, end.ID)
			t.ended(end)
			continue
		}
		if s.jobs.Checked(end, s.now()) {
			s.changed = true
		}
	}
}

// treed takes in what git said of the worktrees of tasks.
func (s *jobService) treed() {
	for _, r := range s.trees.take() {
		if told, ok := s.asks[r.ID]; ok {
			delete(s.asks, r.ID)
			told(r)
			continue
		}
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
		jobs[i].MarkQueued(s.checks.waits) // on criteria of its own
		for k := range jobs[i].Criteria {
			c := &jobs[i].Criteria[k]
			c.Failure.Output = c.Failure.Output.Trimmed(endOf)
		}
		jobs[i].Decisions = slices.Clone(jobs[i].Decisions)
		for k, d := range jobs[i].Decisions {
			jobs[i].Decisions[k] = cutShort(d)
		}
		for k := range jobs[i].Tasks {
			t := &jobs[i].Tasks[k]
			t.Prompt, t.Filed, t.Report = cutShort(t.Prompt), "", t.Report.Trimmed(cutShort)
			t.Failure.Output = t.Failure.Output.Trimmed(endOf)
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
	n, last := 0, 0
	for i := range s {
		switch n++; n {
		case maxTaskText:
			last = i
		case maxTaskText + 1:
			return s[:last] + "…"
		}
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
	for _, id := range slices.Sorted(maps.Keys(s.trials)) {
		checks = append(checks, s.trials[id].check)
	}
	queued := s.checks.keepTo(checks, s.jobs.Has)
	s.trees.keepTo(s.jobs.ToScope(), func(id domain.TaskID) bool {
		t, ok := s.jobs.Task(id)
		return ok && t.State == domain.TaskWaiting && !s.jobs.Paused(t)
	})
	s.changed = s.changed || begun || queued
	s.reviews()
	// Whoever started an agent meant this to come before any task.
	s.driver.handFirst()
	if !s.jobs.Open() && len(s.waiting) == 0 && len(s.trials) == 0 {
		if s.questions.route(); !s.questions.any() {
			return
		}
	}
	s.noteAgents()
	s.see(s.jobs.LostLeaders())
	s.see(s.jobs.AtWork())
	s.questions.route()
	// Those that wait for one hear of it before floe would type it to them.
	s.waiting = slices.DeleteFunc(s.waiting, func(w jobWait) bool { return s.answer(w, false) })
	s.see(s.jobs.ToSpeakTo(func(leader domain.PaneID) bool { return len(s.questions.of(leader, true)) > 0 }))
}

// noteAgents notes of the agents of all tasks, also those of paused jobs, what does not show
// any more later: that one is there, once it has exited, and that the one of a stuck task has
// rested, once it works again.
func (s *jobService) noteAgents() {
	for _, t := range s.jobs.Tasks() {
		w, ok := s.server.WindowOfPane(t.Agent.Pane)
		if !ok || w.Agent.State == domain.AgentNone {
			continue
		}
		s.jobs.AgentSeen(w.Pane)
		if t.State == domain.TaskStuck && w.Agent.State == domain.AgentIdle {
			s.rested[w.Pane] = t.ID
		}
	}
}

// see has the jobs decide about each of these agents, and does what they say. It looks at an
// agent only once all is done about those before it, as one agent can have to do with more
// than one task: what was typed for the first keeps floe from typing for the next.
func (s *jobService) see(matters []domain.Matter) {
	for _, m := range matters {
		s.act(s.jobs.Decide(m, s.view(m), s.now()))
	}
}

// view sums up how an agent gets on.
func (s *jobService) view(m domain.Matter) domain.AgentView {
	w, ok := s.server.WindowOfPane(m.Pane)
	if !ok {
		return domain.AgentView{Closed: true}
	}
	if m.Role == domain.Worker {
		// Its window can say that it is at work while its task has yet to deal with its rest.
		w = s.agents.actual(w)
	}
	a := w.Agent
	v := domain.AgentView{
		State: a.State, Since: a.Since,
		TypedAt: s.driver.lastTyped(m.Pane), Typing: s.driver.isTyping(m.Pane), Drafted: s.driver.drafted(m.Pane),
		Turn: domain.TurnView{Failed: a.Failed},
	}
	if s.returned != nil {
		v.Return = s.returned(m.Pane)
	}
	v.OpenFrom, v.Open = s.driver.openFrom(w)
	if !a.Active() {
		atPrompt, known := s.host.AtPrompt(m.Pane)
		v.Exited = known && atPrompt
	}
	switch m.Role {
	case domain.Worker:
		v.AbsentSince = s.absentSince(w)
		v.Waits = s.agents.waits(m.Pane)
		v.Turn = s.turnOf(w)
	case domain.StuckWorker:
		v.Rested = s.rested[m.Pane] == m.Task
	}
	return v
}

// absentSince is since when the agent that works on a task does not show, or zero if it does.
func (s *jobService) absentSince(w domain.WindowInfo) time.Time {
	if w.Agent.Active() {
		delete(s.gone, w.Pane)
		return time.Time{}
	}
	if _, ok := s.gone[w.Pane]; !ok {
		s.gone[w.Pane] = s.now()
	}
	return s.gone[w.Pane]
}

// turnOf sums up the last turn of the agent that works on a task.
func (s *jobService) turnOf(w domain.WindowInfo) domain.TurnView {
	a, now := w.Agent, s.agents.turn(w.Pane)
	failed, known := s.failed[w.Pane]
	v := domain.TurnView{
		// Not by when it began, as the turn that floe asked for can be over by the time it
		// is heard of.
		Heeds:  now.id != s.driver.turnBefore(w.Pane),
		Failed: a.Failed, Interrupted: s.agents.interrupted(w.Pane),
		Failure: domain.TurnFailure{Why: a.Message, Kind: a.Failure, Resets: a.Resets, At: a.Since, Counted: now.id == failed.id},
	}
	switch {
	case !failed.sameAgent(now):
		v.SinceFailure = domain.Replaced
	case now.id == failed.id:
		if known {
			s.failed[w.Pane] = failedTurn{agentTurn: now, at: failed.at} // it may have told its conversation only now
		}
	case s.driver.wroteSince(w.Pane, failed.at):
		v.SinceFailure = domain.WentOnAsked
	default:
		v.SinceFailure = domain.WentOnAlone
	}
	return v
}

// act does what the jobs decided, and tells them what came of it.
func (s *jobService) act(actions []domain.Action) {
	for _, a := range actions {
		s.carryOut(a)
	}
}

func (s *jobService) carryOut(a domain.Action) {
	t, _ := s.jobs.Task(a.Task)
	switch a.Kind {
	case domain.ActLook:
		s.wake(a.At)
		return
	case domain.ActTell:
		s.tell(a.Pane)
		return
	case domain.ActHand:
		s.hand(a, t)
		return
	case domain.ActOpenReviewer:
		s.openReviewer(t)
		return
	case domain.ActStop:
		s.jobs.Stop(t.ID, a.Why, s.now())
		delete(s.gone, t.Agent.Pane)
	case domain.ActTurnFailed:
		next := s.jobs.TurnFailed(t.ID, a.Failure, s.roll(), s.now())
		s.failed[t.Agent.Pane] = failedTurn{agentTurn: s.agents.turn(t.Agent.Pane), at: a.Failure.At}
		s.act(next)
	case domain.ActWentWell:
		s.jobs.TurnWentWell(t.ID)
	case domain.ActWentOn:
		s.jobs.Retried(t.ID)
	case domain.ActCallOff:
		s.jobs.CallOffRetry(t.ID)
	case domain.ActResume:
		delete(s.rested, t.Agent.Pane)
		if !s.jobs.Resume(t.ID, s.now()) {
			return
		}
	case domain.ActStartAgent:
		s.driver.enter(t.Agent.Pane, s.jobs.StartLine(t))
		s.revived(a, t)
	case domain.ActAgentBack, domain.ActTakeAnew:
		s.revived(a, t)
	case domain.ActLeaderBack, domain.ActLoseLeader:
		s.jobs.LeaderSought(a.Pane, a.Kind == domain.ActLeaderBack)
	case domain.ActKeepReviewer:
		s.jobs.ReviewerKept(t.ID, s.now())
	case domain.ActLoseReviewer:
		s.jobs.ReviewerFailed(t.ID, a.Why, a.Again, s.now())
	default:
		s.say(a)
		return
	}
	s.changed = true
}

// revived says that a task was brought back, and does what comes after that.
func (s *jobService) revived(a domain.Action, t domain.Task) {
	s.jobs.Revived(t.ID, a.Kind, s.now())
	if t.State == domain.TaskWorking {
		s.see([]domain.Matter{{Role: domain.Worker, Pane: t.Agent.Pane, Task: t.ID}})
	} else {
		s.see([]domain.Matter{{Role: domain.NextWorker, Pane: t.Agent.Pane}})
	}
}

func (s *jobService) hand(a domain.Action, t domain.Task) {
	// Only now, so that the commit it begins from is the one that its agent finds.
	if t.Unbased() && !s.trees.ground(t, s.jobs.BaseRequest) {
		return
	}
	s.list() // so that it says what the windows are called now
	s.say(a)
}

// say types what an action has floe say about a task.
func (s *jobService) say(a domain.Action) {
	m, ok := s.jobs.Message(a)
	if !ok {
		return
	}
	s.driver.sendWhile(func() bool { return s.jobs.Stands(m) }, m.Pane, m.Text, func() { s.jobs.Said(m, s.now()) }, func(err error) {
		why := domain.NotNow
		switch {
		case errors.Is(err, errNoAgentRunning):
			why = domain.NotThere
		case errors.Is(err, errReplaced):
			why = domain.NotTheSame
		}
		s.act(s.jobs.Unsaid(m, why))
	})
}

func (s *jobService) tell(pane domain.PaneID) {
	s.list()
	if cut := s.jobs.Recovered(pane); len(cut) > 0 {
		// What else there is comes in the next round.
		still := func() bool { return s.jobs.ToTell(nil, cut) }
		s.driver.sendWhile(still, pane, s.jobs.RestartNews(cut), func() { s.jobs.HeardOfRestart(cut) }, nil)
		return
	}
	news, asked, finished := s.jobs.News(pane), s.questions.of(pane, true), s.jobs.Finished(pane)
	// Without the reason the rest is told in the next round.
	still := func() bool { return s.questions.still(pane, asked) && s.jobs.ToTell(news, finished) }
	s.driver.sendWhile(still, pane, s.jobs.Tidings(news, asked, finished, s.now()), func() {
		s.questions.tell(pane, asked)
		s.jobs.HeardOf(news, finished)
	}, nil)
}

// failedTurn is a turn that failed, and since when that shows.
type failedTurn struct {
	agentTurn
	at time.Time
}
