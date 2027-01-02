package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// answerTimeout is far longer than an answer takes: the server gives up by
// itself when a step has no effect.
const answerTimeout = 60 * time.Second

func (a *App) answerAgent(args []string) error {
	flags := newFlags("agent answer")
	id := flags.String("id", "", "the question's id, from agent list --json")
	rest, err := parseArgs(flags, args)
	if err != nil {
		return err
	}
	if len(rest) < 2 {
		return usageErr(fmt.Errorf("agent answer takes a TARGET and an ANSWER for each question (%s)", helpHint(flags)))
	}
	if *id == "" {
		return usageErr(errors.New("agent answer: --id is missing; floe agent list --json gives a question's id"))
	}
	answers := make([]domain.Answer, len(rest)-1)
	for i, arg := range rest[1:] {
		if answers[i], err = parseAnswer(arg); err != nil {
			return usageErr(fmt.Errorf("agent answer: %q: %w", arg, err))
		}
	}
	conn, err := a.connectServer()
	if err != nil {
		return err
	}
	defer conn.Close()
	win, _, err := conn.resolve(rest[0])
	if err != nil {
		return err
	}
	if q := win.Agent.Question.ForUser(); q != nil && q.ID == *id {
		if err := q.Check(answers); err != nil {
			return usageErr(fmt.Errorf("agent answer: %w", err))
		}
	}
	from, err := conn.own()
	if err != nil {
		return err
	}
	cmd := domain.AnswerAgent{Pane: win.Pane, Question: *id, Answers: answers, From: from}
	if err := requestWithin(conn.client, cmd, answerTimeout).Err; err != nil {
		return fmt.Errorf("%s: %w", win.Target(), err)
	}
	return nil
}

const answerTextPrefix = "text:"

// parseAnswer reads "2", "1,3" or "text:SOME WORDS".
func parseAnswer(arg string) (domain.Answer, error) {
	if text, ok := strings.CutPrefix(arg, answerTextPrefix); ok {
		// A space either side would not show on the screen, but a line break
		// there is as wrong as anywhere.
		text = strings.Trim(text, " ")
		return domain.Answer{Text: text}, domain.CheckAnswerText(text)
	}
	var a domain.Answer
	for _, f := range strings.Split(arg, ",") {
		n, err := strconv.Atoi(f)
		if err != nil || n < 1 || f[0] == '+' {
			return domain.Answer{}, errors.New("want an option's number, such as 2, several, such as 1,3, or text:SOME WORDS")
		}
		a.Picks = append(a.Picks, n)
	}
	return a, nil
}
