package service

import (
	"errors"

	"github.com/thomassbooth/floe/internal/domain"
)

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
	s.see(s.jobs.InReview())
	needed := s.jobs.Reviewers()
	// Its task's leader hears what comes of a review, so the rest of a reviewer calls
	// nobody: not while floe runs its command, nor while it waits to see its finding put right.
	for pane := range needed {
		s.questions.hush(pane)
	}
	for pane := range s.reviewers {
		if !needed[pane] {
			delete(s.reviewers, pane)
			s.host.Kill(pane)
		}
	}
	s.trees.discard(s.jobs.Scratches(), s.jobs.Discard)
}

// openReviewer opens a window for the reviewer of a task. Nothing is to come of one that
// waited to confirm its finding then.
func (s *jobService) openReviewer(t domain.Task) {
	s.jobs.ReviewerGone(t.ID)
	if s.open == nil {
		return
	}
	// The reviewer of work that was done in a sandbox reads and runs it, so it is in that
	// sandbox too: its checkout is a worktree of the same project. Any other is outside, as
	// a job is all in one sandbox or all outside.
	create := domain.CreateWindow{
		Dir: t.Round.Scratch, Program: domain.Program{Args: t.ReviewArgs, Env: s.checks.env(t.Job)},
		Name: t.Name + " review", Sandbox: domain.SandboxOff,
	}
	if job, _ := s.jobs.Job(t.Job); job.Sandbox || t.Sandbox {
		create.Program, create.Sandbox = domain.Program{Args: t.ReviewArgs, Sandbox: true}, domain.SandboxOn
	}
	w, err := s.open(t.Job, t.Agent.Pane, t.Agent.Session, create)
	if err != nil {
		s.act(s.jobs.NotOpened(t.ID, errors.Is(err, errNotShown), err.Error(), s.now()))
		return
	}
	s.reviewers[w.Pane] = true
	s.jobs.ReviewerOpened(t.ID, partyOf(w), s.now())
	s.changed = true
}
