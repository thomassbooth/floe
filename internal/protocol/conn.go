package protocol

import (
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/stage"
)

// Conn sends and receives messages over a byte stream. Send is safe to call
// from several goroutines; Receive must be called from one at a time.
type Conn struct {
	rwc io.ReadWriteCloser
	dec *gob.Decoder

	mu  sync.Mutex
	enc *gob.Encoder
}

// envelope wraps every message, so its type travels with it.
type envelope struct {
	Message Message
}

// NewConn speaks the protocol over rwc. Closing the Conn closes rwc.
func NewConn(rwc io.ReadWriteCloser) *Conn {
	return &Conn{rwc: rwc, dec: gob.NewDecoder(rwc), enc: gob.NewEncoder(rwc)}
}

// Send writes a message.
func (c *Conn) Send(m Message) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer stage.Send.Begin().End()
	if err := c.enc.Encode(envelope{Message: portable(m)}); err != nil {
		return fmt.Errorf("send %T: %w", m, err)
	}
	return nil
}

// Receive reads the next message, or io.EOF once the other side has closed.
func (c *Conn) Receive() (Message, error) {
	var e envelope
	if err := c.dec.Decode(&e); err != nil {
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, io.EOF
		}
		return nil, fmt.Errorf("receive: %w", err)
	}
	if e.Message == nil {
		return nil, errors.New("receive: empty message")
	}
	return e.Message, nil
}

// Close closes the connection; a Receive in progress returns.
func (c *Conn) Close() error {
	return c.rwc.Close()
}

// Error is an error that crossed the connection. Its text survives, and
// which of the domain's named errors it was.
type Error struct {
	Text string
	// Named has the words of each of domain.NamedErrors that the error was.
	Named []string
}

func (e Error) Error() string { return e.Text }

// Is makes errors.Is find the named errors it was, as on the side it is from.
func (e Error) Is(target error) bool {
	if len(e.Named) == 0 {
		return false
	}
	// Only for one of them, not for whatever reads the same.
	for _, named := range domain.NamedErrors() {
		if named == target {
			return slices.Contains(e.Named, named.Error())
		}
	}
	return false
}

// portable replaces errors inside events and results with Error, since an
// error's own type usually cannot be encoded.
func portable(m Message) Message {
	if r, ok := m.(CommandReply); ok {
		r.Result.Err = portableErr(r.Result.Err)
		return r
	}
	if r, ok := m.(HistoryReply); ok {
		r.History.Err = portableErr(r.History.Err)
		return r
	}
	ev, ok := m.(Event)
	if !ok {
		return m
	}
	switch e := ev.Event.(type) {
	case domain.CommandFailed:
		e.Err = portableErr(e.Err)
		ev.Event = e
	case domain.Detached:
		e.Err = portableErr(e.Err)
		ev.Event = e
	}
	return ev
}

func portableErr(err error) error {
	if err == nil {
		return nil
	}
	e := Error{Text: err.Error()}
	for _, named := range domain.NamedErrors() {
		if errors.Is(err, named) {
			e.Named = append(e.Named, named.Error())
		}
	}
	return e
}
