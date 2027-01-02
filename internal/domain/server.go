package domain

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// SessionID identifies a session. Zero means no session.
type SessionID int

// ClientID identifies a connected client. Zero means no client.
type ClientID int

// Errors from Server.
var (
	ErrUnknownSession = errors.New("unknown session")
	ErrSessionExists  = errors.New("session already exists")
	ErrInvalidName    = errors.New("invalid session name")
	ErrUnknownClient  = errors.New("unknown client")
)

// maxNameLen keeps session names short enough for the status bar.
const maxNameLen = 32

// Client is a connection viewing at most one session.
type Client struct {
	ID      ClientID
	Session SessionID
	// Size is the area the client can show windows in.
	Size Size
	// PID is the client's process, or zero if it did not say.
	PID int
	// Background is set while the client's terminal lacks desktop focus.
	Background bool
	// Aside is set while the client's terminal shows another machine.
	Aside bool
	// Silent is set while the client's machine does not answer, so that no one
	// can be looking, whatever Background last said.
	Silent bool
	// active is the logical time of the client's last activity.
	active uint64
	// cameAside is the logical time the user last turned to its terminal while
	// it was Aside. That is no activity in the session it left.
	cameAside uint64
}

// Server is every session and connected client. It decides session names,
// which session a client sees, and each session's area when clients share it.
type Server struct {
	sessions map[SessionID]*Session
	// order is how sessions are listed: as created until someone moves one.
	order   []SessionID
	clients map[ClientID]*Client
	// used is the logical time each session was last attached to or used.
	used map[SessionID]uint64

	clock       uint64
	lastSession SessionID
	lastPane    PaneID
	// sandboxing is shared with every session, which marks its windows by it.
	sandboxing *Sandboxing
}

// NewServer returns an empty server.
func NewServer() *Server {
	return &Server{
		sessions: make(map[SessionID]*Session),
		clients:  make(map[ClientID]*Client),
		used:     make(map[SessionID]uint64),

		sandboxing: new(Sandboxing),
	}
}

// CreateSession adds a session. An empty name picks the lowest unused number.
func (s *Server) CreateSession(name string) (*Session, error) {
	if name == "" {
		name = s.freeName()
	}
	name, err := s.checkName(name, 0)
	if err != nil {
		return nil, err
	}
	s.lastSession++
	sess := NewSession(s.lastSession, name)
	sess.sandboxing = s.sandboxing
	s.sessions[sess.ID()] = sess
	s.order = append(s.order, sess.ID())
	s.used[sess.ID()] = s.tick()
	return sess, nil
}

// RenameSession changes a session's name.
func (s *Server) RenameSession(id SessionID, name string) error {
	sess, ok := s.sessions[id]
	if !ok {
		return fmt.Errorf("rename session %d: %w", id, ErrUnknownSession)
	}
	name, err := s.checkName(name, id)
	if err != nil {
		return err
	}
	sess.name = name
	return nil
}

// MoveSession lists a session just before another, or last when before is
// zero.
func (s *Server) MoveSession(id, before SessionID) error {
	from := slices.Index(s.order, id)
	if from < 0 {
		return fmt.Errorf("move session %d: %w", id, ErrUnknownSession)
	}
	if before != 0 && !slices.Contains(s.order, before) {
		return fmt.Errorf("move session %d before %d: %w", id, before, ErrUnknownSession)
	}
	if id == before {
		return nil
	}
	s.order = slices.Delete(s.order, from, from+1)
	to := len(s.order)
	if before != 0 {
		to = slices.Index(s.order, before)
	}
	s.order = slices.Insert(s.order, to, id)
	return nil
}

// RemoveSession deletes a session. Clients attached to it become detached.
func (s *Server) RemoveSession(id SessionID) error {
	if _, ok := s.sessions[id]; !ok {
		return fmt.Errorf("remove session %d: %w", id, ErrUnknownSession)
	}
	delete(s.sessions, id)
	delete(s.used, id)
	s.order = slices.DeleteFunc(s.order, func(o SessionID) bool { return o == id })
	for _, c := range s.clients {
		if c.Session == id {
			c.Session = 0
		}
	}
	return nil
}

// Session returns a session by ID.
func (s *Server) Session(id SessionID) (*Session, bool) {
	sess, ok := s.sessions[id]
	return sess, ok
}

// SessionByName returns a session by name.
func (s *Server) SessionByName(name string) (*Session, bool) {
	for _, sess := range s.sessions {
		if sess.Name() == name {
			return sess, true
		}
	}
	return nil, false
}

