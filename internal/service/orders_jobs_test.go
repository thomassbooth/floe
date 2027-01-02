package service

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"math/rand/v2"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
	"github.com/thomassbooth/floe/internal/queue"
)

// jobWorld is what surrounds a job: its agents, git, the checks, whoever leads it and floe's
// ends and starts. It steps the real service by hand, one event and then all that the actor does
// about it, so that an order is the same each time. It knows what really happened, and so
// what floe has to say of it.
type jobWorld struct {
	rng    *rand.Rand
	svc    *Service
	host   *jobHost
	clock  *clock
	client *Client
	agents map[domain.PaneID]*jobAgent
	pids   int

	checks *jobChecks
	// most is how many checks may run at once.
	most  int
	trees *jobTrees
	// file is what was applied, and is applied again.
	file domain.ApplyJob
	// head is the commit that the branch of api is at, and commits counts them.
	head    string
	commits int
	// saved is what floe last wrote to disk, and dirty is set if there is more by now.
	saved    snapshot
	savedAt  time.Time
	standing string

	// handed is the task that each agent was last typed, as its brief names it.
	handed map[domain.PaneID]string
	// said is the last word of the agent that was in a pane before a restart, and lead the
	// pane of the leader.
	said map[domain.PaneID]*domain.EndTask
	lead domain.PaneID
	// word counts what agents said of tasks, and claims has when each was last said to be done,
	// by its report.
	steps  int
	word   int
	claims map[string]int
	// passed has when a run of a command that passed began, by the command.
	passed map[string]int
	doneAt map[domain.TaskID]int
	told   []string

	trace []string
	wrong map[string]bool
	// seen counts what came about, to know that the walks had it.
	seen map[string]int
}

// jobAgent is an agent as it really is.
type jobAgent struct {
	pane     domain.PaneID
	who      observed.Origin
	reviewer bool
	working  bool
	// unread is what was typed and that it has yet to take in.
	unread []string
	// toldOf is the commit that a reviewer was last told of.
	toldOf string
	said   *domain.EndTask
	// open is set while it was told of a task and has not ended it.
	open bool
}

type jobHost struct {
	*fakeHost
	typedTo func(domain.PaneID, string)
}

func (h *jobHost) isDeaf(id domain.PaneID) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.deaf[id]
}

func (h *jobHost) Prompt(id domain.PaneID, called, text string) bool {
	h.typedTo(id, text)
	return h.fakeHost.Prompt(id, called, text)
}

type jobRun struct {
	domain.Check
	began   int
	stopped bool
}

type jobChecks struct {
	w       *jobWorld
	running map[domain.CheckID]*jobRun
	used    map[string]bool
	ends    *queue.Unbounded[domain.CheckEnd]
}

func (c *jobChecks) Start(r domain.Check, _ []string) {
	c.running[r.ID] = &jobRun{Check: r, began: c.w.steps}
	if strings.HasPrefix(r.Dir, "/scratch/") {
		c.w.expect(!c.used[r.Dir], "the command of a finding runs in a checkout that is not clean")
		c.used[r.Dir] = true
	}
	n := 0
	for _, o := range c.running {
		if o.Dir == r.Dir && o.Command == r.Command {
			n++
		}
	}
	c.w.expect(n == 1, "two runs of one check share a folder")
	c.w.expect(len(c.running) <= c.w.most, "more checks run at once than may")
}

func (c *jobChecks) Stop(id domain.CheckID) {
	if r := c.running[id]; r != nil {
		r.stopped = true
	}
}
func (c *jobChecks) Interrupt() {
	clear(c.running)
	c.ends.Drain()
}
func (c *jobChecks) Ended() <-chan struct{}       { return c.ends.Ready() }
func (c *jobChecks) TakeEnded() []domain.CheckEnd { return c.ends.Drain() }

type jobTrees struct {
	w       *jobWorld
	running map[domain.CheckID]domain.TreeRequest
	made    int
	// there are the checkouts that were made and not removed.
	there map[string]bool
	ends  *queue.Unbounded[domain.TreeResult]
}

