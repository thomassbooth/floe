package gate

import "time"

// Reply is what the server sends back to a request, by its id. Most requests get one. Followed
// and PassAnswer come after the first, whenever there is news. The sender trusts the server, so
// of a reply only the line is held to limits.
type Reply interface{ name() string }

var replies = []kind[Reply]{
	kindOf[Reply, Done](), kindOf[Reply, Refused](), kindOf[Reply, Noted](), kindOf[Reply, PassAnswer](),
	kindOf[Reply, WindowList](), kindOf[Reply, Opened](), kindOf[Reply, Screen](), kindOf[Reply, Typed](), kindOf[Reply, Followed](),
	kindOf[Reply, TaskReply](), kindOf[Reply, JobReply](), kindOf[Reply, LeaderAsked](), kindOf[Reply, Planned](),
	kindOf[Reply, Output](), kindOf[Reply, Text](),
}

// Done says that a request was carried out, where there is no more to say.
type Done struct{}

// Code is why a request was refused, for those who have to tell one reason from another.
type Code string

const (
	// BadRequest is a mistake in the request, and Unknown one that there is not.
	BadRequest   Code = "bad_request"
	Unknown      Code = "unknown"
	OtherVersion Code = "other_version"
	// TooLong is for a line, a reply that would be one included, and TooMany for what a
	// sandbox can have at once or do in a while.
	TooLong Code = "too_long"
	TooMany Code = "too_many"
	// NotAllowed is what no one in a sandbox may do, or not to that window.
	NotAllowed Code = "not_allowed"
	// OnlyUser is for the user to answer.
	OnlyUser Code = "only_user"
	// Gone is a window, a question, a task or a job that was there, and None one that
	// there is not.
	Gone Code = "gone"
	None Code = "none"
	// Blocked and Quiet are an agent that waits for an answer, or may do.
	Blocked Code = "blocked"
	Quiet   Code = "quiet"
	// Busy is a shell that is not done with the line before. It can be tried again.
	Busy Code = "busy"
	// Failed is for any other reason.
	Failed Code = "failed"
)

// Refused says that nothing was done, and why. It is an error as well.
type Refused struct {
	Code Code   `json:"code"`
	Text string `json:"text"`
}

func (r Refused) Error() string { return r.Text }

// Noted replies to Observe. ByAnother says that the window belongs to an agent that runs the
// one observed.
type Noted struct {
	ByAnother bool `json:"by_another,omitempty"`
}

// PassAnswer asks whoever sent an Observe with a question to pass an answer on to the agent,
// and to say with Answered what came of it.
type PassAnswer struct {
	// Answer is the ID of the answer.
	Answer       string `json:"answer"`
	Conversation string `json:"conversation,omitempty"`
	Child        string `json:"child,omitempty"`
	Request      string `json:"request"`
	// Answers has one for each item of the question.
	Answers []Answer `json:"answers"`
}

// WindowList has the windows of the sender's group. Seq is for the Since of ListWindows.
type WindowList struct {
	Seq     uint64   `json:"seq"`
	Windows []Window `json:"windows"`
}

// Window is a window and the agent in it. ID is what requests name it by.
type Window struct {
	ID int `json:"id"`
	// Session, Number and Page are where it is, as people name it: SESSION:NUMBER.
	Session string `json:"session"`
	Number  int    `json:"number"`
	Page    int    `json:"page"`
	Name    string `json:"name,omitempty"`
	// Yours is set for the window that the request came from.
	Yours bool   `json:"yours,omitempty"`
	Agent *Agent `json:"agent,omitempty"`
}

// Agent is what floe knows of a coding agent.
type Agent struct {
	Kind string `json:"kind,omitempty"`
	// State is "idle", "working", "blocked" or "quiet". Status is what people are told,
	// which can also be "done", "failed" or "asks leader".
	State  string `json:"state"`
	Status string `json:"status"`
	// Failed is set for an idle agent whose last turn failed.
	Failed  bool      `json:"failed,omitempty"`
	Failure string    `json:"failure,omitempty"`
	Resets  time.Time `json:"resets,omitzero"`
	Since   time.Time `json:"since,omitzero"`
	// Message is what a blocked agent asks, or why one failed.
	Message   string     `json:"message,omitempty"`
	Dir       string     `json:"dir,omitempty"`
	Branch    string     `json:"branch,omitempty"`
	About     string     `json:"about,omitempty"`
	Subagents []Subagent `json:"subagents,omitempty"`
	Question  *Question  `json:"question,omitempty"`
}

// Subagent is one that an agent runs, or that finished a short while ago.
type Subagent struct {
	ID      string    `json:"id,omitempty"`
	Kind    string    `json:"kind,omitempty"`
	About   string    `json:"about,omitempty"`
	State   string    `json:"state"`
	Failed  bool      `json:"failed,omitempty"`
	Since   time.Time `json:"since,omitzero"`
	Message string    `json:"message,omitempty"`
}