// Sessions returns every session in the order they are listed.
func (s *Server) Sessions() []*Session {
	out := make([]*Session, len(s.order))
	for i, id := range s.order {
		out[i] = s.sessions[id]
	}
	return out
}

// Len returns the number of sessions.
func (s *Server) Len() int { return len(s.sessions) }

// MostRecentSession returns the most recently used session other than exclude, and none
// that is ending: whoever went there would be thrown out with its last program.
func (s *Server) MostRecentSession(exclude SessionID) (*Session, bool) {
	var best *Session
	for id, sess := range s.sessions {
		if id == exclude || sess.Ending() {
			continue
		}
		if best == nil || s.used[id] > s.used[best.ID()] {
			best = sess
		}
	}
	return best, best != nil
}

// SessionAfter returns the session delta places from id, wrapping around.
func (s *Server) SessionAfter(id SessionID, delta int) (*Session, bool) {
	list := s.Sessions()
	for i, sess := range list {
		if sess.ID() == id {
			n := len(list)
			return list[((i+delta)%n+n)%n], true
		}
	}
	return nil, false
}

// SessionForPane returns the session showing a pane.
func (s *Server) SessionForPane(p PaneID) (*Session, bool) {
	for _, sess := range s.sessions {
		if _, ok := sess.WindowForPane(p); ok {
			return sess, true
		}
	}
	return nil, false
}

// NewPaneID allocates a pane ID that is unique across all sessions.
func (s *Server) NewPaneID() PaneID {
	s.lastPane++
	return s.lastPane
}

// Infos describes every session in the order they are listed.
func (s *Server) Infos() []SessionInfo {
	sessions := s.Sessions()
	out := make([]SessionInfo, len(sessions))
	for i, sess := range sessions {
		out[i] = SessionInfo{
			ID:      sess.ID(),
			Name:    sess.Name(),
			Windows: sess.Len(),
			Clients: len(s.ClientsOf(sess.ID())),
		}
	}
	return out
}

// AddClient registers a client that is not yet attached.
func (s *Server) AddClient(id ClientID) {
	s.clients[id] = &Client{ID: id, active: s.tick()}
}

// RemoveClient forgets a client.
func (s *Server) RemoveClient(id ClientID) {
	delete(s.clients, id)
}

// Client returns a connected client.
func (s *Server) Client(id ClientID) (Client, bool) {
	c, ok := s.clients[id]
	if !ok {
		return Client{}, false
	}
	return *c, true
}

// Attach points a client at a session.
func (s *Server) Attach(client ClientID, session SessionID) error {
	c, ok := s.clients[client]
	if !ok {
		return fmt.Errorf("attach client %d: %w", client, ErrUnknownClient)
	}
	if _, ok := s.sessions[session]; !ok {
		return fmt.Errorf("attach to session %d: %w", session, ErrUnknownSession)
	}
	c.Session = session
	s.Touch(client)
	return nil
}

// SetClientSize records how much space a client has for windows.
func (s *Server) SetClientSize(client ClientID, size Size) {
	if c, ok := s.clients[client]; ok {
		c.Size = size
	}
}

// SetClientPID records which process a client is.
func (s *Server) SetClientPID(client ClientID, pid int) {
	if c, ok := s.clients[client]; ok {
		c.PID = pid
	}
}

// SetClientFocus records whether a client's terminal has desktop focus, and
// whether it shows another machine.
func (s *Server) SetClientFocus(client ClientID, focused, aside bool) {
	c, ok := s.clients[client]
	if !ok {
		return
	}
	c.Background, c.Aside = !focused, aside
	if focused && aside {
		c.cameAside = s.tick()
	}
}

// SetClientSilent records whether a client's machine has stopped answering.
func (s *Server) SetClientSilent(client ClientID, silent bool) {
	if c, ok := s.clients[client]; ok {
		c.Silent = silent
	}
}

// Looking reports whether someone can see what the client shows: its terminal
// has desktop focus and shows this machine, and the client's machine answers.
func (c Client) Looking() bool { return !c.Background && !c.Aside && !c.Silent }

// Watched reports whether a client that shows the session is Looking.
func (s *Server) Watched(session SessionID) bool {
	for _, c := range s.clients {
		if c.Session == session && c.Looking() {
			return true
		}
	}
	return false
}

// MostRecentClient returns the attached client used last, the one in front
// of the user. One that is Silent is that only if there is no other. It reports
// false when none is attached.
func (s *Server) MostRecentClient() (Client, bool) {
	if c, ok := s.mostRecentClient(func(c *Client) bool { return c.Session != 0 && !c.Silent }); ok {
		return c, true
	}
	return s.mostRecentClient(func(c *Client) bool { return c.Session != 0 })
}

