package observe

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
)

// maxAsked is how much of what is asked floe takes for an answer, as every client
// is sent it. It is far more than anyone reads in a list.
const maxAsked = 16 << 10

// item is one of the questions that a request asks. Its fields are named as in
// what floe agent list --json prints.
type item struct {
	Header   string   `json:"header"`
	Text     string   `json:"text"`
	Multi    bool     `json:"multi"`
	FreeText bool     `json:"free_text"`
	Options  []option `json:"options"`
}

type option struct {
	Label       string `json:"label"`
	Description string `json:"description"`
}

// whole returns what is asked, or nil if that is more than floe takes. It is
// never cut, as an answer to a part could approve what nobody has read.
func (l *line) whole(kind agent.RequestKind) (*domain.Question, error) {
	q := &domain.Question{Kind: domain.QuestionChoice}
	switch {
	case l.Request == "":
		return nil, errors.New(`"answerable" needs a "request", by which it is answered`)
	case kind == agent.KindUnknown:
		return nil, errors.New(`"answerable" needs a "kind": input or permission`)
	case len(l.Items) == 0:
		return nil, errors.New(`"answerable" needs "items", with all that is asked`)
	case kind == agent.Permission:
		q.Kind = domain.QuestionPermission
	}
	size := 0
	for i, it := range l.Items {
		if strings.TrimSpace(it.Text) == "" {
			return nil, fmt.Errorf(`item %d has no "text"`, i+1)
		}
		if len(it.Options) == 0 && !it.FreeText {
			return nil, fmt.Errorf(`item %d has neither "options" nor "free_text"`, i+1)
		}
		size += len(it.Header) + len(it.Text)
		out := domain.QuestionItem{Header: it.Header, Text: it.Text, Multi: it.Multi, FreeText: it.FreeText}
		for j, o := range it.Options {
			if strings.TrimSpace(o.Label) == "" {
				return nil, fmt.Errorf(`option %d of item %d has no "label"`, j+1, i+1)
			}
			size += len(o.Label) + len(o.Description)
			out.Options = append(out.Options, domain.QuestionOption{Label: o.Label, Description: o.Description})
		}
		q.Items = append(q.Items, out)
	}
	if size > maxAsked {
		return nil, nil
	}
	return q, nil
}

func (l *line) answerResult() error {
	if l.Answer == "" {
		return errors.New(`needs an "answer", the ID that floe gave it`)
	}
	how, err := oneOf("how", l.How, map[string]domain.AnswerOutcome{
		"accepted": domain.AnswerAccepted, "refused": domain.AnswerRefused, "gone": domain.AnswerLate,
	})
	l.passed = &domain.AnswerPassed{ID: l.Answer, How: how, Why: l.Why}
	return err
}

type answerLine struct {
	Event        string   `json:"event"`
	Answer       string   `json:"answer"`
	Conversation string   `json:"conversation,omitempty"`
	Child        string   `json:"child,omitempty"`
	Request      string   `json:"request"`
	Answers      []answer `json:"answers"`
}

type answer struct {
	Picks []int  `json:"picks,omitempty"`
	Text  string `json:"text,omitempty"`
}

// AnswerLine is the line that has a plugin answer a request.
func AnswerLine(p domain.PassAnswer) []byte {
	out := answerLine{Event: "answer", Answer: p.ID, Conversation: p.Conversation, Child: p.Child, Request: p.Request}
	for _, a := range p.Answers {
		out.Answers = append(out.Answers, answer(a))
	}
	// None of it can fail to encode.
	data, _ := json.Marshal(out)
	return append(data, '\n')
}
