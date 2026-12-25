package hooks

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
)

// mastraAskInput has the fields of a question and of a request for a directory.
type mastraAskInput struct {
	Question string `json:"question"`
	Options  []struct {
		Label       string `json:"label"`
		Description string `json:"description"`
		Recommended bool   `json:"recommended"`
	} `json:"options"`
	SelectionMode string `json:"selectionMode"`
	Path          string `json:"path"`
	Reason        string `json:"reason"`
}

// MastraCall returns what MastraCode asks about in the words its screen has for
// it, or nil if floe cannot answer that. Any tool can need approval, and is told
// by all that it was given.
func MastraCall(in MastraInput) *domain.ToolCall {
	if in.Event != "PermissionRequest" || in.RunID == "" || in.ToolCallID == "" || len(in.ToolInput) > maxCallText {
		return nil
	}
	c := &domain.ToolCall{ID: string(in.callID())}
	var t mastraAskInput
	switch in.Ask {
	case mastraApproval:
		c.Action = domain.CallUse
		if in.ToolName == "ask_user" {
			if json.Unmarshal(in.ToolInput, &t) != nil {
				return nil
			}
			c.New = "Allow?\n" + t.Question + "\n"
			for _, o := range t.Options {
				c.New += "\n  " + o.Label
			}
			break
		}
		args, ok := mastraArguments(in.ToolInput)
		if !ok {
			return nil
		}
		c.New = "Allow " + in.ToolName + "?\n" + args
		if in.ToolName == "execute_command" {
			var run struct {
				Dir string `json:"cwd"`
			}
			if json.Unmarshal(in.ToolInput, &run) != nil {
				return nil
			}
			if run.Dir == "" {
				if in.Dir == "" {
					return nil
				}
				c.Dir = in.Dir
			}
		}
	case "ask_question":
		if json.Unmarshal(in.ToolInput, &t) != nil {
			return nil
		}
		it := domain.QuestionItem{Text: t.Question, Multi: t.SelectionMode == "multi_select" && len(t.Options) > 0}
		// It adds a row to type another answer in, unless several can be picked.
		it.FreeText = !it.Multi
		for _, o := range t.Options {
			if o.Recommended {
				o.Description = strings.TrimSpace("(recommended) " + o.Description)
			}
			it.Options = append(it.Options, domain.QuestionOption{Label: o.Label, Description: o.Description})
		}
		c.Items = []domain.QuestionItem{it}
	case "sandbox_access":
		if json.Unmarshal(in.ToolInput, &t) != nil || t.Path == "" {
			return nil
		}
		c.Items = []domain.QuestionItem{{
			Text: `Grant sandbox access to "` + t.Path + "\"?\nReason: " + t.Reason,
			Options: []domain.QuestionOption{
				{Label: "Yes", Description: "Allow access to this directory"}, {Label: "No", Description: "Deny access"},
			},
		}}
	default:
		return nil
	}
	if !mastraPlain(c) {
		return nil
	}
	return c
}

// mastraArguments lists what a tool was given as the card in the chat does, in
// the same order.
func mastraArguments(input json.RawMessage) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader(input))
	if open, err := dec.Token(); err != nil || open != json.Delim('{') {
		return "", false
	}
	var out []string
	for dec.More() {
		key, err := dec.Token()
		var value json.RawMessage
		if err != nil || dec.Decode(&value) != nil {
			return "", false
		}
		text := string(value)
		switch {
		case text == "null":
			continue
		case text[0] == '"':
			if json.Unmarshal(value, &text) != nil {
				return "", false
			}
		}
		out = append(out, key.(string)+": "+text)
	}
	if out == nil {
		return "(none)", true
	}
	return strings.Join(out, "\n"), true
}

// mastraPlain reports whether c has nothing that a screen hides or that could
// change how the rest of it looks there.
func mastraPlain(c *domain.ToolCall) bool {
	said := []string{c.New, c.Dir}
	for _, it := range c.Items {
		said = append(said, it.Text)
		for _, o := range it.Options {
			said = append(said, o.Label, o.Description)
		}
	}
	return !strings.ContainsFunc(strings.Join(said, "\n"), func(r rune) bool {
		return r != '\n' && r != '\t' && !unicode.IsPrint(r)
	})
}

// request names what is asked. The tool call's ID alone does not: without its
// yolo mode, MastraCode asks whether it may ask a question, and then the question,
// about the same call.
func (in MastraInput) request() agent.RequestID {
	return agent.RequestID(in.ToolCallID + " " + in.Ask)
}

// callID also tells calls apart that a program of the agent's makes, which all
// have the ID of the call that runs it.
func (in MastraInput) callID() agent.ToolCallID {
	sum := sha256.Sum256(append([]byte(in.ToolName+" "), in.ToolInput...))
	return agent.ToolCallID(string(in.request()) + " " + hex.EncodeToString(sum[:8]))
}
