package script

import (
	"errors"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// targetWindows has a session "a:b" whose name holds a colon and a window
// named "2", to test ambiguous targets.
var targetWindows = []domain.WindowInfo{
	{Session: 1, SessionName: "main", Window: 1, Pane: 1, Label: "sh"},
	{Session: 1, SessionName: "main", Window: 2, Pane: 2, Label: "logs"},
	{Session: 1, SessionName: "main", Window: 3, Pane: 3, Label: "sh"},
	{Session: 2, SessionName: "a:b", Window: 1, Pane: 4, Label: "x:y"},
	{Session: 2, SessionName: "a:b", Window: 7, Pane: 5, Label: "2"},
}

func TestATargetWithoutItsSessionIsNotGuessedAt(t *testing.T) {
	lost := errors.New("nobody knows")
	at := Place{Unknown: lost, Recent: 2}
	for _, target := range []string{".", "1", ":1"} {
		if w, err := ResolveTarget(target, targetWindows, at); !errors.Is(err, lost) {
			t.Errorf("%q is %+v, %v", target, w, err)
		}
	}
	if _, err := ResolveTarget("main:1", targetWindows, at); err != nil {
		t.Error(err)
	}
	if _, err := ResolveTarget("main:99", targetWindows, at); !errors.Is(err, ErrNoTarget) {
		t.Error(err)
	}
}

func TestResolveTarget(t *testing.T) {
	inMain := Place{Pane: 2, Recent: 2}
	outside := Place{Recent: 2}
	for _, tc := range []struct {
		target string
		at     Place
		pane   domain.PaneID
		err    string
	}{
		{target: "main:2", at: outside, pane: 2},
		{target: "main:logs", at: outside, pane: 2},
		{target: "2", at: inMain, pane: 2},
		{target: "logs", at: inMain, pane: 2},
		{target: "3", at: inMain, pane: 3},
		{target: ":3", at: inMain, pane: 3},
		{target: ".", at: inMain, pane: 2},
		{target: "", at: inMain, err: "is empty"},
		// Outside floe a bare window is one of the most recent session.
		{target: "1", at: outside, pane: 4},
		{target: "x:y", at: outside, pane: 4},
		{target: "a:b:1", at: outside, pane: 4},
		{target: "a:b:x:y", at: outside, pane: 4},
		// A number is a window's number, or else a name.
		{target: "a:b:2", at: outside, pane: 5},
		{target: "a:b:7", at: outside, pane: 5},
		{target: "main:sh", at: outside, err: "main:1, main:3"},
		{target: "main:9", at: outside, err: "no such window"},
		{target: "nope:1", at: outside, err: "no such window"},
		{target: "logs", at: outside, err: "no such window"},
		{target: ".", at: outside, err: "not inside floe"},
		{target: ".", at: Place{Pane: 99}, err: "no such window"},
	} {
		w, err := ResolveTarget(tc.target, targetWindows, tc.at)
		switch {
		case tc.err != "":
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%q: got %v, %v; want error %q", tc.target, w.Target(), err, tc.err)
			}
		case err != nil:
			t.Errorf("%q: %v", tc.target, err)
		case w.Pane != tc.pane:
			t.Errorf("%q: got pane %d, want %d", tc.target, w.Pane, tc.pane)
		}
	}
}

func TestAMissingTargetSaysSo(t *testing.T) {
	_, err := ResolveTarget("main:9", targetWindows, Place{})
	if !errors.Is(err, ErrNoTarget) {
		t.Fatalf("got %v, want ErrNoTarget", err)
	}
}
