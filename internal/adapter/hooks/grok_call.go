package hooks

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

// GrokCall is ClaudeCall for Grok CLI. What asks about a file shows only its
// path, so floe cannot answer for that.
func GrokCall(in GrokInput) *domain.ToolCall {
	if in.Event != "PreToolUse" || in.ToolUseID == "" || in.InputCut || len(in.ToolInput) > maxCallText {
		return nil
	}
	c := &domain.ToolCall{ID: in.ToolUseID}
	ok := false
	switch in.ToolName {
	case "run_terminal_command", "run_terminal_cmd":
		c.Action, c.Dir = domain.CallRun, in.Dir
		c.New, c.Note, ok = grokCommandOf(in.ToolInput)
	case "ask_user_question":
		c.Action = domain.CallAsk
		c.Items, ok = grokQuestions(in.ToolInput)
	}
	if !ok {
		return nil
	}
	return c
}

// grokCommandOf refuses a call with anything that floe does not know, as Grok
// shows only the command and its description.
func grokCommandOf(input json.RawMessage) (command, note string, ok bool) {
	var args map[string]json.RawMessage
	if json.Unmarshal(input, &args) != nil {
		return "", "", false
	}
	for name, value := range args {
		switch name {
		case "description":
		case "command":
			if json.Unmarshal(value, &command) != nil {
				return "", "", false
			}
		case "block_until_ms":
			var ms *int64
			if json.Unmarshal(value, &ms) != nil {
				return "", "", false
			}
			switch {
			case ms == nil:
			case *ms == 0:
				note = "It runs in the background."
			default:
				note = fmt.Sprintf("Grok waits %v for it, then leaves it running in the background.", time.Duration(*ms)*time.Millisecond)
			}
		default:
			return "", "", false
		}
	}
	return command, note, command != ""
}

func grokQuestions(input json.RawMessage) ([]domain.QuestionItem, bool) {
	var args struct {
		Questions []struct {
			Question string `json:"question"`
			Header   string `json:"header"`
			Multi    bool   `json:"multi_select"`
			Options  []struct {
				Label       string `json:"label"`
				Description string `json:"description"`
				Preview     string `json:"preview"`
			} `json:"options"`
		} `json:"questions"`
	}
	if json.Unmarshal(input, &args) != nil {
		return nil, false
	}
	var items []domain.QuestionItem
	for _, q := range args.Questions {
		// Grok always adds a row to type another answer in.
		it := domain.QuestionItem{Header: q.Header, Text: q.Question, Multi: q.Multi, FreeText: true}
		for _, o := range q.Options {
			if o.Preview != "" {
				return nil, false // a small window leaves it out without a sign
			}
			it.Options = append(it.Options, domain.QuestionOption{Label: o.Label, Description: o.Description})
		}
		items = append(items, it)
	}
	return items, len(items) > 0
}
