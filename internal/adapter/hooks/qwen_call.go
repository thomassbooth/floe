package hooks

import (
	"bytes"
	"cmp"
	"encoding/json"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// qwenRecommended ends the label of an option that Qwen Code's model recommends.
const qwenRecommended = " (Recommended)"

// qwenCall is ClaudeCall for Qwen Code. It returns nil for a call with a
// parameter that floe does not know, as its dialog may not show that either.
func qwenCall(in qwenInput) *domain.ToolCall {
	id := cmp.Or(in.CallID, in.ToolUseID)
	if in.Event != "PreToolUse" || id == "" || in.Dir == "" || len(in.ToolInput) > maxCallText {
		return nil
	}
	c := &domain.ToolCall{ID: id, Dir: in.Dir}
	known := func(input any) bool {
		d := json.NewDecoder(bytes.NewReader(in.ToolInput))
		d.DisallowUnknownFields()
		return d.Decode(input) == nil
	}
	switch in.ToolName {
	case "run_shell_command":
		// What is ignored here is on the screen, or changes nothing.
		var t struct {
			Command     string          `json:"command"`
			Directory   string          `json:"directory"`
			Background  json.RawMessage `json:"is_background"`
			Timeout     json.RawMessage `json:"timeout"`
			Description json.RawMessage `json:"description"`
			Risk        json.RawMessage `json:"risk"`
		}
		if !known(&t) {
			return nil
		}
		c.Action, c.New, c.Path, c.Dir = domain.CallRun, t.Command, t.Directory, cmp.Or(t.Directory, in.Dir)
	case "write_file":
		var t struct {
			Path     string          `json:"file_path"`
			Content  string          `json:"content"`
			Artifact json.RawMessage `json:"record_as_artifact"`
		}
		if !known(&t) {
			return nil
		}
		c.Action, c.Path, c.New = domain.CallCreate, t.Path, t.Content
	case "edit":
		var t struct {
			Path     string          `json:"file_path"`
			Old      string          `json:"old_string"`
			New      string          `json:"new_string"`
			All      json.RawMessage `json:"replace_all"`
			Artifact json.RawMessage `json:"record_as_artifact"`
		}
		if !known(&t) {
			return nil
		}
		c.Action, c.Path, c.Old, c.New = domain.CallEdit, t.Path, t.Old, t.New
		c.Note = noteOf("replace_all", t.All)
		if t.Old == "" {
			c.Action = domain.CallCreate
		}
	case "ask_user_question":
		var t struct {
			Questions []struct {
				Question    string `json:"question"`
				Header      string `json:"header"`
				MultiSelect bool   `json:"multiSelect"`
				Options     []struct {
					Label       string `json:"label"`
					Description string `json:"description"`
					Recommended bool   `json:"recommended"`
				} `json:"options"`
			} `json:"questions"`
			Metadata json.RawMessage `json:"metadata"`
		}
		if !known(&t) {
			return nil
		}
		c.Action = domain.CallAsk
		for _, q := range t.Questions {
			// Qwen Code always adds a row to type another answer in.
			it := domain.QuestionItem{Header: q.Header, Text: q.Question, Multi: q.MultiSelect, FreeText: true}
			for _, o := range q.Options {
				if o.Recommended {
					o.Label = strings.TrimSuffix(o.Label, qwenRecommended) + qwenRecommended
				}
				it.Options = append(it.Options, domain.QuestionOption{Label: o.Label, Description: o.Description})
			}
			c.Items = append(c.Items, it)
		}
	default:
		return nil
	}
	return c
}

// noteOf is the note on a call for a parameter that is unlike what it stands for
// when it is left out.
func noteOf(name string, value json.RawMessage) string {
	var b bytes.Buffer
	if json.Compact(&b, value) != nil || b.String() == "false" || b.String() == "null" {
		return ""
	}
	return name + ": " + b.String()
}