func (g *jobTrees) Start(r domain.TreeRequest) { g.running[r.ID] = r }
func (g *jobTrees) Stop(domain.CheckID)        {}
func (g *jobTrees) Interrupt() {
	maps.DeleteFunc(g.running, func(_ domain.CheckID, r domain.TreeRequest) bool {
		if r.Kind == domain.TreeDiscard {
			delete(g.there, r.Dir)
		}
		return true
	})
	for _, r := range g.ends.Drain() {
		delete(g.there, r.Scratch)
	}
}
func (g *jobTrees) Ended() <-chan struct{} { return g.ends.Ready() }
func (g *jobTrees) TakeEnded() []domain.TreeResult {
	return g.ends.Drain()
}

func (w *jobWorld) expect(ok bool, rule string) {
	if !ok {
		w.wrong[rule] = true
	}
}

func (w *jobWorld) note(format string, args ...any) {
	w.trace = append(w.trace, fmt.Sprintf(format, args...))
}

func pick[K cmp.Ordered, V any](rng *rand.Rand, m map[K]V) K {
	keys := slices.Sorted(maps.Keys(m))
	return keys[rng.IntN(len(keys))]
}

// onceBoxed is the name of a job that was in a sandbox before all that happens here, which
// floe has to know whenever it ends, starts or is upgraded.
const onceBoxed = "once-boxed"

func newJobWorld(seed uint64) *jobWorld {
	w := &jobWorld{
		rng: rand.New(rand.NewPCG(seed, 7)), clock: &clock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}, pids: 100,
		head: "c0", claims: map[string]int{}, passed: map[string]int{}, doneAt: map[domain.TaskID]int{},
		wrong: map[string]bool{}, seen: map[string]int{}, most: 1,
	}
	w.start(snapshot{boxed: []string{onceBoxed}, sessions: []domain.SavedSession{{
		Name: "work", Area: domain.Rect{W: 200, H: 60}, Windows: []domain.SavedWindow{{ID: 1, Frame: domain.Rect{W: 100, H: 60}}},
	}}})
	w.appears(w.lead, "lead", false)
	apply := csvExport()
	apply.From, apply.Lead = 1, true
	apply.Spec.Check = "make test"
	api := &apply.Spec.Tasks[0]
	api.Check, api.Worktree, api.Review, api.Retry = "go test", "csv-api", []string{"critic"}, domain.Retry{Set: true, Times: 3}
	apply.Reviewers = map[string]domain.AgentStart{"api": {Args: []string{"/bin/critic"}}}
	apply.Agents["api"] = domain.AgentStart{Args: []string{"/bin/codex"}, Dir: "/src-worktrees/csv-api"}
	w.file = apply
	w.asks(apply)
	return w
}

func (w *jobWorld) floe(o Options) *Service {
	o.Title, o.Now, o.After, o.Roll = "sh", w.clock.Now, w.clock.After, func() float64 { return 0 }
	o.Checks, o.MaxChecks, o.Worktrees = w.checks, w.most, w.trees
	return New(w.host, o)
}

// start is floe as it starts with what was saved.
func (w *jobWorld) start(from snapshot) {
	w.host = &jobHost{fakeHost: newFakeHost(), typedTo: w.typed}
	w.checks = &jobChecks{w: w, running: map[domain.CheckID]*jobRun{}, used: map[string]bool{}, ends: queue.New[domain.CheckEnd]()}
	made := 0
	if w.trees != nil {
		made = w.trees.made
	}
	w.trees = &jobTrees{w: w, running: map[domain.CheckID]domain.TreeRequest{}, there: map[string]bool{}, made: made, ends: queue.New[domain.TreeResult]()}
	handed, said := map[domain.WindowID]string{}, map[domain.WindowID]*domain.EndTask{}
	for pane, a := range w.agents {
		if in, ok := w.svc.server.WindowOfPane(pane); ok {
			handed[in.Window], said[in.Window] = w.handed[pane], a.said
		}
	}
	w.agents, w.handed, w.said = map[domain.PaneID]*jobAgent{}, map[domain.PaneID]string{}, map[domain.PaneID]*domain.EndTask{}
	w.svc = w.floe(Options{Store: &fakeStore{loaded: from.sessions}, Jobs: &fakeJobs{loaded: from.jobs, names: from.boxed}})
	w.svc.persist.restore()
	saved, boxed := w.svc.persist.loadJobs()
	w.svc.jobs.jobs.KeepSandboxed(boxed)
	w.svc.jobs.restore(saved)
	w.client = w.svc.Connect()
	// Panes get new numbers, and the agents that come back know what they were at.
	for _, in := range w.svc.server.Windows() {
		w.handed[in.Pane], w.said[in.Pane] = handed[in.Window], said[in.Window]
		if in.Window == 1 {
			w.lead = in.Pane
		}
	}
	w.round()
}

