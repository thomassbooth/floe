package hooks

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

// node is a JSON value that keeps its keys in the order the user put them.
type node struct {
	// scalar is a string, json.Number, bool or nil.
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

type member struct {
	key   string
	value *node
}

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

func object() *node { return &node{kind: objectNode} }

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

// index is where a member is, or -1.
func (n *node) index(key string) int {
	return slices.IndexFunc(n.members, func(m member) bool { return m.key == key })
}

func (n *node) set(key string, value *node) {
	for i, m := range n.members {
		if m.key == key {
			n.members[i].value = value
			return
		}
	}
	n.members = append(n.members, member{key: key, value: value})
}

func (n *node) remove(key string) {
	for i, m := range n.members {
		if m.key == key {
			n.members = append(n.members[:i], n.members[i+1:]...)
			return
		}
	}
}

func (n *node) str() (string, bool) {
	if n == nil {
		return "", false
	}
	s, ok := n.scalar.(string)
	return s, ok && n.kind == scalarNode
}

// encode indents by two spaces, as Claude Code writes its settings.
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

// writeScalar leaves < and & unescaped, unlike json.Marshal.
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
