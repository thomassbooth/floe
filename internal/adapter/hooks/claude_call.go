package hooks

import (
	"encoding/json"

	"github.com/thomassbooth/floe/internal/domain"
)

// maxCallText keeps a big file from travelling with every report. A call
// longer than this does not fit on a screen to be answered anyway.
const maxCallText = 8 << 10

// claudeCallInput has the fields of every tool in claudeCalls.
type claudeCallInput struct {
	Questions []struct {
		Question    string `json:"question"`
		Header      string `json:"header"`
		MultiSelect bool   `json:"multiSelect"`
		Options     []struct {
			Label       string `json:"label"`
			Description string `json:"description"`
		} `json:"options"`
	} `json:"questions"`
	Command   string `json:"command"`
	FilePath  string `json:"file_path"`
	Content   string `json:"content"`
	OldString string `json:"old_string"`
	NewString string `json:"new_string"`
}

// claudeCalls are the tools whose questions floe can answer.
var claudeCalls = map[string]domain.CallAction{
	"AskUserQuestion": domain.CallAsk,
	"Bash":            domain.CallRun,
	"Write":           domain.CallCreate,
	"Edit":            domain.CallEdit,
}

// call returns the tool call the hook announces, or the ID of the one it
// says is over.
func (in ClaudeInput) call() (*domain.ToolCall, string) {
	action, ok := claudeCalls[in.ToolName]
	if !ok || in.ToolUseID == "" {
		return nil, ""
	}
	switch in.Event {
	case "PostToolUse", "PostToolUseFailure":
		return nil, in.ToolUseID
	case "PreToolUse":
	default:
		return nil, ""
	}
	var t claudeCallInput
	if len(in.ToolInput) > maxCallText || json.Unmarshal(in.ToolInput, &t) != nil {
		return nil, ""
	}
	c := &domain.ToolCall{ID: in.ToolUseID, Action: action, Path: t.FilePath}
	switch action {
	case domain.CallRun:
		c.New = t.Command
	case domain.CallCreate:
		c.New = t.Content
	case domain.CallEdit:
		c.Old, c.New = t.OldString, t.NewString
	case domain.CallAsk:
		for _, q := range t.Questions {
			// Claude Code always adds a row to type another answer in.
			it := domain.QuestionItem{Header: q.Header, Text: q.Question, Multi: q.MultiSelect, FreeText: true}
			for _, o := range q.Options {
				it.Options = append(it.Options, domain.QuestionOption{Label: o.Label, Description: o.Description})
			}
			c.Items = append(c.Items, it)
		}
	}
	return c, ""
}