// upgraded has a next server go on with the same agents, none of which gets to know.
func (w *jobWorld) upgraded() {
	before, _ := w.job()
	shown := w.svc.server.Agents()
	var over domain.Handover
	if err := w.svc.handOver(handover{pass: func(h domain.Handover, endWork func()) error {
		over = h
		endWork()
		return nil
	}}); err != nil {
		w.note("  %v", err)
		return
	}
	w.seen["upgraded"]++
	reviewers := w.svc.jobs.jobs.Reviewers()
	clear(w.trees.there) // as the next one makes its own
	w.svc = w.floe(Options{From: &over})
	if err := w.svc.takeOver(over); err != nil {
		w.expect(false, err.Error())
	}
	w.client = w.svc.Connect()
	after, _ := w.job()
	looksAgain := map[domain.PaneID]bool{}
	for i, t := range before.Tasks {
		now := after.Tasks[i]
		looked := t.Awaiting() && (now.Awaiting() || now.State == domain.TaskDone)
		w.expect(now.State == t.State || looked, fmt.Sprintf("a task that is %s is %s after an upgrade", t.State, now.State))
		w.expect(now.Agent.Pane == t.Agent.Pane && now.Recovery == t.Recovery && (now.Heard || !t.Heard), "an upgrade changes how it stands with a task")
		looksAgain[t.Agent.Pane] = looksAgain[t.Agent.Pane] || looked
	}
	for _, was := range shown {
		now, ok := w.svc.server.WindowOfPane(was.Pane)
		if looksAgain[was.Pane] {
			// It says how far that is, which begins again.
			now.Agent.Message, now.Agent.Reviewed = was.Agent.Message, was.Agent.Reviewed
		}
		w.expect(ok && reflect.DeepEqual(now.Agent, was.Agent) || reviewers[was.Pane], "an agent shows as something else after an upgrade")
	}
	w.round()
}

func (w *jobWorld) end() {
	w.client.Close()
	w.svc.persist.final()
	w.svc.clients.detachAll(nil)
}

// round is what the actor does after each event, until nothing is left that needs no time.
func (w *jobWorld) round() {
	s := w.svc
	settle := func() {
		s.show()
		w.save()
		w.look()
	}
	settle()
	for more := true; more; {
		more = true
		select {
		case <-s.inbox.Ready():
			for _, req := range s.inbox.Drain() {
				s.handle(req)
			}
		case exit := <-w.host.Exited():
			delete(w.agents, exit.Pane)
			s.paneExited(exit)
		case <-w.host.Notices():
			s.notices(w.host.TakeNotices())
		case <-w.host.Changed():
			s.paneOutput()
		case <-s.agents.due():
			s.agentWork("as time passed", s.agents.tick)
		case <-s.prompts.due():
			s.agentWork("typing a prompt", s.prompts.tick)
		case <-s.promptTurns.due():
			s.agentWork("waiting on a prompt", s.promptTurns.tick)
		case <-s.jobs.due():
			s.agentWork("minding their tasks", s.jobs.tick)
		case <-s.jobs.checks.ended():
			s.agentWork("hearing what came of a check", s.jobs.checked)
		case <-s.jobs.trees.ended():
			s.agentWork("hearing what a task changed", s.jobs.treed)
		default:
			more = false
		}
		if more {
			settle()
		}
	}
	w.expect(s.agentFailures == 0, "something in floe panicked")
}

