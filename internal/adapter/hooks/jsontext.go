package hooks

import (
	"bytes"
	"slices"
	"strings"
)

// Settings that a user may have written comments in, or laid out in a way of
// their own, are changed as text: a value is put in or cut out, and every other
// byte stays.

// place is where a JSON value is in a text. Its items are in the order of those
// in a node, and a member's starts at its key.
type place struct {
	start, end int
	items      []*place
	// value is that of a member of an object.
	value *place
}

// withoutComments blanks comments, so that every other byte stays in its place.
func withoutComments(data []byte) []byte {
	out := bytes.Clone(data)
	for i := 0; i < len(out); {
		end := 0
		switch {
		case out[i] == '"':
			i = stringEnd(out, i)
			continue
		case bytes.HasPrefix(out[i:], []byte("//")):
			if end = bytes.IndexByte(out[i:], '\n'); end < 0 {
				end = len(out) - i
			}
			end += i
		case bytes.HasPrefix(out[i:], []byte("/*")):
			n := bytes.Index(out[i+2:], []byte("*/"))
			if n < 0 {
				return out // which is no JSON
			}
			end = i + 2 + n + 2
		default:
			i++
			continue
		}
		for ; i < end; i++ {
			if out[i] != '\n' && out[i] != '\r' {
				out[i] = ' '
			}
		}
	}
	return out
}

// stringEnd is just past the string that starts at i.
func stringEnd(data []byte, i int) int {
	for i++; i < len(data) && data[i] != '"'; i++ {
		if data[i] == '\\' {
			i++
		}
	}
	return min(i+1, len(data))
}

// findPlaces expects valid JSON.
func findPlaces(plain []byte) *place {
	p, _ := findPlace(plain, skipSpace(plain, 0))
	return p
}

func findPlace(plain []byte, i int) (p *place, end int) {
	p = &place{start: i}
	switch c := plain[i]; c {
	case '{', '[':
		i = skipSpace(plain, i+1)
		for plain[i] != '}' && plain[i] != ']' {
			var item *place
			if c == '{' {
				item = &place{start: i}
				i = skipSpace(plain, stringEnd(plain, i)) + 1 // the colon
				item.value, i = findPlace(plain, skipSpace(plain, i))
				item.end = i
			} else {
				item, i = findPlace(plain, i)
			}
			p.items = append(p.items, item)
			if i = skipSpace(plain, i); plain[i] == ',' {
				i = skipSpace(plain, i+1)
			}
		}
		i++
	case '"':
		i = stringEnd(plain, i)
	default:
		for i < len(plain) && !strings.ContainsRune(" \t\r\n,]}", rune(plain[i])) {
			i++
		}
	}
	p.end = i
	return p, i
}

func skipSpace(data []byte, i int) int {
	for i < len(data) && strings.IndexByte(" \t\r\n", data[i]) >= 0 {
		i++
	}
	return i
}

// at follows the indexes of a path from the top. A member stands for its value.
func (p *place) at(path []int) *place {
	for _, i := range path {
		if p = p.items[i]; p.value != nil {
			p = p.value
		}
	}
	return p
}

// textEnd is where the text before i ends, comments included.
func textEnd(data []byte, i int) int {
	return len(bytes.TrimRight(data[:i], " \t\r\n"))
}

// cutItem takes out what is at a path, with the comma that it no longer needs.
func cutItem(data []byte, path []int) []byte {
	plain := withoutComments(data)
	last := len(path) - 1
	in, i := findPlaces(plain).at(path[:last]), path[last]
	item := in.items[i]
	comma := skipSpace(plain, item.end)
	if plain[comma] != ',' {
		comma = -1
		if i > 0 {
			comma = skipSpace(plain, in.items[i-1].end)
		}
	}
	from, to := textEnd(data, item.start), item.end
	line, _, _ := bytes.Cut(data[to:], []byte("\n"))
	if plain[from-1] != data[from-1] && len(bytes.Trim(line, ", \t\r")) > 0 {
		// What follows must not end up in the comment before it.
		from = item.start
	}
	var out []byte
	switch {
	case comma < 0:
		out = slices.Concat(data[:from], data[to:])
	case comma < from:
		out = slices.Concat(data[:comma], data[comma+1:from], data[to:])
	default:
		out = slices.Concat(data[:from], data[to:comma], data[comma+1:])
	}
	if rest := skipSpace(out, in.start+1); len(in.items) == 1 && (out[rest] == '}' || out[rest] == ']') {
		out = slices.Delete(out, in.start+1, rest)
	}
	return out
}

// addItem puts a value last in the object or list at a path. It goes on a line
// of its own, indented as what is next to it or else around it. An object wants
// a key.
func addItem(data []byte, path []int, key string, value *node) []byte {
	in := findPlaces(withoutComments(data)).at(path)
	unit := indentUnit(data)
	outer := indentAt(data, in.start)
	inner := outer + unit
	end := in.end - 1
	at := textEnd(data, end)
	tail := ""
	if n := len(in.items); n > 0 {
		if first := in.items[0].start; startsLine(data, first) {
			inner = indentAt(data, first)
		}
	} else if at == in.start+1 || !bytes.Contains(data[at:end], []byte("\n")) {
		tail = "\n" + outer
	}

	var b strings.Builder
	b.WriteString("\n" + inner)
	if key != "" {
		writeScalar(&b, key)
		b.WriteString(": ")
	}
	var text strings.Builder
	value.write(&text, "")
	for i, line := range strings.Split(text.String(), "\n") {
		if i > 0 {
			b.WriteString("\n" + inner)
		}
		bare := strings.TrimLeft(line, " ")
		b.WriteString(strings.Repeat(unit, (len(line)-len(bare))/2) + bare)
	}
	if tail != "" {
		b.WriteString(tail)
		data = slices.Concat(data[:at], data[end:])
	}
	out := slices.Concat(data[:at], []byte(b.String()), data[at:])
	if n := len(in.items); n > 0 {
		out = slices.Insert(out, in.items[n-1].end, ',')
	}
	return out
}

// indentUnit is how far the settings indent what is in them.
func indentUnit(data []byte) string {
	if root := findPlaces(withoutComments(data)); len(root.items) > 0 && startsLine(data, root.items[0].start) {
		if unit := indentAt(data, root.items[0].start); unit != "" {
			return unit
		}
	}
	return "  "
}

// indentAt is the indent of the line that i is on.
func indentAt(data []byte, i int) string {
	line := data[bytes.LastIndexByte(data[:i], '\n')+1 : i]
	return string(line[:len(line)-len(bytes.TrimLeft(line, " \t"))])
}

func startsLine(data []byte, i int) bool {
	line := bytes.LastIndexByte(data[:i], '\n') + 1
	return line > 0 && len(bytes.TrimSpace(data[line:i])) == 0
}
