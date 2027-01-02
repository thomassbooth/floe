package domain

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/thomassbooth/floe/internal/observed"
)

// Handover is all that a server passes on to the release that takes its place in the
// same process, while the programs in its windows run on.
type Handover struct {
	// Sessions are as they are saved for a restart, but their windows keep their panes.
	Sessions []SavedSession
	// Orders has what a restart forgets of each session, by its name.
	Orders map[string]HeldSession
	// Recent has the names of the sessions, the last used last.
	Recent []string
	Jobs   HeldJobs
	Agents HeldAgents
	// Bells are the panes whose windows show that they rang.
	Bells []PaneID
	// LastPane is the last pane that was opened, so that no later one gets the number
	// of one that has closed, by which its programs may still speak of it.
	LastPane PaneID
	Panes    []HeldPane
	// Confined has the panes that have to do with a sandbox.
	Confined []HeldConfined
}

// HeldConfined is what floe knows of a pane and the sandbox in it.
type HeldConfined struct {
	Pane PaneID
	// Born is set if floe started the pane's program in a sandbox, for the one in the pane By.
	// Group is the pane where that began.
	Born      bool
	By, Group PaneID
	// Run is the name of the run that the pane's window is in, and Gate the pane whose gate
	// that run has, or 0 if that is Group.
	Run  string
	Gate PaneID
	// Spoke is set while what is said of the agent in the pane may come from a sandbox.
	Spoke bool
	// Been is set once one has spoken there.
	Been bool
}

// HeldSession is what a session remembers of its windows beyond how they show.
type HeldSession struct {
	// Focused has all windows from least to most recently focused, and Minimized those
	// that are, the last one last.
	Focused, Minimized []WindowID
	// LastWindow and LastPage are the last numbers given, which no other gets.
	LastWindow WindowID
	LastPage   PageID
}

// HeldPane is a pane that nobody reads or writes at the moment, while its program
// runs on. Whoever has it goes on with it from there. A window without one lost its
// program meanwhile.
type HeldPane struct {
	ID PaneID
	// State is all there is to its screen and its input, as its host wrote it down.
	State []byte
	// Terminal is the open file that is floe's end of its terminal.
	Terminal int
}

// HeldJobs are the jobs with all that a restart forgets of them.
type HeldJobs struct {
	Jobs []Job
	// Sandboxed is as Jobs.Sandboxed returns it.
	Sandboxed []string
	// Handed, LastTask, LastJob and Restored are as in Jobs.
	Handed   map[PaneID]TaskID
	LastTask TaskID
	LastJob  JobID
	Restored time.Time
	// Envs has the environment that the checks of each job run with.
	Envs map[JobID][]string
}

// HeldAgents is what there is to know of the agents until they are heard of again: who
// each is, what is open, and how it shows.
type HeldAgents struct {
	// Standing are those that run, and Made is how many there have been.
	Standing []observed.Standing
	Made     int
	// Processes are watched for their end.
	Processes []observed.Origin
	// Ahead is how far the times here are ahead of the clock on the wall.
	Ahead time.Duration
	// Windows has at most one for each pane.
	Windows []HeldWindow
}

// HeldWindow is what is known of the agent in a window, and what floe has to do with it.
// Most of it can be missing.
type HeldWindow struct {
	Pane PaneID
	// Shown is the agent as its window has it, and Behind how it is if that hides it.
	Shown  HeldAgent
	Behind *HeldRest
	Screen *HeldScreen
	// AtPrompt is set while the shell is at its prompt and no agent was heard of since.
	AtPrompt bool
	// Conversations are those that the agent in front had, and Told those whose own hooks
	// said that they are here.
	Conversations []string
	Told          []Conversation
	// Calls are open, and Requests can be answered by their ID.
	Calls    []ToolCall
	Requests []HeldRequest
	// Keyed, Drafted and Wrote are when somebody last typed there, wrote what is not sent
	// yet, and wrote anything.
	Keyed, Drafted, Wrote time.Time
	// First is what the agent was started for and has yet to be typed. Typed is when floe
	// last typed there, and Before the turn that the agent had last had then.
	First  string
	Typed  time.Time
	Before HeldTurn
	// Failed is the last turn that its task was told had failed, and FailedAt when.
	Failed   HeldTurn
	FailedAt time.Time
	// Asks is what it asks or last asked, and Ended the task that it said is over in the
	// turn that it may still be in.
	Asks  *HeldAsk
	Ended *HeldEnd
	// Unread is the last key typed into a question, if the agent may have yet to read it.
	Unread *HeldKey
}

// HeldKey is a key that was typed while a tool call asked, and what the window showed.
type HeldKey struct {
	Call   string
	Dialog Dialog
}

// HeldRest is an agent that shows as at work though it rests.
type HeldRest struct {
	Agent   HeldAgent
	Awaited bool
}

// HeldScreen is what a window last showed of its agent, as of Since, after it showed Was.
// It asks what it asks since Asked.
type HeldScreen struct {
	Notice       PaneNotice
	Was          AgentState
	Since, Asked time.Time
}

// HeldRequest is one that can be answered by its ID, through whoever says it again.
type HeldRequest struct {
	Agent, ID string
	Who       observed.Origin
	Name      string
	Question  *Question
}

// HeldTurn is a turn of an agent, by floe's own ID for that.
type HeldTurn struct {
	Agent           string
	Execution, Turn int
	Conversation    string
}

// HeldAsk is a question of an agent with a task, and what its leader was told of it.
type HeldAsk struct {
	ID, Requests  string
	Task          TaskID
	Leader        PaneID
	Since, Unread time.Time
	Standing      Standing
	Told          *HeldTold
}

