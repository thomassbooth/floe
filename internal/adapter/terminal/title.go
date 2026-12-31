package terminal

import (
	"strings"
	"unicode"
)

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
