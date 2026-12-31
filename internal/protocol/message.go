// Package protocol holds the messages between a floe client and server and
// their encoding over any byte stream.
package protocol

import (
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/stage"
)

// Version must match for a client and server to talk.
const Version = 11

// Message is anything sent over a connection.
type Message interface {
	message()
}

// Hello is the first message a client sends. Build identifies the
// code of the floe, so a client never talks to a server running different code.
//
// Hello and Welcome pass between different releases of floe. Fields may be
// added, which the other side may not know, but none removed or changed.
type Hello struct {
	Version int
	Build   string
	// Survey asks only what the server runs, whatever the client's build. An
	// older server takes it for any other client.
	Survey bool
	// HandOver is the path of a floe of the release Release that the server is to have
	// take its place, with all that it runs. If that works the connection just ends, and
	// Welcome says why otherwise. An older server takes it for any other client.
	HandOver string
	Release  string
}

// Welcome answers Hello. Err is set when the server refuses the client and
// closes the connection.
type Welcome struct {
	Err     string
	Release string
	// Surveyed is set if the server knows what it runs, and Running says what
	// that is, a line each, leaving out shells at their prompt.
	Surveyed bool
	Running  []string
	// Machine is the one the server runs on.
	Machine domain.MachineID
	// Now is its time of day, by which the times it sends are to be read.
	Now time.Time
}

// Ping asks for a Pong, to tell a connection that is quiet from one that is
// dead. Only a client on another machine sends it.
type Ping struct{}

// Pong answers a Ping.
type Pong struct{}

// Apply carries a command from a client that does not wait for its result.
// If it fails, an Event carrying CommandFailed says so.
type Apply struct {
	Command domain.Command
}

// CommandRequest carries a command from a client that waits for its
// result. It keeps its place among Apply messages.
type CommandRequest struct {
	ID      uint64
	Command domain.Command
}

// CommandReply answers a CommandRequest.
type CommandReply struct {
	ID     uint64
	Result domain.Result
}

// Event carries an event to a client.
type Event struct {
	Event domain.Event
}

// ScreenUpdate brings the last screen that the client got of a pane up to
// date. The server sends them unasked after a GridRequest, but only so many
// that the client has not said Seen to, each with all that changed since the
// last: a slow client or link skips what it has no time for.
type ScreenUpdate struct {
	Pane  domain.PaneID
	Seq   uint64
	Patch Patch
	State domain.PaneState
	// Gone is set, and the rest is not, once the pane is.
	Gone bool
}

// Seen says that the client has used a pane's screen as of Seq.
type Seen struct {
	Pane domain.PaneID
	Seq  uint64
}

// GridRequest asks for a screenful of a pane from line Top on, or with
// domain.Live for its screen, and for a ScreenUpdate whenever that changes.
type GridRequest struct {
	ID   uint64
	Pane domain.PaneID
	Top  int
}

// GridReply answers a GridRequest. OK is false when the pane is gone.
type GridReply struct {
	ID   uint64
	Pane domain.PaneID
	// Top is what was asked for. Grid has the nearest there was.
	Top   int
	Seq   uint64
	Grid  domain.Grid
	State domain.PaneState
	OK    bool
}

// StateRequest asks for a pane's state.
type StateRequest struct {
	ID   uint64
	Pane domain.PaneID
}

// StateReply answers a StateRequest. OK is false when the pane is gone.
type StateReply struct {
	ID    uint64
	State domain.PaneState
	OK    bool
}

// TextRequest asks for a pane's text from one place to another, both included,
// or with Lines all of the rows they are on.
type TextRequest struct {
	ID       uint64
	Pane     domain.PaneID
	From, To domain.Place
	Lines    bool
}

// SearchRequest asks where Query is on a pane's lines. It ends the search
// before it.
type SearchRequest struct {
	ID    uint64
	Pane  domain.PaneID
	Query string
}

// HistoryReply answers a TextRequest or a SearchRequest.
type HistoryReply struct {
	ID      uint64
	History domain.History
}

// CanRecord offers to profile the client's process when the server says Record.
type CanRecord struct {
	Process string
}

// RecordRequest asks the server for a profile of itself and of every client
// that sent CanRecord, all over the same time, in files in Dir.
type RecordRequest struct {
	ID  uint64
	Dir string
	For time.Duration
}

// RecordReply answers a RecordRequest once all are done, the server's first.
type RecordReply struct {
	ID         uint64
	Recordings []stage.Recording
}

// Record has a client profile itself now.
type Record struct {
	ID  uint64
	Dir string
	For time.Duration
}

// Recorded answers a Record.
type Recorded struct {
	ID        uint64
	Recording stage.Recording
}

func (Hello) message()          {}
func (Welcome) message()        {}
func (Ping) message()           {}
func (Pong) message()           {}
func (Apply) message()          {}
func (CommandRequest) message() {}
func (CommandReply) message()   {}
func (Event) message()          {}
func (ScreenUpdate) message()   {}
func (Seen) message()           {}
func (GridRequest) message()    {}
func (GridReply) message()      {}
func (StateRequest) message()   {}
func (StateReply) message()     {}
func (TextRequest) message()    {}
func (SearchRequest) message()  {}
func (HistoryReply) message()   {}
func (CanRecord) message()      {}
func (RecordRequest) message()  {}
func (RecordReply) message()    {}
func (Record) message()         {}
func (Recorded) message()       {}
