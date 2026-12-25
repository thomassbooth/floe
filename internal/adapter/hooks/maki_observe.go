package hooks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/harness"
	"github.com/thomassbooth/floe/internal/lifecycle"
)

// MakiInput is what floe's plugin in Maki says. Most events are named and shaped
// as Maki's own.
type MakiInput struct {
	Event     string `json:"event"`
	SessionID string `json:"session_id"`
	Dir       string `json:"cwd"`
	// TaskID is that of a subagent, and "" for the main agent.
	TaskID string `json:"task_id"`
	ToolID string `json:"tool_id"`
	Tool   string `json:"tool"`
	// Input is there for a permission prompt and for a question.
	Input json.RawMessage `json:"input"`
	// Scopes are what a permission prompt shows of the call: of a command only
	// the parts that no rule of the user's allows yet.
	Scopes []string `json:"scopes"`
	Reason string   `json:"reason"`
	Status string   `json:"status"`
	Name   string   `json:"name"`
	Text   string   `json:"text"`
}

const (
	makiPermission = "PermissionPrompt"
	makiQuestion   = "question"
)

type makiQuestions struct {
	Questions []struct {
		Question string `json:"question"`
		Header   string `json:"header"`
		Multi    bool   `json:"multiSelect"`
		Multiple bool   `json:"multiple"`
		Options  []struct {
			Label       string `json:"label"`
			Description string `json:"description"`
		} `json:"options"`
	} `json:"questions"`
}

// ParseMakiInput reads what the plugin says.
func ParseMakiInput(data []byte) (MakiInput, error) {
	var in MakiInput
	if err := json.Unmarshal(data, &in); err != nil {
		return MakiInput{}, fmt.Errorf("read the plugin's input: %w", err)
	}
	return in, nil
}

func readMaki(data []byte) (Report, error) {
	in, err := ParseMakiInput(data)
	if err != nil {
		return Report{}, err
	}
	return Report{Who: in.who(), Observations: MakiObservations(in), Dir: in.Dir, Call: MakiCall(in)}, nil
}

func (in MakiInput) who() lifecycle.Origin {
	return lifecycle.Origin{Harness: harness.Maki, Conversation: in.SessionID, Child: in.TaskID}
}

// MakiObservations is ClaudeObservations for Maki.
func MakiObservations(in MakiInput) []lifecycle.Observation {
	who := in.who()
	call := agent.ToolCallID(in.ToolID)
	var out []lifecycle.Observation
	say := func(what lifecycle.Claim) {
		out = append(out, lifecycle.Observation{Who: who, What: what})
	}
	switch in.Event {
	case "SessionFocusChanged":
		// The one that showed before may go on, but nothing more is said of it.
		say(lifecycle.TurnEnded{How: agent.EndUnknown})
		say(lifecycle.Began{})
	case "TurnStart":
		say(lifecycle.PromptTaken{})
		sayPrompt(say, in.Text)
	case "TurnEnd":
		how := agent.Completed
		if in.Reason == "cancelled" {
			how = agent.Interrupted
		}
		say(lifecycle.TurnEnded{How: how, Said: in.Text})
	case "TurnError":
		say(lifecycle.TurnEnded{How: agent.Failed, Why: in.Text})
	case "ToolStart":
		say(lifecycle.ToolBegan{Call: call, Tool: in.Tool})
		if in.Tool == makiQuestion {
			text := ""
			if q := in.questions(); len(q.Questions) > 0 {
				text = q.Questions[0].Question
			}
			say(lifecycle.Asked{Kind: agent.Input, Text: text, Call: call})
		}
	case makiPermission:
		// It can come before the ToolStart, which a subagent's call has none of.
		say(lifecycle.ToolBegan{Call: call, Tool: in.Tool})
		say(lifecycle.Asked{Kind: agent.Permission, Text: "Maki needs your permission to use " + in.Tool, Call: call})
	case "Answered":
		say(lifecycle.Settled{Call: call})
	case "ToolDone":
		say(lifecycle.ToolEnded{Call: call})
	case "TaskStatusChanged":
		in.taskChanged(&who, say)
	}
	return out
}

