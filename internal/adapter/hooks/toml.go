package hooks

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// tomlTable is a table of a TOML file as it is written: a header and what
// follows up to the next. The first one of a file has no header.
type tomlTable struct {
	// start is where the line of the header begins, and end where that of the
	// last value does end, so that comments after it are not in between.
	start, end int
	path       []string
	// list is set for an element of an array of tables, as [[path]].
	list bool
	// texts are the values that are strings, by their dotted key.
	texts map[string]string
	// keys has the first part of each key.
	keys []string
}

func (t tomlTable) named(name string) bool { return len(t.path) > 0 && t.path[0] == name }

// readTables finds the tables of a TOML file. It is no validator: it reads as
// much as it takes to never mistake what is in a string or a list for a table.
func readTables(data []byte) ([]tomlTable, error) {
	s := &tomlScanner{data: data}
	if bytes.HasPrefix(data, []byte("\xef\xbb\xbf")) {
		s.at = 3
	}
	if i := bytes.IndexByte(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n\n")), '\r'); i >= 0 {
		return nil, s.wrong(i, errors.New("a carriage return on its own"))
	}
	tables := []tomlTable{{texts: map[string]string{}}}
	for {
		s.skip(" \t\r\n")
		if s.done() {
			return tables, nil
		}
		if s.peek() == '#' {
			s.comment()
			continue
		}
		start := s.at
		if s.peek() == '[' {
			t, err := s.header()
			if err != nil {
				return nil, s.wrong(start, err)
			}
			t.start = bytes.LastIndexByte(data[:start], '\n') + 1
			tables = append(tables, t)
		} else {
			t := &tables[len(tables)-1]
			key, text, isText, err := s.pair()
			if err != nil {
				return nil, s.wrong(start, err)
			}
			t.keys = append(t.keys, key[0])
			if isText {
				t.texts[strings.Join(key, ".")] = text
			}
		}
		if err := s.lineEnd(); err != nil {
			return nil, s.wrong(start, err)
		}
		tables[len(tables)-1].end = s.at
	}
}

type tomlScanner struct {
	data []byte
	at   int
}

func (s *tomlScanner) wrong(at int, err error) error {
	return fmt.Errorf("the settings are not valid TOML: line %d: %w", 1+bytes.Count(s.data[:at], []byte("\n")), err)
}

func (s *tomlScanner) done() bool { return s.at >= len(s.data) }

// peek returns 0 at the end.
func (s *tomlScanner) peek() byte {
	if s.done() {
		return 0
	}
	return s.data[s.at]
}

func (s *tomlScanner) skip(any string) {
	for !s.done() && strings.IndexByte(any, s.peek()) >= 0 {
		s.at++
	}
}

func (s *tomlScanner) take(text string) bool {
	if !bytes.HasPrefix(s.data[s.at:], []byte(text)) {
		return false
	}
	s.at += len(text)
	return true
}

func (s *tomlScanner) comment() {
	if i := bytes.IndexByte(s.data[s.at:], '\n'); i >= 0 {
		s.at += i
	} else {
		s.at = len(s.data)
	}
}

// lineEnd takes what may still follow on a line, and its end.
func (s *tomlScanner) lineEnd() error {
	s.skip(" \t\r")
	if s.peek() == '#' {
		s.comment()
	}
	if !s.done() && !s.take("\n") {
		return fmt.Errorf("unexpected %q", s.peek())
	}
	return nil
}

func (s *tomlScanner) header() (tomlTable, error) {
	t := tomlTable{texts: map[string]string{}}
	closing := "]"
	if t.list = s.take("[["); t.list {
		closing = "]]"
	} else {
		s.take("[")
	}
	var err error
	if t.path, err = s.key(); err != nil {
		return t, err
	}
	if !s.take(closing) {
		return t, errors.New("a table's name does not end")
	}
	return t, nil
}

// key reads a dotted key and the space around it.
func (s *tomlScanner) key() ([]string, error) {
	var parts []string
	for {
		s.skip(" \t")
		var part string
		if c := s.peek(); c == '"' || c == '\'' {
			var err error
			if part, err = s.text(false); err != nil {
				return nil, err
			}
		} else {
			start := s.at
			for c := s.peek(); c == '-' || c == '_' || '0' <= c && c <= '9' || 'a' <= c|0x20 && c|0x20 <= 'z'; c = s.peek() {
				s.at++
			}
			if part = string(s.data[start:s.at]); part == "" {
				return nil, errors.New("a key is missing")
			}
		}
		parts = append(parts, part)
		s.skip(" \t")
		if !s.take(".") {
			return parts, nil
		}
	}
}

