package jobfile

import (
	"errors"
	"fmt"
	"strings"
)

// splitCommand returns the words of a command line. Quotes and backslashes work
// as in a shell, but none runs, so what only a shell could carry out is refused
// rather than handed to the program as it stands.
func splitCommand(line string) ([]string, error) {
	var words []string
	var word strings.Builder
	begun := false
	var quote rune
	escaped := false
	for _, r := range line {
		switch {
		case escaped:
			if quote == '"' && !strings.ContainsRune("\"\\$`\n", r) {
				word.WriteRune('\\')
			}
			// A backslash at the end of a line joins it to the next.
			if r != '\n' {
				word.WriteRune(r)
				begun = true
			}
			escaped = false
		case r == '\\' && quote != '\'':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else if quote == '"' && (r == '$' || r == '`') {
				return nil, shellOnly(r)
			} else {
				word.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, begun = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if begun {
				words = append(words, word.String())
				word.Reset()
				begun = false
			}
		case strings.ContainsRune("|&;<>()$`", r) || r == '~' && !begun:
			return nil, shellOnly(r)
		default:
			word.WriteRune(r)
			begun = true
		}
	}
	switch {
	case quote != 0:
		return nil, fmt.Errorf("has a %c that is never closed: add the other one", quote)
	case escaped:
		return nil, errors.New(`ends with a backslash: take it out, or write \\ for a real one`)
	}
	if begun {
		words = append(words, word.String())
	}
	return words, nil
}

func shellOnly(r rune) error {
	return fmt.Errorf("has a %c, which only a shell understands, and none runs it: put it in single quotes if it belongs to the text, or the command in a script", r)
}
