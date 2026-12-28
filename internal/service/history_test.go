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
	t.Parallel()
	c := start(t, newFakeHost()).open().c
	if got := history(t, c.Text(1, domain.Place{Line: 2}, domain.Place{Line: 3, X: 4}, true)); got.Text != "{2 0} {3 4} true" || got.Err != nil {
		t.Errorf("got %+v", got)
	}
	if got := history(t, c.Text(9, domain.Place{}, domain.Place{}, false)); !errors.Is(got.Err, domain.ErrPaneGone) {
		t.Errorf("a pane that has gone gave %+v", got)
	}
}

func TestOnlyTheLastSearchGoesOn(t *testing.T) {
	t.Parallel()
	c := start(t, newFakeHost()).open().c
	first := c.Search(1, "endless")
	if got := history(t, c.Search(1, "er")); len(got.Matches) != 1 || got.Matches[0].To != 2 || !got.More || got.Err != nil {
		t.Errorf("got %+v", got)
	}
	if got := history(t, first); !errors.Is(got.Err, domain.ErrSearchReplaced) || got.Matches != nil {
		t.Errorf("the search before it gave %+v", got)
	}
	if got := history(t, c.Search(9, "x")); !errors.Is(got.Err, domain.ErrPaneGone) {
		t.Errorf("a pane that has gone gave %+v", got)
	}

	last := c.Search(1, "endless")
	c.Close()
	if got := history(t, last); got.Err == nil {
		t.Errorf("closed, it gave %+v", got)
	}
}
