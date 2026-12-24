package remote

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/protocol"
	"github.com/thomassbooth/floe/internal/stage"
)

// Record profiles the process it runs in, into files in dir, for d or until
// ctx is done.
type Record func(ctx context.Context, dir string, d time.Duration) stage.Recording

// recordGrace is how long past the end of a recording to wait for a client's.
const recordGrace = 5 * time.Second

// recordAll has the server and every client that can record at the same time.
func (s *Server) recordAll(ctx context.Context, req protocol.RecordRequest) []stage.Recording {
	asked := make(map[uint64]<-chan stage.Recording)
	s.mu.Lock()
	for conn, process := range s.recorders {
		s.nextRecord++
		id, got := s.nextRecord, make(chan stage.Recording, 1)
		s.recordings[id] = recording{conn: conn, process: process, got: got}
		asked[id] = got
		// A client that reads nothing must not hold up the rest.
		go func() { _ = conn.Send(protocol.Record{ID: id, Dir: req.Dir, For: req.For}) }()
	}
	s.mu.Unlock()

	all := []stage.Recording{s.record(ctx, req.Dir, req.For)}
	grace, cancel := context.WithTimeout(ctx, recordGrace)
	defer cancel()
	defer context.AfterFunc(grace, func() {
		for id := range asked {
			s.recorded(id, stage.Recording{Err: "did not answer in time"})
		}
	})()
	for _, got := range asked {
		all = append(all, <-got)
	}
	slices.SortFunc(all[1:], func(a, b stage.Recording) int { return strings.Compare(a.Process, b.Process) })
	return all
}

// recording is one a client was asked for. got receives exactly one answer:
// the client's, or why there is none.
type recording struct {
	conn    *protocol.Conn
	process string
	got     chan<- stage.Recording
}

func (s *Server) recorded(id uint64, r stage.Recording) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w, ok := s.recordings[id]; ok {
		delete(s.recordings, id)
		r.Process = w.process
		w.got <- r
	}
}

func (s *Server) canRecord(conn *protocol.Conn, process string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recorders[conn] = process
}

// stopRecording must be called with mu held.
func (s *Server) stopRecording(conn *protocol.Conn) {
	delete(s.recorders, conn)
	for id, w := range s.recordings {
		if w.conn == conn {
			delete(s.recordings, id)
			w.got <- stage.Recording{Process: w.process, Err: "detached while recording"}
		}
	}
}

// OfferRecording lets the server ask this client, called process, to record.
func (c *Client) OfferRecording(process string, record Record) {
	c.mu.Lock()
	c.record = record
	c.mu.Unlock()
	c.out.Push(protocol.CanRecord{Process: process})
}

func (c *Client) recordFor(m protocol.Record) {
	c.mu.Lock()
	record := c.record
	c.mu.Unlock()
	if record == nil {
		return
	}
	c.out.Push(protocol.Recorded{ID: m.ID, Recording: record(context.Background(), m.Dir, m.For)})
}

// RecordProfiles has the server and all clients that offer to record for d,
// into files in dir, and returns what each recorded, the server first.
func (c *Client) RecordProfiles(dir string, d time.Duration) ([]stage.Recording, error) {
	m, ok := c.ask(func(req uint64) protocol.Message {
		return protocol.RecordRequest{ID: req, Dir: dir, For: d}
	})
	if !ok {
		return nil, ErrLostServer
	}
	all := m.(protocol.RecordReply).Recordings
	if len(all) == 0 {
		return nil, errors.New("the floe server recorded nothing")
	}
	return all, nil
}
