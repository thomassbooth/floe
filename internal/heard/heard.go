// Package heard has the type of what an agent says, which nobody can pass on without saying
// to whom.
package heard

import (
	"bytes"
	"encoding/binary"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
)

// Sandbox is the one that something was heard from, by the pane where it began, or Nowhere.
type Sandbox int

const (
	// Nowhere is outside of any sandbox.
	Nowhere Sandbox = 0
	// Unknown is one from before a restart, which no agent is in any more.
	Unknown Sandbox = -1
)

// Heard is what an agent says, or what floe read or named on its word, together with the
// sandbox that it may come from. Its fields are out of reach of all other packages, the domain
// too. So code that would type it into an agent, or tell one of it, does not compile unless it
// takes one of the ways out below, each of which says to whom it goes.
type Heard[T comparable] struct {
	value T
	from  Sandbox
}

// Text is the most of what there is.
type Text = Heard[string]

// From is what was heard in a sandbox, or Nowhere. Nothing at all is from nowhere.
func From[T comparable](s Sandbox, v T) Heard[T] {
	h := Heard[T]{value: v}
	if h.Any() {
		h.from = s
	}
	return h
}

// Outside is what was heard outside of any sandbox, or what floe says itself.
func Outside[T comparable](v T) Heard[T] { return Heard[T]{value: v} }

// Within gives it back to those in a sandbox, or Nowhere, if they may have it: anyone may have
// what comes from outside, and only those in the same sandbox the rest.
func (h Heard[T]) Within(s Sandbox) (v T, ok bool) {
	if h.from == Nowhere || h.from == s && s != Unknown {
		return h.value, true
	}
	return v, false
}

// Or is Within, or a neutral reference to it, in floe's own words, for all others.
func (h Heard[T]) Or(s Sandbox, reference T) T {
	if v, ok := h.Within(s); ok {
		return v
	}
	return reference
}

// Cleaner is a value other than a string that can be made fit for a screen.
type Cleaner[T any] interface{ Clean() T }

// ForUser is for the user's own screen and the commands that they run. What comes from a
// sandbox has nothing left in it that a terminal could act on.
func (h Heard[T]) ForUser() T {
	if h.from == Nowhere {
		return h.value
	}
	switch v := any(h.value).(type) {
	case string:
		return any(strings.Map(func(r rune) rune {
			if r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
				return -1
			}
			return r
		}, v)).(T)
	case Cleaner[T]:
		return v.Clean()
	}
	return h.value
}

// ForFile is for a file of floe's own, which keeps where it is from as well.
func (h Heard[T]) ForFile() (T, Sandbox) { return h.value, h.from }

// From is the sandbox that it may come from.
func (h Heard[T]) From() Sandbox { return h.from }

// AlsoFrom is the same for what a sandbox had a part in as well, unless it is from one already.
func (h Heard[T]) AlsoFrom(s Sandbox) Heard[T] {
	if h.from == Nowhere && h.Any() {
		h.from = s
	}
	return h
}

// Any reports whether there is anything.
func (h Heard[T]) Any() bool {
	var none T
	return h.value != none
}

// Trimmed is the same with its value cut to what floe keeps, from where it was.
func (h Heard[T]) Trimmed(cut func(T) T) Heard[T] {
	return From(h.from, cut(h.value))
}

// AfterRestart is the same once its sandbox is no more.
func (h Heard[T]) AfterRestart() Heard[T] {
	h.from = h.from.AfterRestart()
	return h
}

// AfterRestart is what is left of a sandbox then.
func (s Sandbox) AfterRestart() Sandbox {
	if s == Nowhere {
		return Nowhere
	}
	return Unknown
}

// Format keeps fmt from printing the fields as they are.
func (h Heard[T]) Format(f fmt.State, verb rune) {
	if h.from != Nowhere {
		_, _ = io.WriteString(f, "(from inside a sandbox)")
		return
	}
	_, _ = fmt.Fprintf(f, fmt.FormatString(f, verb), h.value)
}

// GobEncode implements gob.GobEncoder, by which it goes to the user's own client. First comes
// where it is from. A text follows as it is, as an encoder of its own for each would take long.
func (h Heard[T]) GobEncode() ([]byte, error) {
	out := binary.AppendVarint(nil, int64(h.from))
	if text, ok := any(h.value).(string); ok {
		return append(out, text...), nil
	}
	b := bytes.NewBuffer(out)
	err := gob.NewEncoder(b).Encode(&h.value)
	return b.Bytes(), err
}

// GobDecode implements gob.GobDecoder.
func (h *Heard[T]) GobDecode(raw []byte) error {
	from, n := binary.Varint(raw)
	if n <= 0 {
		return errors.New("heard: it does not say where it is from")
	}
	h.from = Sandbox(from)
	if text, ok := any(&h.value).(*string); ok {
		*text = string(raw[n:])
		return nil
	}
	return gob.NewDecoder(bytes.NewReader(raw[n:])).Decode(&h.value)
}
