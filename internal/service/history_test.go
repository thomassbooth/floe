package service

import (
	"errors"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/domain"
)

func history(t *testing.T, reply <-chan domain.History) domain.History {
	t.Helper()
	select {
	case h := <-reply:
		return h
	case <-time.After(5 * time.Second):
		t.Fatal("no answer")
		return domain.History{}
	}
}

func TestTextOfAPane(t *testing.T) {
	c := start(t, newFakeHost()).open().c
	if got := history(t, c.Text(1, domain.Place{Line: 2}, domain.Place{Line: 3, X: 4}, true)); got.Text != "{2 0} {3 4} true" || got.Err != nil {
		t.Errorf("got %+v", got)
	}
	if got := history(t, c.Text(9, domain.Place{}, domain.Place{}, false)); !errors.Is(got.Err, domain.ErrPaneGone) {
		t.Errorf("a pane that has gone gave %+v", got)
	}
}