// ClientToNotify returns the client in front of the user, to tell of an agent
// that needs them. It is the one used last of those that show this machine, as
// long as someone is Looking there. If no one is, one whose terminal has desktop
// focus and shows another machine goes before it. It reports false when there is
// none.
func (s *Server) ClientToNotify() (Client, bool) {
	shows := func(c *Client) bool { return c.Session != 0 && !c.Aside }
	for _, c := range s.clients {
		if shows(c) && c.Looking() {
			return s.mostRecentClient(func(c *Client) bool { return shows(c) && !c.Silent })
		}
	}
	if c, ok := s.mostRecentAside(func(c *Client) bool { return !c.Background && !c.Silent }); ok {
		return c, true
	}
	if c, ok := s.mostRecentClient(func(c *Client) bool { return shows(c) && !c.Silent }); ok {
		return c, true
	}
	if c, ok := s.mostRecentAside(func(c *Client) bool { return !c.Silent }); ok {
		return c, true
	}
	return s.mostRecentClient(shows)
}

func (s *Server) mostRecentAside(ok func(*Client) bool) (Client, bool) {
	return s.latestClient(func(c *Client) bool { return c.Aside && ok(c) }, func(c *Client) uint64 { return c.cameAside })
}

// MostRecentClientOf returns the client used last of those attached to
// session. It reports false when none is.
func (s *Server) MostRecentClientOf(session SessionID) (Client, bool) {
	return s.mostRecentClient(func(c *Client) bool { return c.Session == session })
}

func (s *Server) mostRecentClient(ok func(*Client) bool) (Client, bool) {
	return s.latestClient(ok, func(c *Client) uint64 { return c.active })
}

func (s *Server) latestClient(ok func(*Client) bool, at func(*Client) uint64) (Client, bool) {
	var best *Client
	for _, c := range s.clients {
		if !ok(c) {
			continue
		}
		// By ID when none was ever turned to, so that it is always the same one.
		if best == nil || at(c) > at(best) || at(c) == at(best) && c.ID > best.ID {
			best = c
		}
	}
	if best == nil {
		return Client{}, false
	}
	return *best, true
}

// Touch marks a client, and the session it views, as just used.
func (s *Server) Touch(client ClientID) {
	c, ok := s.clients[client]
	if !ok {
		return
	}
	now := s.tick()
	c.active = now
	if c.Session != 0 {
		s.used[c.Session] = now
	}
}

// ClientsOf returns the clients attached to a session, in ID order.
func (s *Server) ClientsOf(session SessionID) []ClientID {
	var out []ClientID
	for id, c := range s.clients {
		if c.Session == session {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// AreaFor returns the size of the most recently active client attached to
// session with a known size, or false if there is none.
func (s *Server) AreaFor(session SessionID) (Size, bool) {
	var best *Client
	for _, c := range s.clients {
		if c.Session != session || c.Size == (Size{}) {
			continue
		}
		if best == nil || c.active > best.active {
			best = c
		}
	}
	if best == nil {
		return Size{}, false
	}
	return best.Size, true
}

// DefaultArea lays out a detached session when no terminal has given a
// size: a classic terminal less the status bar.
var DefaultArea = Size{W: 80, H: 23}

// DetachedArea lays out a session until someone attaches: the most recently
// active client's size, likely where it will be shown, or else DefaultArea.
func (s *Server) DetachedArea() Size {
	var best *Client
	for _, c := range s.clients {
		if c.Size != (Size{}) && (best == nil || c.active > best.active) {
			best = c
		}
	}
	if best == nil {
		return DefaultArea
	}
	return best.Size
}

func (s *Server) tick() uint64 {
	s.clock++
	return s.clock
}

// checkName validates a name for session self, which may keep its own name.
func (s *Server) checkName(name string, self SessionID) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > maxNameLen || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return "", fmt.Errorf("%q: %w", name, ErrInvalidName)
	}
	if other, ok := s.SessionByName(name); ok && other.ID() != self {
		return "", fmt.Errorf("%q: %w", name, ErrSessionExists)
	}
	return name, nil
}

func (s *Server) freeName() string {
	for n := 1; ; n++ {
		name := strconv.Itoa(n)
		if _, taken := s.SessionByName(name); !taken {
			return name
		}
	}
}

// SessionInfo summarizes a session for listings.
type SessionInfo struct {
	ID      SessionID
	Name    string
	Windows int
	Clients int
}
