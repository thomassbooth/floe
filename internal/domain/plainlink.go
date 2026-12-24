package domain

import (
	"strings"
	"unicode"
)

// LinkAt returns the link at x, y: the hyperlink a program marked there, or
// else the web address written there as plain text.
func (g Grid) LinkAt(x, y int) (Link, bool) {
	if x < 0 || y < 0 || x >= g.Size.W || y >= g.Size.H {
		return Link{}, false
	}
	if x > 0 && g.At(x, y).Width == 0 { // the second half of a wide character
		x--
	}
	if link, ok := g.LinkOf(g.At(x, y)); ok {
		return link, true
	}
	return g.plainLinkAt(x, y)
}

// plainLinkAt also follows an address over the edge of the screen. The grid
// does not say which lines were wrapped, so any two that meet at the edge
// without a gap count as one.
func (g Grid) plainLinkAt(x, y int) (Link, bool) {
	if !inURL(g.At(x, y).Content) {
		return Link{}, false
	}
	top, bottom := y, y
	for top > 0 && g.runsOn(top-1) {
		top--
	}
	for bottom < g.Size.H-1 && g.runsOn(bottom) {
		bottom++
	}

	var b strings.Builder
	at := 0 // where the cell at x, y starts in the text
	for row := top; row <= bottom; row++ {
		for col := range g.Size.W {
			if row == y && col == x {
				at = b.Len()
			}
			switch c := g.At(col, row); {
			case c.Width == 0 && col > 0:
			case c.Content == "":
				b.WriteByte(' ')
			default:
				b.WriteString(c.Content)
			}
		}
	}

	text := b.String()
	for from := 0; from <= at; {
		start := schemeIn(text[from:])
		if start < 0 || from+start > at {
			break
		}
		start += from
		end := start + urlLen(text[start:])
		if at < end {
			return NewLink(text[start:end], "")
		}
		from = max(end, start+1)
	}
	return Link{}, false
}

// runsOn reports whether an address could go on from the end of row y to the
// start of the next, which it does not if another one starts there.
func (g Grid) runsOn(y int) bool {
	if !inURL(g.At(g.Size.W-1, y).Content) || !inURL(g.At(0, y+1).Content) {
		return false
	}
	var b strings.Builder
	for x := range min(len("https://"), g.Size.W) {
		b.WriteString(g.At(x, y+1).Content)
	}
	return schemeIn(b.String()) != 0
}

// schemeIn returns where the first web address in s starts, or -1.
func schemeIn(s string) int {
	for i := range len(s) {
		if schemeLen(s[i:]) > 0 {
			return i
		}
	}
	return -1
}

func schemeLen(s string) int {
	for _, scheme := range []string{"http://", "https://"} {
		if len(s) >= len(scheme) && strings.EqualFold(s[:len(scheme)], scheme) {
			return len(scheme)
		}
	}
	return 0
}

// urlLen returns how much of s, which starts with a scheme, is the address
// and not the text around it, such as the full stop that ends a sentence or
// the bracket that closes a Markdown link. It is 0 if no host follows.
func urlLen(s string) int {
	scheme := schemeLen(s)
	end := len(s)
	var open []rune
scan:
	for i, r := range s[scheme:] {
		switch {
		case !urlRune(r):
			end = scheme + i
			break scan
		case r == '(':
			open = append(open, ')')
		case r == '[':
			open = append(open, ']')
		case r == ')' || r == ']':
			if len(open) == 0 || open[len(open)-1] != r {
				end = scheme + i
				break scan
			}
			open = open[:len(open)-1]
		}
	}
	host := strings.TrimRight(s[scheme:end], ".,;:!?*([")
	if host == "" || strings.ContainsRune("/?#", rune(host[0])) {
		return 0
	}
	return scheme + len(host)
}

func inURL(content string) bool {
	return content != "" && strings.IndexFunc(content, func(r rune) bool { return !urlRune(r) }) < 0
}

// urlRune leaves out quotes, which are far more often around an address than
// in one, and symbols outside ASCII, such as the borders programs draw.
func urlRune(r rune) bool {
	if r > unicode.MaxASCII {
		return unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r)
	}
	return r > ' ' && r < unicode.MaxASCII && !strings.ContainsRune("\"'`<>{}|\\^", r)
}
