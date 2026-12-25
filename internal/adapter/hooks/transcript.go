package hooks

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// speaker is whose an entry of a transcript is.
type speaker int

const (
	// nobody's entry says nothing of where the conversation is.
	nobody speaker = iota
	theAgent
	// notDone is for whatever the agent has yet to answer: the user's words, a tool
	// call or what came of one.
	notDone
)

const (
	// transcriptTail is how much of a transcript's end is read.
	transcriptTail = 1 << 20
	// An agent can run the hook before it has written its last words down.
	transcriptLooks = 10
	transcriptWait  = 50 * time.Millisecond
)

// lastSaid finds the answer that ends a transcript, for a harness whose hooks only
// say where that is. It is "" unless the agent has the last word, as anything
// before that would be the answer to something else.
func lastSaid(path string, read func(line []byte) (speaker, string)) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		path = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(path) {
		return ""
	}
	for look := range transcriptLooks {
		if look > 0 {
			time.Sleep(transcriptWait)
		}
		lines, ok := lastLines(path)
		if !ok {
			return ""
		}
		if said := lastWord(lines, read); said != "" {
			return said
		}
	}
	return ""
}

func lastWord(lines [][]byte, read func([]byte) (speaker, string)) string {
	for i := len(lines) - 1; i >= 0; i-- {
		switch who, text := read(lines[i]); who {
		case theAgent:
			return text
		case notDone:
			return ""
		}
	}
	return ""
}

func lastLines(path string) ([][]byte, bool) {
	// Opening anything else, such as a pipe, could hold the agent up for good.
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	from := max(0, info.Size()-transcriptTail)
	data, err := io.ReadAll(io.NewSectionReader(f, from, transcriptTail))
	if err != nil {
		return nil, false
	}
	lines := bytes.Split(data, []byte("\n"))
	if from > 0 {
		lines = lines[1:] // which lacks its beginning
	}
	return lines, true
}

// lastWords is the agent's entry with text, unless it goes on with a tool call or has
// only thought so far.
func lastWords(text string, calls bool) (speaker, string) {
	if text = strings.TrimSpace(text); text == "" || calls {
		return notDone, ""
	}
	return theAgent, text
}

// roleEntry reads Droid's transcripts and Cursor's, whose messages have the shape
// of Anthropic's API. The role is beside the message in Cursor's.
func roleEntry(line []byte) (speaker, string) {
	var in struct {
		Role    string `json:"role"`
		Message struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &in) != nil {
		return nobody, ""
	}
	switch in.Role + in.Message.Role {
	case "user":
		return notDone, ""
	case "assistant":
	default:
		return nobody, ""
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(in.Message.Content, &parts) != nil {
		var text string
		_ = json.Unmarshal(in.Message.Content, &text)
		return lastWords(text, false)
	}
	var texts []string
	calls := false
	for _, p := range parts {
		switch p.Type {
		case "text":
			texts = append(texts, p.Text)
		case "tool_use":
			calls = true
		}
	}
	return lastWords(strings.Join(texts, "\n"), calls)
}

func copilotEntry(line []byte) (speaker, string) {
	var in struct {
		Type string `json:"type"`
		Data struct {
			Content  json.RawMessage   `json:"content"`
			Requests []json.RawMessage `json:"toolRequests"`
		} `json:"data"`
	}
	if json.Unmarshal(line, &in) != nil {
		return nobody, ""
	}
	switch in.Type {
	case "user.message", "tool.execution_start", "tool.execution_complete":
		return notDone, ""
	case "assistant.message":
		var text string
		_ = json.Unmarshal(in.Data.Content, &text)
		return lastWords(text, len(in.Data.Requests) > 0)
	}
	return nobody, ""
}

func antigravityEntry(line []byte) (speaker, string) {
	var in struct {
		Source  string            `json:"source"`
		Type    string            `json:"type"`
		Content json.RawMessage   `json:"content"`
		Calls   []json.RawMessage `json:"tool_calls"`
	}
	if json.Unmarshal(line, &in) != nil || in.Type == "" || in.Source == "SYSTEM" {
		return nobody, ""
	}
	if in.Type != "PLANNER_RESPONSE" {
		return notDone, ""
	}
	var text string
	_ = json.Unmarshal(in.Content, &text)
	return lastWords(text, len(in.Calls) > 0)
}