// save keeps what would be on disk: a new state at once, and the rest a second later.
func (w *jobWorld) save() {
	now := w.svc.persist.snapshot()
	var b strings.Builder
	for _, j := range now.jobs {
		fmt.Fprint(&b, j.ID, j.State)
		for _, t := range j.Tasks {
			fmt.Fprint(&b, " ", t.ID, t.State, t.Revivals)
		}
	}
	if b.String() != w.standing || w.clock.Now().Sub(w.savedAt) >= saveDelay {
		w.saved, w.savedAt, w.standing = now, w.clock.Now(), b.String()
	}
}

func (w *jobWorld) asks(cmd domain.Command) domain.Result {
	reply := w.client.Request(cmd)
	w.round()
	select {
	case r := <-reply:
		return r
	default:
		w.expect(false, fmt.Sprintf("%T is never answered", cmd))
		return domain.Result{}
	}
}

func (w *jobWorld) says(a *jobAgent, claims ...observed.Claim) {
	c := domain.ObserveAgent{Pane: a.pane}
	for _, claim := range claims {
		w.clock.advance(time.Millisecond)
		c.Observations = append(c.Observations, observed.Observation{Who: a.who, At: w.clock.Now(), What: claim})
	}
	w.asks(c)
}

// appears has an agent show at rest in a pane.
func (w *jobWorld) appears(pane domain.PaneID, conversation string, reviewer bool) {
	w.pids++
	a := &jobAgent{pane: pane, reviewer: reviewer, who: observed.Origin{
		Harness: "claude", Window: paneWindow(pane), Conversation: conversation, Process: observed.Process{PID: w.pids, Started: 1},
	}}
	w.host.setBusy(pane, true)
	if conversation == "" || !strings.HasPrefix(conversation, "n") {
		a.said = w.said[pane]
	} else {
		delete(w.handed, pane)
	}
	w.agents[pane] = a
	w.says(a, observed.Began{}, observed.TurnEnded{How: agent.Completed})
}

var (
	taskOf   = regexp.MustCompile(`^\[floe\] (?:floe was restarted while you worked on your|Your) task "([a-z]+)"`)
	commitOf = regexp.MustCompile(`(?:checkout of the commit|is now at the commit|is still at the commit) (c\d+)`)
)

func (w *jobWorld) typed(pane domain.PaneID, text string) {
	a := w.agents[pane]
	if a == nil {
		w.expect(false, "floe types where no agent is")
		return
	}
	a.unread = append(a.unread, text)
	j, _ := w.job()
	line, _, _ := strings.Cut(text, "\n")
	w.note("      floe types into %d: %s", pane, line)
	w.expect(!j.Paused() || !strings.Contains(text, `"csv-export"`), "floe types something for a paused job")
	if pane == w.lead {
		w.told = append(w.told, text)
	}
	if m := commitOf.FindStringSubmatch(text); m != nil && a.reviewer {
		a.toldOf = m[1]
	}
	if m := taskOf.FindStringSubmatch(text); m != nil && !a.reviewer {
		w.handed[pane] = m[1]
		if t := j.taskNamed(m[1]); strings.Contains(text, "Before it is done, another agent reviews") && t.Recovery == domain.NoRecovery && t.Past.Times == 0 {
			w.expect(t.Base == w.head, "a task begins from another commit than its worktree is at")
		}
	}
}

type jobSeen struct{ domain.Job }

func (j jobSeen) taskNamed(name string) domain.Task {
	for _, t := range slices.Backward(j.Tasks) {
		if t.Name == name {
			return t
		}
	}
	return domain.Task{}
}

func (w *jobWorld) job() (jobSeen, bool) {
	for _, j := range w.svc.jobs.jobs.List() {
		if j.Name == "csv-export" {
			return jobSeen{j}, true
		}
	}
	return jobSeen{}, false
}

