package terminal

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi/parser"
)

// The escape sequence parser ends an OSC string, such as a title, at byte
// 0x9C, the 8-bit "string terminator". In UTF-8 that byte is also part of
// many characters, such as the "✳" (E2 9C B3) Claude Code puts in its
// title, so a title holding one was cut short there, leaving a stray byte.
// Programs end OSC strings with BEL or ESC \ in UTF-8 terminals, as xterm
// does not take 8-bit controls in UTF-8 mode either, so here 0x9C is kept
// as part of the string.
func init() {
	parser.Table.AddOne(0x9C, parser.OscStringState, parser.PutAction, parser.OscStringState)
}

// cleanTitle makes a title a program set safe to draw: valid UTF-8 with no
// control characters, which could otherwise garble the screens of clients.
func cleanTitle(t string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(t, ""))
}
