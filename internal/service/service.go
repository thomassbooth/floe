// Package service runs the multiplexer's sessions for its clients. A single
// actor goroutine owns all state, shared by small per-responsibility services,
// so no locks are needed. Clients connect with Connect, send commands with
// Client.Apply and learn about changes from Client.Events.
package service

import (
	"math/rand/v2"
	"slices"
	"sync/atomic"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/queue"
)

// Options configures a Service.
type Options struct {
	Title string
	// StartedIn is the folder that floe was started in, for the first window of a session
	// that was made without one.
	StartedIn string
	// Now is time.Now when nil; tests set it to control time.
	Now func() time.Time
	// After is a timer's channel when nil; tests set it alongside Now.
	After func(time.Duration) <-chan time.Time
	// Store keeps sessions between runs; nil keeps nothing.
	Store SessionStore
	// Jobs keeps the jobs that agents work on, along with Store.
	Jobs JobStore
	// Processes tells of agents' ends; nil leaves it to their hooks.
	Processes ProcessWatcher
	// Roll picks a number from 0 to 1 by chance, and is rand.Float64 when nil.
	Roll func() float64
	// Checks runs what tasks and jobs have to pass; nil has them wait for it forever.
	// Words print jobs and tasks for those in a sandbox, or nil if nothing does.
	Words  JobWords
	Checks CheckRunner
	// MaxChecks is how many of those may run at once, or 0 for the default. LimitChecks
	// changes it later.
	MaxChecks int
	// Worktrees tells what tasks changed; with nil no task is held to what it may change.
	Worktrees Worktrees
	// Sandbox starts programs for those in a sandbox; with nil they can start none.
	Sandbox Sandbox
	// From is what the server before this one handed over, in place of what is in Store
	// and Jobs, or nil.
	From *domain.Handover
}

// Service is the entry point to the service layer.
type Service struct {
	host       PaneHost
	inbox      *queue.Unbounded[request]
	lastClient atomic.Int64
	handovers  chan handover
	// stopped is closed once Run has returned.
	stopped chan struct{}
	from    *domain.Handover
	// sandbox is never called on the actor.
	sandbox Sandbox
	words   JobWords

	// Owned by the actor goroutine; see actor.go.
	server      *domain.Server
	clients     *clientService
	sessions    *sessionService
	lifecycle   *lifecycleService
	persist     *persistenceService
	windows     *windowService
	layout      *layoutService
	input       *inputService
	activity    *activityService
	agentClock  *agentClock
	agents      *agentService
	life        *lifeService
	reconcile   *reconcileService
	place       *placeService
	answers     *answerService
	replies     *replyService
	prompts     *promptService
	steps       *stepService
	promptTurns *promptTurnService
	asks        *askService
	past        *pastService
	driver      *driverService
	jobs        *jobService
	confined    *confinedService
	// opening are the jobs whose windows are being opened.
	opening []*opening
	// dirty lists sessions whose layout must be republished.
	dirty map[domain.SessionID]bool
	// agentFailures counts the bugs agentWork has kept in.
	agentFailures int
	// listChanged is set when every client needs a new session list.
	listChanged bool
}