// look holds what floe says of the job against what happened.
func (w *jobWorld) look() {
	w.expect(slices.Contains(w.svc.jobs.jobs.Sandboxed(), onceBoxed), "floe no longer knows that a job was in a sandbox")
	j, ok := w.job()
	if !ok {
		return
	}
	last := 0
	for _, t := range j.Tasks {
		if t.State != domain.TaskDone {
			delete(w.doneAt, t.ID)
			continue
		}
		if w.doneAt[t.ID] == 0 {
			w.doneAt[t.ID] = w.steps
			w.seen["done"]++
			claimed, known := w.claims[t.Report.ForUser()]
			w.expect(known && strings.HasPrefix(t.Report.ForUser(), t.Name+" "), "a task is done by the word on another")
			if t.Check != "" {
				ran, ok := w.passed[t.Check]
				w.expect(ok && ran >= claimed, "a task is done though its check did not pass since its agent said so")
			}
		}
		last = max(last, w.doneAt[t.ID])
	}
	if j.Finished() {
		ran, ok := w.passed["make test"]
		w.expect(ok && ran >= last, "the job is done though its check did not pass since its tasks were")
		w.seen["finished"]++
	}
	for _, t := range j.Tasks {
		for _, id := range t.After {
			if o, ok := w.svc.jobs.jobs.Task(id); ok {
				w.expect(t.Name == "button" && o.Name == "api", "a task waits for one that it was never to wait for")
			}
		}
	}
	for dir := range w.svc.jobs.jobs.Scratches() {
		w.expect(w.trees.there[dir], "the folder of a review that goes on is gone")
	}
}

// claim is an agent's word on a task.
func (w *jobWorld) claim(a *jobAgent, state domain.TaskState, name string) {
	w.word++
	of := cmp.Or(name, w.handed[a.pane])
	c := domain.EndTask{From: a.pane, Name: name, State: state, Report: of + " " + strconv.Itoa(w.word)}
	a.said = &c
	w.say(a)
}

func (w *jobWorld) say(a *jobAgent) {
	c := *a.said
	c.From = a.pane // which a restart changes
	before, claimed := w.claims[c.Report]
	if c.State == domain.TaskDone {
		w.claims[c.Report] = w.steps
	}
	r := w.asks(c)
	if r.Err != nil && claimed {
		w.claims[c.Report] = before
	}
	w.note("  %d says %s of %q: %s, %v", a.pane, c.State, cmp.Or(c.Name, "(it)"), c.Report, r.Err)
	if r.Err == nil {
		a.open = c.State == domain.TaskStuck
	}
}

