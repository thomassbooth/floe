package gate

import (
	"strings"
	"unicode/utf8"
)

// Request is something that a program in a sandbox asks of floe. Window is the ID of a window
// as WindowList has it, or 0 for the one that the request comes from.
type Request interface {
	name() string
	check(*checker)
}

var requests = []kind[Request]{
	kindOf[Request, Observe](), kindOf[Request, Report](), kindOf[Request, Describe](), kindOf[Request, Answered](),
	kindOf[Request, FromWindow](), kindOf[Request, ListWindows](), kindOf[Request, RenameWindow](), kindOf[Request, OpenWindow](), kindOf[Request, CloseWindow](),
	kindOf[Request, RunCommand](), kindOf[Request, SendKeys](), kindOf[Request, ReadWindow](),
	kindOf[Request, PromptAgent](), kindOf[Request, AskAgent](), kindOf[Request, AnswerAgent](),
	kindOf[Request, GiveTask](), kindOf[Request, EndTask](), kindOf[Request, PassTask](), kindOf[Request, FailTask](),
	kindOf[Request, ListTasks](), kindOf[Request, ShowTask](),
	kindOf[Request, ApplyJob](), kindOf[Request, ListJobs](), kindOf[Request, ShowJob](), kindOf[Request, PauseJob](),
	kindOf[Request, ResumeJob](), kindOf[Request, JobOutput](), kindOf[Request, JobProof](),
}

// FromWindow says which window of its sandbox the sender is in, for the requests after it on
// the same connection. One sandbox can have several windows that share a gate. It counts only
// among the windows of that sandbox, and only where the system does not tell the server which
// one it is: so it decides nothing that the sender could not do inside the sandbox anyway.
type FromWindow struct {
	Window int `json:"window"`
}

// ListWindows asks for the windows of the sender's group and the agents in them. With Since,
// the Seq of a WindowList, the reply waits until that is no longer how it is.
type ListWindows struct {
	Since uint64 `json:"since,omitempty"`
}

// RenameWindow names a window, or with "" has it go by its title again.
type RenameWindow struct {
	Window int    `json:"window,omitempty"`
	Name   string `json:"name"`
}

// Split is the side of a window that a new one takes.
type Split string

const (
	SplitRight Split = "right"
	SplitDown  Split = "down"
)

// OpenWindow opens a window in the sandbox, which never takes focus. It has no environment:
// that would reach the program that starts the sandbox, from outside of it.
type OpenWindow struct {
	// Split has it take half of Window, and without it the new one floats.
	Split  Split  `json:"split,omitempty"`
	Window int    `json:"window,omitempty"`
	Dir    string `json:"dir"`
	Name   string `json:"name,omitempty"`
	// Command is a program by its absolute path, and its arguments. Without it a shell runs.
	Command []string `json:"command,omitempty"`
	NewPage bool     `json:"new_page,omitempty"`
	// Helper has the agent in it work for the sender's, and opens it minimized.
	Helper bool `json:"helper,omitempty"`
	// Worktree is a branch. The server makes a git worktree of it for the window, from the
	// repository that Dir is in, unless there is one.
	Worktree string `json:"worktree,omitempty"`
}

// CloseWindow closes a window and ends its program.
type CloseWindow struct {
	Window int `json:"window,omitempty"`
}

// RunCommand types a command into a window's shell, if that is at its prompt, and enter.
type RunCommand struct {
	Window  int    `json:"window,omitempty"`
	Command string `json:"command"`
}

// SendKeys types into a window.
type SendKeys struct {
	Window int   `json:"window,omitempty"`
	Keys   []Key `json:"keys"`
}

// Key is either text to type or one key by its name, such as "enter" or "ctrl+c".
type Key struct {
	Text string `json:"text,omitempty"`
	Key  string `json:"key,omitempty"`
}

// CheckKeys says why keys are too many for one request, if they are.
func CheckKeys(keys []Key) error {
	all, presses := 0, 0
	for _, k := range keys {
		all += max(1, utf8.RuneCountInString(k.Text))
		presses += strings.Count(k.Text, "\n")
		if k.Key != "" {
			presses++
		}
	}
	if all > MaxKeys || presses > MaxPresses {
		return refuse(BadRequest, "that is %d keys, of which %d are keys by name or line breaks: at once there can be %d and %d, so send the rest after these", all, presses, MaxKeys, MaxPresses)
	}
	return nil
}

// ReadWindow asks for a window's screen, or with From for up to Lines of its lines from that
// one on. Lines are numbered from 0 for as long as the window is open.
type ReadWindow struct {
	Window int  `json:"window,omitempty"`
	From   *int `json:"from,omitempty"`
	Lines  int  `json:"lines,omitempty"`
	// Since is the Seq of a Screen. The reply waits until the window shows something else.
	Since uint64 `json:"since,omitempty"`
}

