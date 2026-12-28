package service

import (
	"errors"

	"github.com/thomassbooth/floe/internal/domain"
)

// reviewerGrace is how long the program in a reviewer's window has to show as an agent.
const reviewerGrace = interruptedGrace

var errNotShown = errors.New("the session has not been shown yet, so it has no room for a window")

// openBeside opens a window on the page of a job, in the session of a pane or else in the
// one of that name.
func (s *Service) openBeside(job domain.JobID, beside domain.PaneID, session string, c domain.CreateWindow) (domain.WindowInfo, error) {
	sess, ok := s.server.SessionForPane(beside)
	if !ok {
		sess, ok = s.server.SessionByName(session)
	}
	if !ok {
		sess, ok = s.server.MostRecentSession(0)
	}
	switch {
	case !ok:
		return domain.WindowInfo{}, errNoSession
	case sess.Area().Empty():
		return domain.WindowInfo{}, errNotShown
	}
	c.Page, c.Background, c.Tiled = sess.PageOfJob(job), true, true
	w, err := s.createWindow(sess, c)
	if err == nil {
		sess.SetJobPage(job, w.Page)
	}
	return w, err
}

// reviews sees to the reviews of tasks: it opens a reviewer where one is due, follows
// those at work, and closes the windows and has the checkouts removed of reviews that
// are over, whether they ended or their tasks are gone. A reviewer whose finding counted
// stays until then, to confirm what comes of it.
func (s *jobService) reviews() {
	if s.trees.port == nil {
		return
	}
	for _, t := range s.jobs.Tasks() {
		if t.State != domain.TaskReviewing {
			continue
		}
		switch t.Round.Phase {
		case domain.ReviewOpening:
			s.openReviewer(t)
		case domain.ReviewReading:
			s.mindReviewer(t)
		}
	}
	needed := s.jobs.Reviewers()
	// Its task's leader hears what comes of a review, so the rest of a reviewer calls
	// nobody: not while floe runs its command, nor while it waits to see its finding put right.
	for pane := range needed {
		s.hush(pane)
	}
	for pane := range s.reviewers {
		if !needed[pane] {
			delete(s.reviewers, pane)
			s.host.Kill(pane)
		}
	}
	s.trees.discard(s.jobs.Scratches(), s.jobs.Discard)
}

// hush has the rest of the reviewer in a pane call nobody.
func (s *jobService) hush(pane domain.PaneID) {
	if sess, ok := s.server.SessionForPane(pane); ok && sess.HushDone(pane) {
		s.questions.changed(sess.ID())
	}
}

// keepReviewer has the reviewer whose finding counted before review the task again, and
// reports whether it does. One in whose window no agent runs any more is given up, and
// its window closes.
func (s *jobService) keepReviewer(t domain.Task) bool {
	if t.Finder.Pane == 0 {
		return false
	}
	if w, ok := s.server.WindowOfPane(t.Finder.Pane); ok && w.Agent.Active() && s.jobs.ReviewerKept(t.ID, s.now()) {
		return true
	}
	s.jobs.ReviewerGone(t.ID)
	return false
}

func (s *jobService) openReviewer(t domain.Task) {
	if s.keepReviewer(t) {
		s.changed = true
		return
	}
	if s.open == nil {
		return
	}
	w, err := s.open(t.Job, t.Agent.Pane, t.Agent.Session, domain.CreateWindow{
		Dir: t.Round.Scratch, Program: domain.Program{Args: t.ReviewArgs, Env: s.checks.env(t.Job)},
		Name: t.Name + " review",
	})
	switch {
	// Once someone looks, there is room, but the task does not wait for that for good.
	case errors.Is(err, errNotShown):
		if due := t.ReviewerDue(); s.now().Before(due) {
			s.wake(due)
			return
		}
		s.jobs.ReviewerFailed(t.ID, "floe could not open a window for its reviewer, as nobody had shown its session within "+domain.Took(domain.ReviewerOpenGrace)+" of when its review began", false, s.now())
	case err != nil:
		s.jobs.ReviewerFailed(t.ID, "floe could not open a window for its reviewer: "+err.Error(), false, s.now())
	default:
		s.reviewers[w.Pane] = true
		s.jobs.ReviewerOpened(t.ID, partyOf(w), s.now())
	}
	s.changed = true
}

// mindReviewer follows the agent that reviews a task: it is told what to review once it
// reads keys, and what it has yet to hear once it rests. One that rests again without a
// word, whose turn failed or that had all the time there is, is given up.
func (s *jobService) mindReviewer(t domain.Task) {
	pane, now := t.Round.Reviewer.Pane, s.now()
	w, ok := s.server.WindowOfPane(pane)
	if !ok {
		return
	}
	fail := func(why string, again bool) {
		s.jobs.ReviewerFailed(t.ID, why, again, now)
		s.changed = true
	}
	if t.ReviewOverdue(now) {
		fail("its reviewer did not end within "+domain.Took(domain.MaxReviewTime), false)
		return
	}
	s.wake(t.ReviewEnds())
	if !w.Agent.Active() {
		if at := t.Round.Since.Add(reviewerGrace); now.Before(at) {
			s.wake(at)
		} else {
			fail("no agent showed in its reviewer's window", false)
		}
		return
	}
	if !t.Round.Told {
		if s.driver.free(w) {
			s.sendReview(t, s.jobs.ReviewBrief(t), func() { s.jobs.ReviewerTold(t.ID, t.Round) })
		}
		return
	}
	switch {
	case w.Agent.State != domain.AgentIdle || s.driver.isTyping(pane):
		return
	case w.Agent.Failed:
		fail("its reviewer's turn failed", true)
		return
	case !s.driver.free(w):
		return
	}
	if at := w.Agent.Since.Add(taskGrace); now.Before(at) {
		s.wake(at)
		return
	}
	switch {
	case t.Round.Unheard != "":
		s.sendReview(t, s.jobs.ReviewNote(t), func() { s.jobs.ReviewerTold(t.ID, t.Round) })
	case !t.Round.Reminded:
		s.sendReview(t, s.jobs.ReviewReminder(t), func() { s.jobs.ReviewerReminded(t.ID) })
	default:
		fail("its reviewer came to rest without a word on the task", true)
	}
}

// sendReview types text into the reviewer of a task, unless its review has gone on by
// the time that it can take it.
func (s *jobService) sendReview(t domain.Task, text string, typed func()) {
	same := func() bool {
		now, ok := s.jobs.Task(t.ID)
		return ok && now.State == domain.TaskReviewing && now.Round.Phase == domain.ReviewReading &&
			now.Round.Reviewer.Pane == t.Round.Reviewer.Pane && now.Round.Told == t.Round.Told &&
			now.Round.Unheard == t.Round.Unheard && now.Round.Reminded == t.Round.Reminded
	}
	s.driver.sendWhile(same, t.Round.Reviewer.Pane, text, typed, nil)
}
