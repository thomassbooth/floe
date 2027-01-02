// Package gate is the protocol between a program in a sandbox and the floe server: the
// requests it can make, what comes back, and their encoding as lines of JSON. docs/gate.md
// describes it. Whoever writes the requests is not to be trusted, so nothing here keeps more
// than a line, and all that is not in this package is refused.
//
// A request never says which sandbox, process or agent it comes from: the server knows that
// from the socket. Only among the windows of its own sandbox can the sender say which one it is
// in. Whether it may do what it asks is for the server to decide as well.
package gate

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Version is that of the protocol. Each line has it, and both sides refuse any other.
const Version = 1

// Limits on a line, without its line break. maxValues bounds what decoding one can take, as
// "{}" is far shorter than what it stands for.
const (
	MaxRequest = 1 << 20
	MaxReply   = 8 << 20
	// A reply nests deeper, as it can have windows with an agent that asks something.
	maxRequestDepth = 8
	maxReplyDepth   = 10
	maxValues       = 20_000
	// maxID is the last whole number that every reader of JSON can tell from the next.
	maxID = 1 << 53
)

// limits are those on a line that are not the same both ways.
type limits struct{ bytes, depth int }

var (
	ofRequest = limits{MaxRequest, maxRequestDepth}
	ofReply   = limits{MaxReply, maxReplyDepth}
)

// Lines splits what comes over a connection into lines of at most MaxRequest or MaxReply
// bytes. A longer one ends it with bufio.ErrTooLong, as there is no telling what was in it.
func Lines(r io.Reader, most int) *bufio.Scanner {
	s := bufio.NewScanner(r)
	s.Buffer(nil, most+1)
	return s
}

// envelope is a line. With is the request or reply that Do names.
type envelope struct {
	V    int             `json:"v"`
	ID   uint64          `json:"id"`
	Do   string          `json:"do"`
	With json.RawMessage `json:"with"`
}

// EncodeRequest returns the line that makes a request, with its line break, or a Refused if
// the server would refuse it. Replies to it have the same id, which is not 0.
func EncodeRequest(id uint64, r Request) ([]byte, error) {
	if id == 0 || id > maxID {
		return nil, errID
	}
	if err := problem(r); err != nil {
		return nil, err
	}
	return encode(id, r.name(), r, ofRequest)
}

// DecodeRequest reads a line that someone in a sandbox wrote. An error is always a Refused
// that can be sent back as it is, to id, which is 0 if the line does not say.
func DecodeRequest(line []byte) (id uint64, r Request, err error) {
	id, r, err = decode(line, ofRequest, requests)
	if err == nil && id == 0 {
		err = errID
	}
	if err == nil {
		err = problem(r)
	}
	if err != nil {
		return id, nil, err
	}
	return id, r, nil
}

var errID = refuse(BadRequest, `"id" must be a whole number from 1 to %d`, uint64(maxID))

// EncodeReply returns the line that replies to the request with an id, with its line break.
// The id is 0 for a line that did not say its own. What is not UTF-8 in it is replaced. The error is a Refused to send in its place.
func EncodeReply(id uint64, r Reply) ([]byte, error) {
	return encode(id, r.name(), r, ofReply)
}

// DecodeReply reads a line that the server wrote. An error is a Refused. Refused is itself a
// reply as well, and then there is no error.
func DecodeReply(line []byte) (id uint64, r Reply, err error) {
	return decode(line, ofReply, replies)
}

func encode(id uint64, name string, with any, most limits) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err := enc.Encode(struct {
		V    int    `json:"v"`
		ID   uint64 `json:"id"`
		Do   string `json:"do"`
		With any    `json:"with"`
	}{Version, id, name, with})
	if err != nil {
		return nil, refuse(BadRequest, "%s: %v", name, err)
	}
	line := b.Bytes()
	if err := shape(line[:len(line)-1], most); err != nil {
		return nil, err
	}
	return line, nil
}

func decode[M any](line []byte, most limits, known []kind[M]) (id uint64, m M, err error) {
	if err := shape(line, most); err != nil {
		return 0, m, err
	}
	// Another version may have other fields, so it has to be known before those count.
	var e envelope
	err = json.Unmarshal(line, &e)
	if e.ID > maxID {
		e.ID = 0
	}
	if err != nil {
		return e.ID, m, explain("the line", err)
	}
	if e.V != Version {
		return e.ID, m, refuse(OtherVersion, `this floe speaks version %d of the protocol, and the line is of version %d`, Version, e.V)
	}
	if err := strictly(line, &e); err != nil {
		return e.ID, m, explain("the line", err)
	}
	if e.ID > maxID {
		return 0, m, errID
	}
	for _, k := range known {
		if k.name != e.Do {
			continue
		}
		if len(e.With) == 0 {
			e.With = json.RawMessage("{}")
		}
		if m, err = k.read(e.With); err != nil {
			var none M
			return e.ID, none, explain(k.name, err)
		}
		return e.ID, m, nil
	}
	return e.ID, m, refuse(Unknown, "there is no %q here", brief(e.Do))
}

// kind is a request or a reply that there is.
type kind[M any] struct {
	name string
	read func(json.RawMessage) (M, error)
}

func kindOf[M interface{ name() string }, T any]() kind[M] {
	var zero T
	return kind[M]{any(zero).(M).name(), func(with json.RawMessage) (M, error) {
		var t T
		err := strictly(with, &t)
		return any(t).(M), err
	}}
}

// strictly refuses a field that is not known: a sender that means something by it would
// otherwise take it that floe does too.
func strictly(data []byte, to any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(to)
}

// shape refuses a line that is too long, too deep or has too many values, before anything
// is made of it. It takes no memory, and leaves it to the decoder whether this is JSON.
func shape(line []byte, most limits) error {
	if len(line) > most.bytes {
		return refuse(TooLong, "a line can have %d bytes at most, and this has %d", most.bytes, len(line))
	}
	// Each value but the first comes after a bracket or a comma.
	depth, values, quoted := 0, 1, false
	for i := 0; i < len(line); i++ {
		switch c := line[i]; {
		case quoted && c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case quoted:
		case c == '{' || c == '[':
			values++
			if depth++; depth > most.depth {
				return refuse(BadRequest, "the line nests deeper than %d", most.depth)
			}
		case c == '}' || c == ']':
			depth--
		case c == ',':
			values++
		}
		if values > maxValues {
			return refuse(TooLong, "a line can have %d values at most", maxValues)
		}
	}
	return nil
}

func explain(what string, err error) error {
	var kind *json.UnmarshalTypeError
	if errors.As(err, &kind) {
		if kind.Field == "" {
			return refuse(BadRequest, "%s: want an object, not %s", what, kind.Value)
		}
		return refuse(BadRequest, "%s: %q cannot be this %s", what, brief(kind.Field), kind.Value)
	}
	return refuse(BadRequest, "%s: %s", what, strings.TrimPrefix(err.Error(), "json: "))
}

// maxRefusal bounds the text of a refusal, which can quote the line.
const maxRefusal = 1000

func refuse(code Code, format string, args ...any) Refused {
	text := fmt.Sprintf(format, args...)
	if len(text) > maxRefusal {
		text = strings.ToValidUTF8(text[:maxRefusal], "") + "..."
	}
	return Refused{Code: code, Text: text}
}

func brief(s string) string {
	if len(s) > maxName {
		return strings.ToValidUTF8(s[:maxName], "") + "..."
	}
	return s
}