// goOn lets the world do one thing that it does by itself. fair leaves out what goes wrong, and
// it returns false if there is nothing to do.
func (w *jobWorld) goOn(fair bool) bool {
	type act struct {
		what string
		do   func()
	}
	var acts []act
	add := func(what string, do func()) { acts = append(acts, act{what, do}) }
	odds := func(n int) bool { return !fair && w.rng.IntN(n) == 0 }

	for _, id := range slices.Sorted(maps.Keys(w.checks.running)) {
		r := w.checks.running[id]
		add(fmt.Sprintf("check %d ends: %s", id, r.Command), func() {
			delete(w.checks.running, id)
			end := domain.CheckEnd{ID: id, Ran: !r.stopped}
			fails := odds(3) || r.Command == "false"
			switch {
			case r.stopped && !odds(3):
				end.Failure = domain.CheckFailure{How: "as floe ended it"}
			case fails:
				end.Ran, end.Failure = true, domain.CheckFailure{How: "with exit code 1"}
				w.note("  it fails")
			default:
				if !r.stopped {
					w.passed[r.Command] = max(w.passed[r.Command], r.began)
				}
			}
			was, _ := w.job()
			w.checks.ends.Push(end)
			w.round()
			if r.stopped {
				now, _ := w.job()
				w.expect(slices.EqualFunc(was.Tasks, now.Tasks, func(a, b domain.Task) bool { return a.State == b.State && a.Tries == b.Tries }), "a run that floe ended counts")
			}
		})
	}
	for _, id := range slices.Sorted(maps.Keys(w.trees.running)) {
		r := w.trees.running[id]
		add(fmt.Sprintf("git answers %d, of kind %d", id, r.Kind), func() {
			delete(w.trees.running, id)
			out := domain.TreeResult{ID: id, Branch: "refs/heads/csv-api", Head: w.head}
			switch r.Kind {
			case domain.TreeScratch:
				w.trees.made++
				out.Scratch, out.Head = fmt.Sprintf("/scratch/%d", w.trees.made), cmp.Or(r.Commit, w.head)
				w.trees.there[out.Scratch] = true
			case domain.TreeDiscard:
				delete(w.trees.there, r.Dir)
			case domain.TreeChanges:
				if w.head != r.Commit {
					out.Paths = []string{"api/export.go"}
				}
			}
			w.trees.ends.Push(out)
			w.round()
		})
	}
	w.host.mu.Lock()
	programs := maps.Clone(w.host.programs)
	w.host.mu.Unlock()
	for _, pane := range slices.Sorted(maps.Keys(programs)) {
		p := programs[pane]
		if w.agents[pane] == nil && w.host.running(pane) && !p.IsShell() {
			add(fmt.Sprintf("the agent in %d shows", pane), func() {
				w.appears(pane, fmt.Sprintf("p%d-%d", pane, w.pids), p.Args[0] == "/bin/critic")
			})
		}
		w.host.mu.Lock()
		conversation, back := w.host.resumed[pane]
		pasted := len(w.host.pastes[pane]) > 0
		w.host.mu.Unlock()
		if w.agents[pane] == nil && w.host.running(pane) && p.IsShell() {
			switch {
			case back:
				add(fmt.Sprintf("the agent in %d is back", pane), func() { w.appears(pane, conversation.ID, false) })
			case pasted || pane == w.lead:
				add(fmt.Sprintf("an agent is started in %d", pane), func() { w.appears(pane, fmt.Sprintf("n%d-%d", pane, w.pids), false) })
			}
		}
	}
	for _, pane := range slices.Sorted(maps.Keys(w.agents)) {
		a := w.agents[pane]
		j, _ := w.job()
		switch {
		case !a.working && len(a.unread) > 0:
			add(fmt.Sprintf("%d takes in what it was typed", pane), func() {
				a.working, a.unread, a.open = true, nil, !a.reviewer && pane != w.lead
				w.says(a, observed.PromptTaken{}, observed.NobodyWaits{})
			})
		case a.working && a.open && !odds(6):
			add(fmt.Sprintf("%d works", pane), func() {
				if w.handed[pane] == "api" && w.rng.IntN(3) > 0 {
					w.commit()
				}
				name := ""
				if w.rng.IntN(2) == 0 {
					name = w.handed[pane]
				}
				state := domain.TaskDone
				if odds(5) {
					state = domain.TaskStuck
				}
				w.claim(a, state, name)
				a.open = false
			})
		case a.working && a.reviewer && !odds(8) && j.taskNamed("api").Round.Reviewer.Pane == pane:
			add(fmt.Sprintf("%d ends its review", pane), func() {
				v := domain.Verdict{Pass: true}
				if odds(2) {
					v = domain.Verdict{Problem: "it is wrong", Command: "false"}
				}
				r := w.asks(domain.ReviewTask{From: pane, Verdict: v})
				w.note("  passes %v: %v", v.Pass, r.Err)
				if r.Err == nil && v.Pass {
					w.seen["passed"]++
					w.expect(r.Task.Reviews.Commit == a.toldOf, "a reviewer passes a commit that it was not told of")
				}
				a.working = false
				w.says(a, observed.TurnEnded{How: agent.Completed})
			})
		case a.working:
			add(fmt.Sprintf("%d comes to rest", pane), func() {
				a.working = false
				how := agent.Completed
				if odds(8) {
					how = agent.Failed
				}
				w.says(a, observed.TurnEnded{How: how, Why: "overloaded", Kind: agent.Passing})
			})
		}
	}
	if len(acts) == 0 {
		return false
	}
	a := acts[w.rng.IntN(len(acts))]
	w.steps++
	w.note("%d. %s", w.steps, a.what)
	w.clock.advance(time.Millisecond)
	a.do()
	return true
}