func (s *tomlScanner) pair() (key []string, text string, isText bool, err error) {
	if key, err = s.key(); err != nil {
		return nil, "", false, err
	}
	if !s.take("=") {
		return nil, "", false, errors.New(`a key has no "="`)
	}
	s.skip(" \t")
	text, isText, err = s.value()
	return key, text, isText, err
}

func (s *tomlScanner) value() (text string, isText bool, err error) {
	switch s.peek() {
	case '"', '\'':
		text, err = s.text(true)
		return text, true, err
	case '[':
		return "", false, s.list()
	case '{':
		return "", false, s.inline()
	}
	start := s.at
	for !s.done() && strings.IndexByte(",]}#\r\n", s.peek()) < 0 {
		s.at++
	}
	if len(bytes.TrimSpace(s.data[start:s.at])) == 0 {
		return "", false, errors.New("a value is missing")
	}
	return "", false, nil
}

// gap takes the space between the parts of a list, comments too.
func (s *tomlScanner) gap() {
	for {
		s.skip(" \t\r\n")
		if s.peek() != '#' {
			return
		}
		s.comment()
	}
}

func (s *tomlScanner) list() error {
	s.take("[")
	for {
		s.gap()
		if s.take("]") {
			return nil
		}
		if _, _, err := s.value(); err != nil {
			return err
		}
		s.gap()
		if !s.take(",") && s.peek() != ']' {
			return errors.New("a list does not end")
		}
	}
}

func (s *tomlScanner) inline() error {
	s.take("{")
	for {
		s.gap()
		if s.take("}") {
			return nil
		}
		if _, _, _, err := s.pair(); err != nil {
			return err
		}
		s.gap()
		if !s.take(",") && s.peek() != '}' {
			return errors.New("an inline table does not end")
		}
	}
}

var errTextEnds = errors.New("a string does not end")

// text reads a string of any of the four kinds. A key can only be of two.
func (s *tomlScanner) text(long bool) (string, error) {
	quote := string(s.peek())
	if long && s.take(strings.Repeat(quote, 3)) {
		return s.longText(quote)
	}
	s.take(quote)
	start := s.at
	for {
		switch c := s.peek(); {
		case s.done() || c == '\n':
			return "", errTextEnds
		case c == quote[0]:
			raw := s.data[start:s.at]
			s.at++
			if quote == "'" {
				return string(raw), nil
			}
			return unescape(raw)
		case c == '\\' && quote == `"`:
			s.at++
		}
		s.at++
	}
}

func (s *tomlScanner) longText(quote string) (string, error) {
	if !s.take("\r\n") {
		s.take("\n")
	}
	start := s.at
	for !s.done() {
		if s.peek() == '\\' && quote == `"` {
			s.at += 2
			continue
		}
		if !s.take(strings.Repeat(quote, 3)) {
			s.at++
			continue
		}
		// Up to two more quotes are part of the text.
		for range 2 {
			s.take(quote)
		}
		raw := s.data[start : s.at-3]
		if quote == "'" {
			return string(raw), nil
		}
		return unescape(raw)
	}
	return "", errTextEnds
}

func unescape(raw []byte) (string, error) {
	var out strings.Builder
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			out.WriteByte(raw[i])
			continue
		}
		i++
		if i == len(raw) {
			return "", errTextEnds
		}
		if at := strings.IndexByte(`btnfre"\`, raw[i]); at >= 0 {
			out.WriteByte("\b\t\n\f\r\x1b\"\\"[at])
			continue
		}
		digits := map[byte]int{'x': 2, 'u': 4, 'U': 8}[raw[i]]
		if digits > 0 && i+digits < len(raw) {
			r, err := strconv.ParseUint(string(raw[i+1:i+1+digits]), 16, 32)
			if err != nil || !utf8.ValidRune(rune(r)) {
				return "", errors.New("a string has an escape that is no character")
			}
			out.WriteRune(rune(r))
			i += digits
			continue
		}
		// A backslash at the end of a line takes out all space after it.
		rest := bytes.TrimLeft(raw[i:], " \t\r\n")
		if !bytes.Contains(raw[i:len(raw)-len(rest)], []byte("\n")) {
			return "", fmt.Errorf(`a string has an unknown escape \%c`, raw[i])
		}
		i = len(raw) - len(rest) - 1
	}
	return out.String(), nil
}
