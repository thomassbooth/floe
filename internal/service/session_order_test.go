package service

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestServiceTellsEveryClientAndSavesWhenASessionMoves(t *testing.T) {
	t.Parallel()
	store := &fakeStore{}
	h := startWithStore(t, newFakeHost(), store)
	c := h.open()
	c.apply(domain.CreateSession{Name: "work"})
	work := c.layoutUntil(named("work")).Session
	other := h.connect()
	other.apply(domain.AttachSession{Name: "1"})
	other.layoutUntil(named("1"))
	eventually(t, func() bool {
		saved, _ := store.last()
		return len(saved) == 2
	})

	c.apply(domain.MoveSession{ID: work, Before: 1})
	for _, cl := range []*testClient{c, other} {
		for cl.sessions.Sessions[0].Name != "work" {
			cl.next()
		}
	}
	eventually(t, func() bool {
		saved, _ := store.last()
		return len(saved) == 2 && saved[0].Name == "work"
	})
}