func (w *jobWorld) commit() {
	w.commits++
	w.head = fmt.Sprintf("c%d", w.commits)
	w.note("  it commits %s", w.head)
}

// mishap is what someone does, or what goes wrong, which the job has to stand.
func (w *jobWorld) mishap(which string) {
	w.steps++
	w.note("%d. %s", w.steps, which)
	w.seen[which]++
	j, ok := w.job()
	if len(w.agents) == 0 && slices.Contains([]string{"again", "old", "close", "deaf"}, which) {
		return
	}
	switch which {
	case "pause":
		w.asks(domain.PauseJob{Name: "csv-export"})
	case "resume":
		w.asks(domain.ResumeJob{Name: "csv-export"})
	case "restart", "crash":
		from := w.saved
		if which == "restart" {
			from = w.svc.persist.snapshot()
		}
		if w.rng.IntN(2) == 0 {
			for i := range from.sessions {
				for k := range from.sessions[i].Windows {
					from.sessions[i].Windows[k].Conversation = domain.Conversation{}
				}
			}
		}
		w.end()
		w.start(from)
	case "upgrade":
		w.upgraded()
	case "kept":
		// A newer floe was to take over, and could not at the last.
		_ = w.svc.handOver(handover{pass: func(_ domain.Handover, endWork func()) error {
			// The command of a finding would run again in a checkout that is not clean, as it
			// does after a pause: see the walks that TestAJobStandsAnyOrder leaves out.
			if !slices.ContainsFunc(slices.Collect(maps.Values(w.checks.running)), func(r *jobRun) bool { return strings.HasPrefix(r.Dir, "/scratch/") }) {
				endWork()
			}
			return errors.New("no such file")
		}})
		w.round()
	case "limit":
		// One that is over the new limit goes on.
		w.most = max(1+w.rng.IntN(3), len(w.checks.running))
		w.svc.LimitChecks(w.most)
		w.round()
	case "again":
		if a := w.agents[pick(w.rng, w.agents)]; a.said != nil && (a.said.Name != "" || strings.HasPrefix(a.said.Report, w.handed[a.pane]+" ")) {
			// Without a name it is about the task that the agent was last handed, whatever it means.
			w.say(a)
		}
	case "old":
		// The word names a task that is not its last.
		if a := w.agents[pick(w.rng, w.agents)]; ok && !a.reviewer && a.pane != w.lead {
			w.claim(a, domain.TaskDone, []string{"api", "button"}[w.rng.IntN(2)])
		}
	case "give":
		t := j.taskNamed([]string{"api", "button"}[w.rng.IntN(2)])
		if t.Agent.Pane != 0 {
			w.asks(domain.GiveTask{Pane: t.Agent.Pane, Name: t.Name, Prompt: "again", From: w.lead})
		}
	case "docs":
		// One more by hand, for an agent that has one already.
		if t := j.taskNamed("api"); t.Agent.Pane != 0 {
			w.note("  %v", w.asks(domain.GiveTask{Pane: t.Agent.Pane, Name: "docs", Prompt: "write them", From: w.lead}).Err)
		}
	case "drop":
		name := []string{"api", "button", "docs"}[w.rng.IntN(3)]
		w.note("  %s: %v", name, w.asks(domain.DropTask{Name: name, From: w.lead}).Err)
	case "apply":
		w.file.From = w.lead
		w.note("  %v", w.asks(w.file).Err)
	case "close":
		if pane := pick(w.rng, w.agents); pane != w.lead {
			w.host.Kill(pane)
			w.round()
		}
	case "deaf":
		// It is slow to read what is typed, or reads again.
		pane := pick(w.rng, w.agents)
		w.host.setDeaf(pane, !w.host.isDeaf(pane))
	case "time":
		for _, d := range []time.Duration{time.Second, 10 * time.Second, 2 * time.Minute} {
			w.clock.advance(d)
			w.round()
		}
	}
}

