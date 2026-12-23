package service

import "github.com/thomassbooth/floe/internal/domain"

type clientService struct {
	server  *domain.Server
	handles map[domain.ClientID]*Client
	// watchers holds the clients watching each pane with WatchPane.
	watchers map[domain.PaneID]map[domain.ClientID]bool
}

func newClientService(server *domain.Server) *clientService {
	return &clientService{
		server:   server,
		handles:  make(map[domain.ClientID]*Client),
		watchers: make(map[domain.PaneID]map[domain.ClientID]bool),
	}
}

// watch lasts until the client disconnects or the pane goes.
func (c *clientService) watch(id domain.ClientID, pane domain.PaneID) {
	if c.watchers[pane] == nil {
		c.watchers[pane] = make(map[domain.ClientID]bool)
	}
	c.watchers[pane][id] = true
}

func (c *clientService) signalWatchers(pane domain.PaneID) {
	for id := range c.watchers[pane] {
		c.signalChanged(id)
	}
}

func (c *clientService) forgetPane(pane domain.PaneID) {
	delete(c.watchers, pane)
}

func (c *clientService) connect(h *Client) {
	c.server.AddClient(h.id)
	c.handles[h.id] = h
}

func (c *clientService) connected(id domain.ClientID) bool {
	_, ok := c.handles[id]
	return ok
}

func (c *clientService) session(id domain.ClientID) (*domain.Session, bool) {
	client, ok := c.server.Client(id)
	if !ok || client.Session == 0 {
		return nil, false
	}
	return c.server.Session(client.Session)
}

// attach returns the session the client left.
func (c *clientService) attach(id domain.ClientID, session domain.SessionID) (domain.SessionID, error) {
	client, _ := c.server.Client(id)
	if err := c.server.Attach(id, session); err != nil {
		return 0, err
	}
	return client.Session, nil
}

// detach returns the session the client was viewing.
func (c *clientService) detach(id domain.ClientID, cause error) domain.SessionID {
	h, ok := c.handles[id]
	if !ok {
		return 0
	}
	client, _ := c.server.Client(id)
	h.deliver(domain.Detached{Err: cause})
	c.server.RemoveClient(id)
	delete(c.handles, id)
	for pane, ids := range c.watchers {
		delete(ids, id)
		if len(ids) == 0 {
			delete(c.watchers, pane)
		}
	}
	return client.Session
}

func (c *clientService) detachAll(cause error) {
	for id := range c.handles {
		c.detach(id, cause)
	}
}

func (c *clientService) send(id domain.ClientID, ev domain.Event) {
	if h, ok := c.handles[id]; ok {
		h.deliver(ev)
	}
}

func (c *clientService) signalChanged(id domain.ClientID) {
	if h, ok := c.handles[id]; ok {
		h.signalChanged()
	}
}

func (c *clientService) broadcastSessions() {
	infos := c.server.Infos()
	for id, h := range c.handles {
		client, _ := c.server.Client(id)
		h.deliver(domain.SessionsChanged{Sessions: infos, Current: client.Session})
	}
}

// broadcast reaches every client, attached or not.
func (c *clientService) broadcast(ev domain.Event) {
	for _, h := range c.handles {
		h.deliver(ev)
	}
}

// broadcastAttached reaches the clients someone may be looking at.
func (c *clientService) broadcastAttached(ev domain.Event) {
	for id, h := range c.handles {
		if client, _ := c.server.Client(id); client.Session != 0 {
			h.deliver(ev)
		}
	}
}