// PromptAgent types a prompt into a window's agent.
type PromptAgent struct {
	Window int    `json:"window,omitempty"`
	Text   string `json:"text"`
	// Follow asks for a Followed whenever it changes what becomes of the prompt.
	Follow bool `json:"follow,omitempty"`
	// First says that the agent was started for this, so that it is kept if the agent
	// asks something before it takes a prompt.
	First bool `json:"first,omitempty"`
}

// AskAgent asks a window's agent a question, and follows that as PromptAgent does. The server
// adds who asks, which is not for the sender to say.
type AskAgent struct {
	Window   int    `json:"window,omitempty"`
	Question string `json:"question"`
}

// AnswerAgent answers the question with an ID that a window's agent asks.
type AnswerAgent struct {
	Window   int    `json:"window,omitempty"`
	Question string `json:"question"`
	// Answers has one for each item of the question.
	Answers []Answer `json:"answers"`
}

// Answer picks options, counted from 1, or is typed.
type Answer struct {
	Picks []int  `json:"picks,omitempty"`
	Text  string `json:"text,omitempty"`
}

func (FromWindow) name() string   { return "from_window" }
func (ListWindows) name() string  { return "list_windows" }
func (RenameWindow) name() string { return "rename_window" }
func (OpenWindow) name() string   { return "open_window" }
func (CloseWindow) name() string  { return "close_window" }
func (RunCommand) name() string   { return "run" }
func (SendKeys) name() string     { return "send_keys" }
func (ReadWindow) name() string   { return "read_window" }
func (PromptAgent) name() string  { return "prompt" }
func (AskAgent) name() string     { return "ask" }
func (AnswerAgent) name() string  { return "answer" }

func (r FromWindow) check(c *checker) { c.number("window", r.Window) }

func (ListWindows) check(*checker) {}

func (r RenameWindow) check(c *checker) {
	c.number("window", r.Window)
	c.name("name", r.Name)
}

func (r OpenWindow) check(c *checker) {
	oneOf(c, "split", r.Split, "", SplitRight, SplitDown)
	c.number("window", r.Window)
	c.neededDir("dir", r.Dir)
	c.name("name", r.Name)
	c.found("command", r.Command)
	c.branch("worktree", r.Worktree)
	switch {
	case r.Split == "" && r.Window != 0:
		c.bad(`"window" is the one to split, so it needs a "split"`)
	case r.Split != "" && (r.NewPage || r.Helper):
		c.bad(`a "split" is neither on a "new_page" nor a "helper"`)
	case r.Helper && len(r.Command) == 0:
		c.bad(`a "helper" needs the "command" that starts it`)
	}
}

func (r CloseWindow) check(c *checker) { c.number("window", r.Window) }

func (r RunCommand) check(c *checker) {
	c.number("window", r.Window)
	c.needed("command", r.Command)
}

func (r SendKeys) check(c *checker) {
	c.number("window", r.Window)
	if len(r.Keys) == 0 {
		c.bad(`"keys" is missing or empty`)
	}
	if err := CheckKeys(r.Keys); err != nil {
		c.bad("%v", err)
		return
	}
	for _, k := range r.Keys {
		c.text("text", k.Text)
		c.name("key", k.Key)
		if (k.Text == "") == (k.Key == "") {
			c.bad(`each of "keys" has either a "text" or a "key"`)
		}
	}
}

func (r ReadWindow) check(c *checker) {
	c.number("window", r.Window)
	if c.number("lines", r.Lines); r.Lines > maxLines {
		c.bad(`"lines" is more than %d`, maxLines)
	}
	if r.From == nil {
		if r.Lines != 0 {
			c.bad(`"lines" needs a "from"`)
		}
		return
	}
	if c.number("from", *r.From); r.Since != 0 {
		c.bad(`"since" is for the screen, so it takes no "from"`)
	}
}

func (r PromptAgent) check(c *checker) {
	c.number("window", r.Window)
	c.needed("text", r.Text)
}

func (r AskAgent) check(c *checker) {
	c.number("window", r.Window)
	c.needed("question", r.Question)
}

func (r AnswerAgent) check(c *checker) {
	c.number("window", r.Window)
	c.named("question", r.Question)
	if len(r.Answers) == 0 {
		c.bad(`"answers" is missing or empty`)
	}
	if !c.count("answers", len(r.Answers), maxItems) {
		return
	}
	for _, a := range r.Answers {
		c.text("text", a.Text)
		if (a.Text == "") == (len(a.Picks) == 0) {
			c.bad(`each of "answers" has either "picks" or a "text"`)
		}
		if c.count("picks", len(a.Picks), maxOptions) {
			for _, p := range a.Picks {
				if c.number("picks", p); p == 0 {
					c.bad(`"picks" are counted from 1`)
				}
			}
		}
	}
}