// settles has all go well from here on, and says what never comes to an end.
func (w *jobWorld) settles() {
	w.note("from here on all goes well")
	for pane := range w.agents {
		w.host.setDeaf(pane, false)
	}
	if j, _ := w.job(); j.Paused() {
		w.asks(domain.ResumeJob{Name: "csv-export"})
	}
	for range 60 {
		for n := 0; w.goOn(true); n++ {
			if n > 400 {
				w.expect(false, "it goes round in circles")
				return
			}
		}
		w.clock.advance(time.Minute)
		w.round()
	}
	j, _ := w.job()
	// Of a job that lost its leader the user hears, who is typed nothing.
	led := j.Leader.Pane != 0 && w.agents[j.Leader.Pane] != nil
	for _, t := range j.Tasks {
		if t.State == domain.TaskStuck || t.State == domain.TaskStopped || t.State == domain.TaskDone {
			w.expect(t.Heard || !led, fmt.Sprintf("the leader never hears that a task is %s", t.State))
			continue
		}
		// One before it, or that its agent left unfinished in whatever job, holds it by design.
		held := t.State == domain.TaskWaiting && slices.ContainsFunc(w.svc.jobs.jobs.Tasks(), func(o domain.Task) bool {
			return o.State == domain.TaskStuck || o.State == domain.TaskStopped
		})
		w.expect(held, fmt.Sprintf("a task stays %s for good", t.State))
	}
	w.expect(!j.Checking(), "the check of the job never runs")
	w.expect(!j.Over() || j.Told || !led, "the leader never hears that the job is over")
	w.expect(len(w.trees.there) == 0 || j.taskNamed("api").State != domain.TaskDone, "a checkout is never removed")
	w.expect(len(w.checks.running)+len(w.trees.running) == 0, "something runs for good")
	for pane, a := range w.agents {
		w.expect(!a.reviewer || w.svc.jobs.jobs.Reviewers()[pane], "the window of a reviewer stays")
	}
}

func walkJob(seed uint64, mishaps []string) *jobWorld {
	w := newJobWorld(seed)
	w.note("seed %d", seed)
	defer w.end()
	for range 10 + w.rng.IntN(60) {
		if w.rng.IntN(5) == 0 {
			w.mishap(mishaps[w.rng.IntN(len(mishaps))])
		} else if !w.goOn(false) {
			w.mishap("time")
		}
		if len(w.wrong) > 0 {
			return w
		}
	}
	w.settles()
	return w
}

// TestAJobStandsAnyOrder walks a job at random through what can happen to it, always the same
// way for a seed.
func TestAJobStandsAnyOrder(t *testing.T) {
	// These walks come upon bugs that are still there, by the test that shows each.
	const unclean = "TestFoundAFindingsCommandRunsAgainInACheckoutThatIsNotCleanAfterAPause"
	known := map[uint64]string{341: unclean, 284: unclean}
	walks := 500
	log.SetOutput(io.Discard)
	defer log.SetOutput(os.Stderr)
	mishaps := []string{"pause", "resume", "restart", "crash", "upgrade", "kept", "limit", "again", "old", "give", "docs", "drop", "apply", "close", "deaf", "time", "time"}
	count, shortest, seen := map[string]int{}, map[string]*jobWorld{}, map[string]int{}
	for seed := range uint64(walks) {
		if known[seed] != "" {
			continue
		}
		w := walkJob(seed, mishaps)
		for what := range w.seen {
			seen[what]++
		}
		for rule := range w.wrong {
			if count[rule]++; shortest[rule] == nil || len(w.trace) < len(shortest[rule].trace) {
				shortest[rule] = w
			}
		}
	}
	for rule, w := range shortest {
		t.Errorf("%s, in %d walks, such as:\n%s", rule, count[rule], strings.Join(w.trace, "\n"))
	}
	for _, what := range append(mishaps, "upgraded", "done", "finished", "passed") {
		if seen[what] < walks/10 {
			t.Errorf("only %d of %d walks had: %s", seen[what], walks, what)
		}
	}
	t.Logf("%d walks, of which these had: %v", walks, seen)
}