// HeldTold is when a leader was told of a question, in which turn of its own and how often.
type HeldTold struct {
	Leader PaneID
	By     HeldTurn
	At     time.Time
	Times  int
	Rested bool
}

// HeldEnd is a task that an agent said is over, and when and in which turn it did.
type HeldEnd struct {
	Task TaskID
	By   HeldTurn
	At   time.Time
}

// HandOver writes down all but the jobs, the agents and the panes, and with sessions, as Save returns
// them, in case the caller has added to those.
func (s *Server) HandOver(sessions []SavedSession) Handover {
	byUse := s.Sessions()
	slices.SortFunc(byUse, func(a, b *Session) int { return int(int64(s.used[a.id]) - int64(s.used[b.id])) })
	recent := make([]string, len(byUse))
	for i, sess := range byUse {
		recent[i] = sess.name
	}
	h := Handover{Sessions: sessions, Recent: recent, LastPane: s.lastPane, Orders: make(map[string]HeldSession)}
	for _, sess := range s.Sessions() {
		h.Orders[sess.name] = HeldSession{
			Focused: slices.Clone(sess.history), Minimized: slices.Clone(sess.minimized),
			LastWindow: sess.lastWindow, LastPage: sess.lastPage,
		}
		for _, w := range sess.windows {
			if w.Bell {
				h.Bells = append(h.Bells, w.Pane)
			}
		}
	}
	slices.Sort(h.Bells)
	return h
}

// TakeOver has a new server go on with the sessions of the one before. title is what
// windows are called until their programs say otherwise. After an error the server is
// not to be used.
func (s *Server) TakeOver(h Handover, title string) error {
	taken := make(map[PaneID]bool)
	for _, saved := range h.Sessions {
		sess, err := s.restoreSession(saved, title, func(w SavedWindow) PaneID { return w.Pane })
		if err != nil {
			return err
		}
		if err := sess.takeOver(saved, h.Orders[saved.Name]); err != nil {
			return fmt.Errorf("take over session %q: %w", saved.Name, err)
		}
		for _, w := range saved.Windows {
			if w.Pane <= 0 || w.Pane > h.LastPane || taken[w.Pane] {
				return fmt.Errorf("take over session %q: bad pane number %d", saved.Name, w.Pane)
			}
			taken[w.Pane] = true
		}
	}
	for _, p := range h.Panes {
		if p.ID <= 0 || p.ID > h.LastPane {
			return errors.New("take over: a pane has a bad number")
		}
	}
	s.RestoreLeaders(h.Sessions)
	for _, name := range h.Recent {
		if sess, ok := s.SessionByName(name); ok {
			s.used[sess.id] = s.tick()
		}
	}
	for _, pane := range h.Bells {
		if sess, ok := s.SessionForPane(pane); ok {
			sess.MarkBell(pane)
		}
	}
	for _, w := range h.Agents.Windows {
		if sess, ok := s.SessionForPane(w.Pane); ok {
			sess.windows[sess.panes[w.Pane]].Agent = w.Shown.Agent()
		}
	}
	s.lastPane = h.LastPane
	return nil
}

// takeOver puts right what restoring saved could only work out from how the windows lie.
func (s *Session) takeOver(saved SavedSession, held HeldSession) error {
	sameWindows := func(a, b []WindowID) bool {
		return slices.Equal(slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b)))
	}
	if !sameWindows(held.Focused, s.history) || !sameWindows(held.Minimized, s.minimized) {
		return errors.New("its windows are not those that had focus or were minimized")
	}
	if held.LastWindow < s.lastWindow || held.LastPage < s.lastPage {
		return errors.New("a window or page has a bad number")
	}
	s.history, s.minimized = slices.Clone(held.Focused), slices.Clone(held.Minimized)
	s.lastWindow, s.lastPage = held.LastWindow, held.LastPage
	for i, w := range saved.Windows {
		s.stack.order[i] = w.ID
	}
	return nil
}

// HandOver returns the jobs for TakeOver, with none of the environments.
func (js *Jobs) HandOver() HeldJobs {
	jobs := js.List()
	// Whoever has no window is not to be found again where their last one was, which can be
	// another's by now.
	for i := range jobs {
		j := &jobs[i]
		j.Leader = j.Leader.placed()
		j.Crew = slices.Clone(j.Crew)
		for k := range j.Crew {
			j.Crew[k] = j.Crew[k].placed()
		}
		for k := range j.Tasks {
			t := &j.Tasks[k]
			t.Agent, t.Round.Reviewer, t.Finder = t.Agent.placed(), t.Round.Reviewer.placed(), t.Finder.placed()
		}
	}
	return HeldJobs{Jobs: jobs, Sandboxed: js.Sandboxed(), Handed: maps.Clone(js.handed), LastTask: js.lastTask, LastJob: js.lastJob, Restored: js.restored}
}

func (p Party) placed() Party {
	if p.Pane == 0 {
		p.Session, p.Window = "", 0
	}
	return p
}

// TakeOver replaces all jobs with those of the server before this one, whose agents run
// on: each task stays as it is. Only the checks and reviews that were cut off begin again.
// It returns the same reviewers as Restore.
func (js *Jobs) TakeOver(held HeldJobs, now time.Time) []Party {
	js.KeepSandboxed(held.Sandboxed)
	reviewers := js.takeUp(held.Jobs)
	js.lastTask, js.lastJob, js.restored = held.LastTask, held.LastJob, held.Restored
	maps.Copy(js.handed, held.Handed)
	for _, o := range js.ordered() {
		o.task.lookAgain(js, now)
	}
	return reviewers
}