// Opened replies to OpenWindow. Worktree is the folder of a worktree that was made for it,
// and NewBranch is set if its branch was too.
type Opened struct {
	Window    Window `json:"window"`
	Worktree  string `json:"worktree,omitempty"`
	NewBranch bool   `json:"new_branch,omitempty"`
}

// Screen replies to ReadWindow with lines, of which the first has the number From.
type Screen struct {
	// Seq changes with what the window shows.
	Seq   uint64   `json:"seq"`
	From  int      `json:"from"`
	Lines []string `json:"lines"`
	// Top is the number of the first line on the screen, and Oldest that of the first
	// that floe still has.
	Top    int `json:"top"`
	Oldest int `json:"oldest"`
}

// Typed replies to PromptAgent and AskAgent.
type Typed struct {
	// Kept is set if the agent asks something first, and gets the prompt after that.
	Kept bool `json:"kept,omitempty"`
	// Followed is set if Followed replies are to come. If not, the agent's state in
	// WindowList is all there is to go by.
	Followed bool `json:"followed,omitempty"`
}

// Followed is what has become of a prompt.
type Followed struct {
	Started bool `json:"started,omitempty"`
	// Over is set in the last one.
	Over bool `json:"over,omitempty"`
	// Agent is missing once it has gone.
	Agent *Agent `json:"agent,omitempty"`
	// Said is the agent's answer, if it hands that over, and Unsure is set if floe cannot
	// tell which that is.
	Said   string `json:"said,omitempty"`
	Unsure bool   `json:"unsure,omitempty"`
}

// TaskReply has a task. Text is that in the form that was asked for, or what there is to tell
// whoever gave or ended it.
type TaskReply struct {
	Task Task   `json:"task"`
	Text string `json:"text,omitempty"`
}

// Task is how it stands with a task.
type Task struct {
	Name string `json:"name"`
	// State is "waiting", "working", "checking", "reviewing", "done", "stuck" or "stopped",
	// and Status what people are told, which can be more.
	State  string `json:"state"`
	Status string `json:"status"`
	// Report is also why it is stuck or stopped, and Failure how its check last failed.
	Report  string `json:"report,omitempty"`
	Failure string `json:"failure,omitempty"`
	// Agent is what the window of its agent is called.
	Agent string `json:"agent,omitempty"`
	// Paused is why its job is, if it is.
	Paused string `json:"paused,omitempty"`
}

// JobReply has a job. Text is that in the form that was asked for, or what came of applying it.
type JobReply struct {
	Job  Job    `json:"job"`
	Text string `json:"text,omitempty"`
}

// Job is how it stands with a job.
type Job struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	// Over is set once all of it is done and its check has run.
	Over bool `json:"over,omitempty"`
	// Paused is why it is, if it is.
	Paused string `json:"paused,omitempty"`
	// Failure is how its check failed, if it did.
	Failure string `json:"failure,omitempty"`
	// Yours is set if the sender's agent leads it, which is then not told again.
	Yours bool   `json:"yours,omitempty"`
	Tasks []Task `json:"tasks,omitempty"`
}

// LeaderAsked replies to a wait of an agent in place of what it waits for: one that it leads
// asks it something. Text says what, and how to answer.
type LeaderAsked struct {
	Text string `json:"text"`
}

// Planned replies to ApplyJob with Plan.
type Planned struct {
	// New is set for a job that begins, and Dir is the folder of one that there is.
	New bool   `json:"new,omitempty"`
	Dir string `json:"dir,omitempty"`
	// Leader, Agents and Reviewers are whose programs to look up. The last two name tasks.
	Leader    bool     `json:"leader,omitempty"`
	Agents    []string `json:"agents,omitempty"`
	Reviewers []string `json:"reviewers,omitempty"`
}

// Output replies to JobOutput.
type Output struct {
	// What says which run that was and how it went.
	What string `json:"what"`
	Text string `json:"text"`
	// Next is where the rest begins, or 0 if that was all.
	Next int `json:"next,omitempty"`
}

// Text replies with what floe would print.
type Text struct {
	Text string `json:"text"`
}

func (Done) name() string        { return "done" }
func (Refused) name() string     { return "refused" }
func (Noted) name() string       { return "noted" }
func (PassAnswer) name() string  { return "pass_answer" }
func (WindowList) name() string  { return "windows" }
func (Opened) name() string      { return "opened" }
func (Screen) name() string      { return "screen" }
func (Typed) name() string       { return "typed" }
func (Followed) name() string    { return "followed" }
func (TaskReply) name() string   { return "task" }
func (JobReply) name() string    { return "job" }
func (LeaderAsked) name() string { return "leader_asked" }
func (Planned) name() string     { return "planned" }
func (Output) name() string      { return "output" }
func (Text) name() string        { return "text" }