// New returns a service that runs panes on host. Call Run to start it.
func New(host PaneHost, opts Options) *Service {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.After == nil {
		opts.After = func(d time.Duration) <-chan time.Time { return time.NewTimer(d).C }
	}
	if opts.Roll == nil {
		opts.Roll = rand.Float64
	}
	server := domain.NewServer()
	clients := newClientService(server)
	layout := newLayoutService(host, opts.Now, clients.outdate)
	windows := newWindowService(server, host, layout, opts.Title)
	windows.sandbox = opts.Sandbox
	sessions := newSessionService(server, host, windows)
	sessions.startedIn = opts.StartedIn
	activity := newActivityService(server, layout, opts.Now, opts.After)
	clock := &agentClock{wall: opts.Now}
	life := newLifeService(opts.Processes, clock.Now)
	place := newPlaceService()
	reconcile := newReconcileService(life, place.lost, clock.Now, opts.After)
	agents := newAgentService(server, life, reconcile, opts.Now, opts.After)
	replies := newReplyService(clients, agents, opts.Now, opts.After)
	var jobs *jobService
	driver := newDriverService(server, host, agents, activity, opts.Now, func(at time.Time) { jobs.wake(at) }, func() { jobs.changed = true })
	jobs = newJobService(server, host, agents, driver, newCheckService(opts.Checks, opts.MaxChecks), newTreeService(opts.Worktrees), opts.Now, opts.After, opts.Roll)
	s := &Service{
		host:        host,
		inbox:       queue.New[request](),
		handovers:   make(chan handover),
		stopped:     make(chan struct{}),
		from:        opts.From,
		sandbox:     opts.Sandbox,
		words:       opts.Words,
		server:      server,
		clients:     clients,
		sessions:    sessions,
		lifecycle:   newLifecycleService(server, sessions),
		persist:     newPersistenceService(opts.Store, opts.Jobs, host, server, sessions, layout, agents.conversation, jobs.list, opts.Title, opts.Now),
		windows:     windows,
		layout:      layout,
		input:       newInputService(server, host, activity),
		activity:    activity,
		agentClock:  clock,
		agents:      agents,
		life:        life,
		place:       place,
		reconcile:   reconcile,
		answers:     newAnswerService(server, host, agents, replies, activity, opts.Now, opts.After),
		replies:     replies,
		steps:       newStepService(server, clients, life.life, clock.told),
		asks:        newAskService(),
		promptTurns: newPromptTurnService(server, clients, life.life, clock.Now, opts.After),
		past:        newPastService(opts.Now),
		driver:      driver,
		jobs:        jobs,
		confined:    newConfinedService(server, &jobs.jobs),
		dirty:       make(map[domain.SessionID]bool),
	}
	s.prompts = newPromptService(server, host, activity, s.notePrompt, clock.Now, opts.After)
	activity.entered = s.noteEntered
	driver.prompt = s.prompts.startIf
	jobs.checks.sandbox, jobs.checks.later = opts.Sandbox, s.onActor
	s.persist.boxed = jobs.jobs.Sandboxed
	jobs.open = s.openBeside
	jobs.returned = s.persist.returned
	jobs.questions.changed = s.markDirty
	jobs.questions.crosses = s.confined.crosses
	s.persist.sandboxed = func(pane domain.PaneID) bool { return s.confined.source(pane) != 0 && !s.confined.born(pane) }
	s.confined.shows = func(pane domain.PaneID) bool {
		return slices.ContainsFunc(life.life.In(paneWindow(pane)), func(id agent.ID) bool { return life.life.Origin(id).Sandbox != "" })
	}
	life.life.Bound(s.confined.most, s.confined.windowsBeside)
	agents.source, s.promptTurns.source = s.confined.source, s.confined.source
	jobs.sandbox, jobs.jobs.SandboxOf = s.confined.source, s.confined.home
	s.answers.answered = jobs.answered
	activity.typedInto = s.answers.keyed
	return s
}

// LimitChecks sets how many checks may run at once, or the default with 0. More of those
// that wait start at once, and none that runs is ended.
func (s *Service) LimitChecks(most int) {
	s.inbox.Push(request{kind: requestLimitChecks, most: most})
}

// SetSandboxing takes the user's setting for which new windows start in a sandbox, and
// whether a program in one may set the clipboard.
func (s *Service) SetSandboxing(to domain.Sandboxing, clipboard bool) {
	s.onActor(func() {
		s.confined.clipboard = clipboard
		if s.server.Sandboxing() != to {
			s.server.SetSandboxing(to)
			s.markAllDirty()
		}
	})
}

// Sandboxed says that the program of a pane is about to start in a run, called run, of the
// sandbox that the pane group stands for, which has the gate of the pane gate. Whoever starts
// the program calls it before that, so that it is known here before anything from inside can
// ask.
func (s *Service) Sandboxed(pane, group, gate domain.PaneID, run string) {
	s.onActor(func() {
		in := s.server.SandboxOf(pane)
		// One that was opened from inside stays in the sandbox that it was opened from.
		if !in.Born() || in.Group != 0 && in.Group != group {
			return
		}
		in.Group, in.Run, in.Gate = group, run, gate
		if gate == group {
			in.Gate = 0
		}
		if s.server.SetSandbox(pane, in) {
			s.confined.titled(pane)
			s.confined.changed()
		}
		s.told()
	})
}

// onActor has do run on the actor, in turn with all requests, unless the service has stopped.
func (s *Service) onActor(do func()) {
	s.inbox.Push(request{kind: requestConfined, do: func(stopped bool) {
		if !stopped {
			do()
		}
	}})
}

// Connect registers a new client. It starts unattached: send AttachSession or
// CreateSession to show a session, SetArea to give its screen size, and Watch
// to be told of sessions and agents as they change.
func (s *Service) Connect() *Client {
	c := newClient(domain.ClientID(s.lastClient.Add(1)), s)
	if !s.inbox.Push(request{kind: requestConnect, client: c.id, handle: c}) {
		c.deliver(domain.Detached{Err: errStopped})
	}
	return c
}
