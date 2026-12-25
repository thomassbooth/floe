package terminal

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi/parser"
)

// The parser ends an OSC string at 0x9C, the 8-bit string terminator, but in
// UTF-8 that byte is inside many characters, such as Claude Code's "✳"
// (E2 9C B3). Programs in UTF-8 terminals end OSC strings with BEL or ESC \
// (xterm ignores 8-bit controls in UTF-8 too), so 0x9C is kept in the string.
func init() {
	parser.Table.AddOne(0x9C, parser.OscStringState, parser.PutAction, parser.OscStringState)
}

// maxTitle is more of a title than any border shows. A program can set one
// as long as it likes, and every client is sent it with each layout.
const maxTitle = 256

// cleanTitle strips invalid UTF-8 and control characters, which could
// garble clients' screens, and keeps the first maxTitle runes.
func cleanTitle(t string) string {
	t = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(t, ""))
	if r := []rune(t); len(r) > maxTitle {
		t = string(r[:maxTitle])
	}
	return t
}
