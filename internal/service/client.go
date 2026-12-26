package service

import (
	"context"
	"sync"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/queue"
)

// Client is one connection to the service, such as a terminal showing a
// session. Its methods are safe to call from any goroutine.
type Client struct {
	id      domain.ClientID
	svc     *Service
	queue   *queue.Coalescing[domain.Event, domain.Whole]
	events  chan domain.Event
	changed chan struct{}
	// closed is closed by Close, after which no one reads events.
	closed chan struct{}
	once   sync.Once

	// watching is the actor's: whether the client asked to be told of
	// sessions and agents as they change.
	watching bool

	mu sync.Mutex
	// held has the panes whose screen the client fetched and that have not
	// changed since, and outdated those that then did.
	held     map[domain.PaneID]bool
	outdated []domain.PaneID
	// stopSearch ends the last search.
	stopSearch context.CancelFunc
}

func newClient(id domain.ClientID, svc *Service) *Client {
	c := &Client{
		id:      id,
		svc:     svc,
		queue:   queue.NewCoalescing(domain.Supersedes).Limit(domain.MaxStepsQueued, domain.IsStep, domain.AgentStep{What: domain.StepsLost}),
		events:  make(chan domain.Event),
		changed: make(chan struct{}, 1),
		closed:  make(chan struct{}),
		held:    make(map[domain.PaneID]bool),

		stopSearch: func() {},
	}
	go c.pump()
	return c
}

// ID returns the client's ID.
func (c *Client) ID() domain.ClientID { return c.id }

// Apply queues a command from this client without blocking. A failure comes
// back as a CommandFailed event.
func (c *Client) Apply(cmd domain.Command) {
	c.svc.inbox.Push(request{kind: requestCommand, client: c.id, cmd: cmd})
}

// Request queues a command like Apply, in order with those before it, and
// returns a channel for its result. A failure goes only to the channel.
func (c *Client) Request(cmd domain.Command) <-chan domain.Result {
	reply := make(chan domain.Result, 1)
	if !c.svc.inbox.Push(request{kind: requestCommand, client: c.id, cmd: cmd, reply: reply}) {
		reply <- domain.Result{Err: errStopped}
	}
	return reply
}

// Events receives everything the server tells this client. It is closed
// after Detached, or once the client is closed, whichever is first.
func (c *Client) Events() <-chan domain.Event { return c.events }

// Changed receives a coalesced signal when a screen the client fetched with
// View is out of date; TakeChanged says which.
func (c *Client) Changed() <-chan struct{} { return c.changed }

// TakeChanged returns the panes whose screens went out of date since it was
// last called. Each comes once, and again only after another View, so a program
// that prints without pause costs a client no more than it asks for.
func (c *Client) TakeChanged() []domain.PaneID {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.outdated
	c.outdated = nil
	return out
}

// View copies a screenful of a pane from line top on, as PaneHost does.
func (c *Client) View(id domain.PaneID, top int) (domain.Grid, domain.PaneState, bool) {
	// Before the copy, so that no change after it is missed.
	c.mu.Lock()
	c.held[id] = true
	c.mu.Unlock()
	g, state, ok := c.svc.host.View(id, top)
	if !ok {
		c.mu.Lock()
		delete(c.held, id)
		c.mu.Unlock()
	}
	return g, state, ok
}

// Text returns a channel for a pane's text from one place to another, both
// included, or with lines all of the rows they are on. It never blocks.
func (c *Client) Text(id domain.PaneID, from, to domain.Place, lines bool) <-chan domain.History {
	reply := make(chan domain.History, 1)
	go func() {
		text, ok := c.svc.host.Text(id, from, to, lines)
		if !ok {
			reply <- domain.History{Err: domain.ErrPaneGone}
			return
		}
		reply <- domain.History{Text: text}
	}()
	return reply
}

// Search returns a channel for where query is on a pane's lines. Only the
// client's last search goes on, as the query can change before it is done: those
// before it end with domain.ErrSearchReplaced. It never blocks.
func (c *Client) Search(id domain.PaneID, query string) <-chan domain.History {
	ctx, stop := context.WithCancel(context.Background())
	c.mu.Lock()
	c.stopSearch()
	c.stopSearch = stop
	c.mu.Unlock()
	reply := make(chan domain.History, 1)
	go func() {
		defer stop()
		matches, more, ok := c.svc.host.Search(ctx, id, query)
		switch {
		case !ok:
			reply <- domain.History{Err: domain.ErrPaneGone}
		case ctx.Err() != nil:
			reply <- domain.History{Err: domain.ErrSearchReplaced}
		default:
			reply <- domain.History{Matches: matches, More: more}
		}
	}()
	return reply
}

// State describes a pane's history and input modes.
func (c *Client) State(id domain.PaneID) (domain.PaneState, bool) {
	return c.svc.host.State(id)
}

// SetSilent says whether the client's machine has stopped answering. Until it
// does again, no one counts as watching there. The client stays connected.
func (c *Client) SetSilent(silent bool) {
	c.svc.inbox.Push(request{kind: requestSilence, client: c.id, silent: silent})
}

// Close disconnects the client. Its sessions keep running. Events it has not
// read by then are dropped.
func (c *Client) Close() {
	c.once.Do(func() { close(c.closed) })
	c.mu.Lock()
	c.stopSearch()
	c.mu.Unlock()
	c.svc.inbox.Push(request{kind: requestDisconnect, client: c.id})
}

// deliver never blocks the actor. A queued layout is replaced by a newer one
// for the same session, and a list of sessions or agents by a newer list, so
// a slow client catches up instead of lagging.
func (c *Client) deliver(ev domain.Event) {
	c.queue.Push(ev)
}

func (c *Client) outdate(id domain.PaneID) {
	c.mu.Lock()
	held := c.held[id]
	if held {
		delete(c.held, id)
		c.outdated = append(c.outdated, id)
	}
	c.mu.Unlock()
	if !held {
		return
	}
	select {
	case c.changed <- struct{}{}:
	default:
	}
}

func (c *Client) pump() {
	defer close(c.events)
	for range c.queue.Ready() {
		// Taking one event at a time leaves the rest queued, where newer
		// layouts can still replace them while this one waits to be read.
		for ev, ok := c.queue.Pop(); ok; ev, ok = c.queue.Pop() {
			select {
			case <-c.closed:
				return
			default:
			}
			select {
			case c.events <- ev:
			case <-c.closed:
				return
			}
			if _, ok := ev.(domain.Detached); ok {
				return
			}
		}
	}
}
