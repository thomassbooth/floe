package agentdialog

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/thomassbooth/floe/internal/domain"
)

// codex knows Codex's prompt for permission to run a command. A digit picks an
// option there and submits it.
type codex struct{}

const (
	codexYes    = "Yes, proceed"
	codexPrefix = "Yes, and don't ask again for commands that start with "
)

var codexNo = []string{"No, and tell Codex what to do differently", "No, continue without running it"}

// Question knows no other options than those of a command. A No ends them, or
// some are out of sight. The dialog leaves out where the command would run, so
// only the call can tell.
func (codex) Question(c domain.ToolCall, d domain.Dialog) (*domain.Question, bool) {
	if c.Action != domain.CallRun || c.Dir == "" {
		return nil, false
	}
	q, ok := permission(c, d)
	if !ok {
		return nil, false
	}
	q.Items[0].Dir = c.Dir
	options := q.Items[0].Options
	for i := range options {
		o := &options[i]
		no := slices.IndexFunc(codexNo, func(no string) bool { return squash(no) == squash(o.Label) })
		switch {
		case i == 0:
			if squash(o.Label) != squash(codexYes) {
				return nil, false
			}
			o.Label = codexYes
		case no >= 0:
			o.Label = codexNo[no]
		case i == len(options)-1:
			return nil, false
		default:
			if *o, ok = prefixOption(o.Label, c.New); !ok {
				return nil, false
			}
		}
	}
	return q, len(options) > 1
}

func (codex) Plan(q *domain.Question, answers []domain.Answer) Plan {
	return permissionPlan{question: q, pick: answers[0].Picks[0]}
}

// prefixOption is the one that also allows every command with the same start.
// Where that start is wrapped, only the command tells its spaces, and it may be
// quoted in another way there.
func prefixOption(label, command string) (domain.QuestionOption, bool) {
	before, start, ok := strings.Cut(label, "`")
	start, closed := strings.CutSuffix(start, "`")
	if !ok || !closed || start == "" || squash(before) != squash(codexPrefix) {
		return domain.QuestionOption{}, false
	}
	known := true
	if strings.Contains(start, "\n") {
		if start, known = startOf(command, squash(start)); !known {
			return domain.QuestionOption{Label: flat(label), InWindow: true}, true
		}
	}
	return domain.QuestionOption{Label: codexPrefix + "`" + start + "`"}, true
}

// startOf returns the start of command that is squashed when squashed, if it is
// on one line.
func startOf(command, squashed string) (string, bool) {
	command = strings.TrimSpace(command)
	left := squashed
	for i, r := range command {
		if unicode.IsSpace(r) {
			continue
		}
		if left, _ = strings.CutPrefix(left, string(r)); left == "" {
			start := command[:i+utf8.RuneLen(r)]
			return start, squash(start) == squashed && !strings.Contains(start, "\n")
		}
	}
	return "", false
}

func flat(s string) string { return strings.Join(strings.Fields(s), " ") }
