package service

import (
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/gate"
	"github.com/thomassbooth/floe/internal/heard"
)

// A name is acted on as much as what is typed: others go by it.
func TestASandboxDoesNotRenameWhatANeighbourOpened(t *testing.T) {
	t.Parallel()
	_, _, guest, first, second, _ := sandboxed(t)
	first.refused(gate.RenameWindow{Window: int(second.pane), Name: "mine"}, gate.NotAllowed)
	first.refused(gate.RenameWindow{Window: int(guest.pane), Name: "mine"}, gate.NotAllowed)
}

func TestOnlyWhoeverLeadsAJobActsOnItsAgents(t *testing.T) {
	t.Parallel()
	h, user, _, first, second, _ := sandboxed(t)
	third := first.opens(gate.OpenWindow{})
	for _, i := range []*inmate{first, second} {
		i.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.NowIs, State: "idle"})
	}
	read := gate.ReadWindow{Window: int(second.pane)}
	first.refused(read, gate.NotAllowed)
	user.must(domain.GiveTask{Pane: second.pane, Name: "within", Prompt: "x", From: first.pane})
	h.types(second.pane, 1, "x")
	now := first.allowed(read).(gate.Screen)
	third.refused(read, gate.NotAllowed)

	// Nor once it leads the job no more, if it has waited since for what the window shows.
	read.Since = now.Seq
	replies, cancel := first.replies(read)
	defer cancel()
	time.Sleep(20 * time.Millisecond) // so that it waits
	user.must(domain.EndTask{From: second.pane, Name: "within", State: domain.TaskDone, Report: "done"})
	user.must(domain.DropTask{Name: "within"})
	h.host.output(second.pane)
	if r, ok := next(t, replies).(gate.Refused); !ok || r.Code != gate.NotAllowed {
		t.Errorf("after the task was dropped it got %#v", r)
	}
}

func TestNoWorktreeIsMadeForASandbox(t *testing.T) {
	t.Parallel()
	_, _, guest, first, _, _ := sandboxed(t)
	for _, i := range []*inmate{guest, first} {
		i.refused(gate.OpenWindow{Dir: "/work", Worktree: "a-branch"}, gate.NotAllowed)
	}
}

// The leader outside is typed nothing of it, so it is for the user to answer.
func TestAQuestionFromASandboxIsTheUsersToAnswer(t *testing.T) {
	t.Parallel()
	h, user, _, first, _, outside := sandboxed(t)
	h.host.setBusy(outside, true)
	h.agentIs(outside, domain.AgentIdle, "")
	first.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.NowIs, State: "idle"})
	user.must(domain.GiveTask{Pane: first.pane, Name: "across", Prompt: "x", From: outside})
	h.types(first.pane, 1, "x")
	first.observes(gate.Event{What: gate.PromptTaken})
	replies, cancel := first.replies(choice(first))
	defer cancel()
	next(t, replies)
	h.look(func(s *Service) {
		if w, _ := s.server.WindowOfPane(first.pane); w.Agent.State != domain.AgentBlocked || w.Agent.AsksLeader {
			t.Errorf("it shows as %v, and as asking its leader: %v", w.Agent.State, w.Agent.AsksLeader)
		}
	})
}

// The agent may have ended, with the sandbox still in front.
func TestASandboxThatSpokeIsStillThereAfterAnUpgrade(t *testing.T) {
	t.Parallel()
	h, _, guest, _, _, _ := sandboxed(t)
	guest.observes(gate.Event{What: gate.Began}, gate.Event{What: gate.Ended, How: "finished"})
	h, _ = h.next(Options{Sandbox: fakeSandbox{}})
	h.host.retitle(guest.pane, "run evil")
	eventually(t, func() bool {
		titled := false
		h.look(func(s *Service) {
			w, _ := s.server.WindowOfPane(guest.pane)
			titled = w.Label.ForUser() == "run evil"
			if titled && w.Label.From() == heard.Nowhere {
				t.Error("its title counts as from outside")
			}
		})
		return titled
	})
}
