package hooks

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/thomassbooth/floe/internal/domain"
)

// kimiClient is what Kimi Code calls itself. The program of the same name before
// it runs none of these hooks.
const kimiClient = "kimi_code_cli"

type kimiQuestions struct {
	Background bool `json:"background"`
	Questions  []struct {
		Question string `json:"question"`
		Header   string `json:"header"`
		Multi    bool   `json:"multi_select"`
		Options  []struct {
			Label       string `json:"label"`
			Description string `json:"description"`
		} `json:"options"`
	} `json:"questions"`
}

type kimiRun struct {
	Command     string `json:"command"`
	Cwd         string `json:"cwd"`
	Description string `json:"description"`
	Background  bool   `json:"run_in_background"`
	Timeout     int    `json:"timeout"`
}

type kimiWrite struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Mode    string `json:"mode"`
}

type kimiEdit struct {
	Path string `json:"path"`
	Old  string `json:"old_string"`
	New  string `json:"new_string"`
	All  bool   `json:"replace_all"`
}

// KimiCall is ClaudeCall for Kimi Code. A request for permission has what the
// call will really do, where another hook may still change what comes before it.
// Once that is settled, the call is one that asks nothing.
func KimiCall(in KimiInput) *domain.ToolCall {
	if in.Client != kimiClient || in.ToolCallID == "" || len(in.ToolInput) > maxCallText {
		return nil
	}
	c := &domain.ToolCall{ID: in.ToolCallID}
	var display struct {
		Cwd  string `json:"cwd"`
		Path string `json:"path"`
	}
	_ = json.Unmarshal(in.Display, &display)
	switch in.Event + " " + in.ToolName {
	case "PreToolUse " + kimiAsks:
		var t kimiQuestions
		if !readKimiCall(in.ToolInput, &t) || t.Background {
			return nil
		}
		c.Action = domain.CallAsk
		for _, q := range t.Questions {
			// Kimi Code always adds a row to type another answer in.
			it := domain.QuestionItem{Header: q.Header, Text: q.Question, Multi: q.Multi, FreeText: true}
			for _, o := range q.Options {
				it.Options = append(it.Options, domain.QuestionOption{Label: o.Label, Description: o.Description})
			}
			c.Items = append(c.Items, it)
		}
	case "PermissionRequest Bash":
		var t kimiRun
		if !readKimiCall(in.ToolInput, &t) {
			return nil
		}
		c.Action, c.Dir, c.New, c.About = domain.CallRun, display.Cwd, t.Command, t.Description
		switch {
		case t.Background && t.Timeout > 0:
			c.Note = fmt.Sprintf("It runs in the background, for up to %d seconds.", t.Timeout)
		case t.Background:
			c.Note = "It runs in the background."
		case t.Timeout > 0:
			c.Note = fmt.Sprintf("After %d seconds it goes on in the background.", t.Timeout)
		}
	case "PermissionRequest Write":
		var t kimiWrite
		if !readKimiCall(in.ToolInput, &t) {
			return nil
		}
		c.Action, c.Path, c.New = domain.CallCreate, display.Path, t.Content
		switch t.Mode {
		case "", "overwrite":
			c.Note = "It replaces the file if there is one."
		case "append":
			c.Note = "It adds this to the end of the file."
		default:
			return nil
		}
	case "PermissionRequest Edit":
		var t kimiEdit
		if !readKimiCall(in.ToolInput, &t) {
			return nil
		}
		c.Action, c.Path, c.Old, c.New = domain.CallEdit, display.Path, t.Old, t.New
		if t.All {
			c.Note = "It changes every place in the file that has this text."
		}
	default:
		if in.Event != "PermissionResult" {
			return nil
		}
	}
	return c
}

// readKimiCall refuses what floe does not know, since Kimi Code's dialog may not
// show it and floe could not tell.
func readKimiCall(input json.RawMessage, into any) bool {
	d := json.NewDecoder(bytes.NewReader(input))
	d.DisallowUnknownFields()
	return d.Decode(into) == nil
}
