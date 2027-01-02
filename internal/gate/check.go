package gate

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits on what a request holds, in bytes for text. floe has limits of its own on much of
// it, which are lower and tell people more: none of these may be below one of those.
const (
	maxName = 256
	maxPath = 4096
	maxText = 256 << 10

	maxArgs      = 1000
	maxLines     = 1000
	maxEvents    = 100
	maxChildren  = 1000
	maxItems     = 50
	maxOptions   = 100
	maxParts     = 1000
	maxTasks     = 200
	maxAfter     = 200
	maxGlobs     = 100
	maxCriteria  = 200
	maxDecisions = 40
	// maxNumber bounds every other number.
	maxNumber = 1 << 31
)

// Limits on one SendKeys, all of which floe types at once. Before each enter it has a look at
// the shell, which takes a while.
const (
	// MaxKeys is how many keys it has, each character of a text being one.
	MaxKeys = 1000
	// MaxPresses is how many of them are keys by name or line breaks.
	MaxPresses = 10
)

// checker keeps the first thing that is wrong with a request.
type checker struct{ err error }

func problem(r Request) error {
	var c checker
	r.check(&c)
	if c.err != nil {
		return refuse(BadRequest, "%s: %v", r.name(), c.err)
	}
	return nil
}

func (c *checker) bad(format string, args ...any) {
	if c.err == nil {
		c.err = refuse(BadRequest, format, args...)
	}
}

// raw is for what an agent or its hook says of itself, in which anything can be: floe compares
// some of it with what the window shows. The server has to clean it before it shows or types it.
func (c *checker) raw(field, s string) {
	switch {
	case len(s) > maxText:
		c.bad("%q is longer than %d bytes", field, maxText)
	case !utf8.ValidString(s):
		c.bad("%q is not UTF-8", field)
	}
}

// text is for a terminal, a shell or another agent, so it has no keys in it but line breaks and tabs.
func (c *checker) text(field, s string) {
	c.raw(field, s)
	if strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		c.bad("%q has control characters", field)
	}
}

func (c *checker) needed(field, s string) {
	if strings.TrimSpace(s) == "" {
		c.bad("%q is missing or empty", field)
	}
	c.text(field, s)
}

// name is for what is on one line: names, IDs and globs.
func (c *checker) name(field, s string) { c.line(field, s, maxName) }

func (c *checker) line(field, s string, most int) {
	switch {
	case len(s) > most:
		c.bad("%q is longer than %d bytes", field, most)
	case !utf8.ValidString(s):
		c.bad("%q is not UTF-8", field)
	case strings.ContainsFunc(s, unicode.IsControl):
		c.bad("%q has control characters", field)
	}
}

func (c *checker) named(field, s string) {
	if strings.TrimSpace(s) == "" {
		c.bad("%q is missing or empty", field)
	}
	c.name(field, s)
}

// dir is an absolute path, or "".
func (c *checker) dir(field, s string) {
	c.line(field, s, maxPath)
	if s != "" && !filepath.IsAbs(s) {
		c.bad("%q must be an absolute path", field)
	}
}

func (c *checker) neededDir(field, s string) {
	if s == "" {
		c.bad("%q is missing", field)
	}
	c.dir(field, s)
}

func (c *checker) number(field string, n int) {
	if n < 0 || n > maxNumber {
		c.bad("%q must be from 0 to %d", field, maxNumber)
	}
}

func (c *checker) count(field string, n, most int) bool {
	if n > most {
		c.bad("%q has %d entries, and %d is the most", field, n, most)
	}
	return n <= most
}

func (c *checker) names(field string, all []string, most int) {
	if c.count(field, len(all), most) {
		for _, s := range all {
			c.named(field, s)
		}
	}
}

func (c *checker) texts(field string, all []string, most int) {
	if c.count(field, len(all), most) {
		for _, s := range all {
			c.text(field, s)
		}
	}
}

func (c *checker) raws(field string, all []string, most int) {
	if c.count(field, len(all), most) {
		for _, s := range all {
			c.raw(field, s)
		}
	}
}

// command is a program and its arguments, or none.
func (c *checker) command(field string, args []string) {
	c.texts(field, args, maxArgs)
	if len(args) > 0 {
		c.needed(field, args[0])
		c.line(field, args[0], maxPath)
	}
}

// found is a command whose program was looked up, since the server's PATH is not the sender's.
func (c *checker) found(field string, args []string) {
	c.texts(field, args, maxArgs)
	if len(args) > 0 {
		c.neededDir(field, args[0])
	}
}

func oneOf[T ~string](c *checker, field string, value T, known ...T) {
	words := make([]string, len(known))
	for i, k := range known {
		if value == k {
			return
		}
		words[i] = string(k)
		if k == "" {
			words[i] = "nothing"
		}
	}
	c.bad("%q is %q, and it must be one of: %s", field, brief(string(value)), strings.Join(words, ", "))
}

// branch goes by git's rules for a name. The folder of a worktree is called after it, which
// must not lead elsewhere, and git must not take it for a flag.
func (c *checker) branch(field, s string) {
	c.name(field, s)
	if s == "" {
		return
	}
	wrong := s == "@" || strings.HasPrefix(s, "-") || strings.HasSuffix(s, ".") ||
		strings.Contains(s, "..") || strings.Contains(s, "@{") || strings.ContainsAny(s, `~^:?*[\`) ||
		strings.ContainsFunc(s, unicode.IsSpace)
	for part := range strings.SplitSeq(s, "/") {
		wrong = wrong || part == "" || strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock")
	}
	if wrong {
		c.bad("%q cannot be the name of a branch", field)
	}
}
