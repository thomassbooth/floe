package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
)

// node is a JSON value that remembers the order of its object's keys, so
// a settings file comes back with its keys where its owner put them.
type node struct {
	// members is set for an object, items for an array, and scalar for
	// anything else, as a string, json.Number, bool or nil.
	members []member
	items   []*node
	scalar  any
	kind    nodeKind
}

type nodeKind int

const (
	scalarNode nodeKind = iota
	objectNode
	arrayNode
)

// member is one key of an object and its value.
type member struct {
	key   string
	value *node
}

// parseJSON reads one JSON value, keeping the order of object keys.
func parseJSON(data []byte) (*node, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	n, err := parseNode(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("unexpected text after the JSON value")
	}
	return n, nil
}

func parseNode(dec *json.Decoder) (*node, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch tok {
	case json.Delim('{'):
		n := &node{kind: objectNode}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			value, err := parseNode(dec)
			if err != nil {
				return nil, err
			}
			n.members = append(n.members, member{key: key.(string), value: value})
		}
		_, err := dec.Token() // the closing brace
		return n, err
	case json.Delim('['):
		n := &node{kind: arrayNode}
		for dec.More() {
			item, err := parseNode(dec)
			if err != nil {
				return nil, err
			}
			n.items = append(n.items, item)
		}
		_, err := dec.Token()
		return n, err
	}
	return &node{scalar: tok}, nil
}

// object makes an empty object.
func object() *node { return &node{kind: objectNode} }

// get returns the value of an object's key.
func (n *node) get(key string) (*node, bool) {
	if n == nil || n.kind != objectNode {
		return nil, false
	}
	for _, m := range n.members {
		if m.key == key {
			return m.value, true
		}
	}
	return nil, false
}

// set gives an object's key a value, in its place if it has one, or else
// at the end.
func (n *node) set(key string, value *node) {
	for i, m := range n.members {
		if m.key == key {
			n.members[i].value = value
			return
		}
	}
	n.members = append(n.members, member{key: key, value: value})
}

// remove deletes an object's key.
func (n *node) remove(key string) {
	for i, m := range n.members {
		if m.key == key {
			n.members = append(n.members[:i], n.members[i+1:]...)
			return
		}
	}
}

// str returns a string scalar.
func (n *node) str() (string, bool) {
	if n == nil {
		return "", false
	}
	s, ok := n.scalar.(string)
	return s, ok && n.kind == scalarNode
}

// encode writes the value as JSON indented by two spaces, as Claude Code
// writes its settings, ending with a newline.
func (n *node) encode() []byte {
	var b strings.Builder
	n.write(&b, "")
	b.WriteByte('\n')
	return []byte(b.String())
}

func (n *node) write(b *strings.Builder, indent string) {
	inner := indent + "  "
	switch n.kind {
	case objectNode:
		if len(n.members) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteString("{\n")
		for i, m := range n.members {
			b.WriteString(inner)
			writeScalar(b, m.key)
			b.WriteString(": ")
			m.value.write(b, inner)
			if i < len(n.members)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(indent + "}")
	case arrayNode:
		if len(n.items) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteString("[\n")
		for i, item := range n.items {
			b.WriteString(inner)
			item.write(b, inner)
			if i < len(n.items)-1 {
				b.WriteByte(',')
			}
			b.WriteByte('\n')
		}
		b.WriteString(indent + "]")
	default:
		writeScalar(b, n.scalar)
	}
}

// writeScalar writes a string, number, bool or null, leaving characters
// such as < and & as they are rather than escaping them for HTML.
func writeScalar(b *strings.Builder, v any) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		// Only strings, json.Number, bool and nil get here.
		panic(fmt.Sprintf("encode %v: %v", v, err))
	}
	b.WriteString(strings.TrimSuffix(buf.String(), "\n"))
}