func (in MakiInput) taskChanged(who *lifecycle.Origin, say func(lifecycle.Claim)) {
	reason, over := map[string]agent.ExitReason{"done": agent.Finished, "error": agent.Crashed, "cancelled": agent.Stopped}[in.Status]
	switch {
	case over:
		say(lifecycle.Ended{Reason: reason})
	case in.Status == "working":
		who.Child = ""
		// Its end is always told, whether or not the turn waits for it.
		say(lifecycle.ChildDescribed{Child: in.TaskID, Details: lifecycle.Details{Call: agent.ToolCallID(in.TaskID), About: in.Name, Background: true}})
		who.Child = in.TaskID
		say(lifecycle.Began{})
	}
}

func (in MakiInput) questions() makiQuestions {
	var q makiQuestions
	if !strictly(in.Input, &q) {
		return makiQuestions{}
	}
	return q
}

// MakiCall is ClaudeCall for Maki. Its prompt shows a file but not what becomes
// of it, and of a command maybe only a part, so all that floe shows comes from here.
// An edit is not among them: Maki also makes one whose old text is not quite what
// the file has, so nobody knows beforehand what goes.
func MakiCall(in MakiInput) *domain.ToolCall {
	if in.ToolID == "" || len(in.Input) > maxCallText {
		return nil
	}
	c := &domain.ToolCall{ID: in.ToolID, Parts: in.Scopes}
	ok := false
	switch {
	case in.Event == "ToolStart" && in.Tool == makiQuestion:
		c.Action = domain.CallAsk
		c.Items = in.questions().items()
		ok = len(c.Items) > 0
	case in.Event != makiPermission || len(in.Scopes) == 0:
	case in.Tool == "bash":
		ok = in.runs(c)
	case in.Tool == "write":
		ok = in.writes(c)
	}
	if !ok || !allSeen(c.New) || !allSeen(c.Path) || !allSeen(c.Dir) {
		return nil
	}
	return c
}

func (in MakiInput) runs(c *domain.ToolCall) bool {
	var t struct {
		Command     string `json:"command"`
		Workdir     string `json:"workdir"`
		Description string `json:"description"`
		// Timeout only bounds the call.
		Timeout    int  `json:"timeout"`
		Background bool `json:"background"`
	}
	if !strictly(in.Input, &t) || t.Background {
		return false
	}
	c.Action, c.New, c.Dir = domain.CallRun, t.Command, in.within(t.Workdir)
	return strings.TrimSpace(c.New) != "" && c.Dir != ""
}

func (in MakiInput) writes(c *domain.ToolCall) bool {
	var t struct {
		Path    string `json:"path"`
		Content string `json:"content"`
		Append  bool   `json:"append"`
	}
	if !strictly(in.Input, &t) || t.Append || t.Path == "" {
		return false
	}
	c.Action, c.New, c.Path = domain.CallCreate, t.Content, in.within(t.Path)
	return c.New != "" && c.Path != ""
}

// within returns a path as Maki finds it from where it works, or "" if that is
// not known.
func (in MakiInput) within(path string) string {
	switch {
	case filepath.IsAbs(path), strings.HasPrefix(path, "~"):
		return path
	case in.Dir == "":
		return ""
	}
	return filepath.Join(in.Dir, path)
}

func (q makiQuestions) items() []domain.QuestionItem {
	var out []domain.QuestionItem
	for _, q := range q.Questions {
		// Maki always adds a row to type another answer in.
		it := domain.QuestionItem{Header: q.Header, Text: q.Question, Multi: q.Multi || q.Multiple, FreeText: true}
		for _, o := range q.Options {
			it.Options = append(it.Options, domain.QuestionOption{Label: o.Label, Description: o.Description})
		}
		if !allSeen(it.Header+it.Text) || slices.ContainsFunc(it.Options, func(o domain.QuestionOption) bool { return !allSeen(o.Label + o.Description) }) {
			return nil
		}
		out = append(out, it)
	}
	return out
}

// strictly fails for a field that v does not have, as that could change what a
// call does without anyone being told.
func strictly(data json.RawMessage, v any) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil
}

// allSeen reports whether a text has nothing that a screen would hide.
func allSeen(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) && r != '\n' && r != '\t' })
}
