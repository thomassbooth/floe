package script

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// ErrNoTarget is wrapped by every error for a target that names no window,
// so a caller can tell "there is no such window" from other failures.
var ErrNoTarget = errors.New("no such window")

// Place is where a script runs, which a target without a session is
// relative to.
type Place struct {
	// Pane is the pane the script runs in, or zero outside floe.
	Pane domain.PaneID
	// Recent is the session used most recently, which a window named
	// without its session belongs to outside floe.
	Recent domain.SessionID
}

// TargetHelp describes the ways to name a window, for help text.
const TargetHelp = `A TARGET names a window:
  SESSION:WINDOW   a window of a session, such as main:2 or main:logs
  WINDOW           a window of this session (inside floe) or else of the
                   most recently used one, by number or name
  . or nothing     this window, inside floe
A window's name is the one it was given, or else its title.`

// ResolveTarget finds the window a target names among windows. A window
// is named by its number or its label, numbers first; a label must name
// only one window of its session.
func ResolveTarget(target string, windows []domain.WindowInfo, at Place) (domain.WindowInfo, error) {
	if target == "" || target == "." {
		if at.Pane == 0 {
			return domain.WindowInfo{}, errors.New("not inside floe, so there is no window to act on; name one as SESSION:WINDOW")
		}
		for _, w := range windows {
			if w.Pane == at.Pane {
				return w, nil
			}
		}
		return domain.WindowInfo{}, fmt.Errorf("this window: %w", ErrNoTarget)
	}

	// A session or window name may itself hold a colon, so try every
	// split and keep the ones that name a window.
	var found []domain.WindowInfo
	split := false
	for i := range len(target) {
		if target[i] != ':' {
			continue
		}
		split = true
		session, window := target[:i], target[i+1:]
		if session == "" {
			// ":2" is window 2 of this session, as tmux reads it.
			found = append(found, inHere(window, windows, at)...)
			continue
		}
		found = append(found, inSession(window, windows, func(w domain.WindowInfo) bool { return w.SessionName == session })...)
	}
	if !split || len(found) == 0 {
		found = append(found, inHere(target, windows, at)...)
	}
	found = dedup(found)
	switch len(found) {
	case 0:
		return domain.WindowInfo{}, fmt.Errorf("%q: %w", target, ErrNoTarget)
	case 1:
		return found[0], nil
	}
	names := make([]string, len(found))
	for i, w := range found {
		names[i] = w.Target()
	}
	return domain.WindowInfo{}, fmt.Errorf("%q could be any of %s; name it by number", target, strings.Join(names, ", "))
}

// inHere finds a window in the session a target without one means: that
// of the pane the script runs in, or else the most recent.
func inHere(window string, windows []domain.WindowInfo, at Place) []domain.WindowInfo {
	session := at.Recent
	for _, w := range windows {
		if at.Pane != 0 && w.Pane == at.Pane {
			session = w.Session
		}
	}
	return inSession(window, windows, func(w domain.WindowInfo) bool { return w.Session == session })
}

// inSession finds the windows of one session that window names: the one
// with that number, or else those with that label.
func inSession(window string, windows []domain.WindowInfo, of func(domain.WindowInfo) bool) []domain.WindowInfo {
	if window == "" {
		return nil
	}
	if n, err := strconv.Atoi(window); err == nil {
		for _, w := range windows {
			if of(w) && int(w.Window) == n {
				return []domain.WindowInfo{w}
			}
		}
	}
	var out []domain.WindowInfo
	for _, w := range windows {
		if of(w) && w.Label == window {
			out = append(out, w)
		}
	}
	return out
}

// dedup drops windows found twice, as by two splits of one target, in
// place, and returns what is left.
func dedup(ws []domain.WindowInfo) []domain.WindowInfo {
	out := ws[:0]
	for _, w := range ws {
		seen := false
		for _, o := range out {
			if o.Pane == w.Pane {
				seen = true
			}
		}
		if !seen {
			out = append(out, w)
		}
	}
	return out
}
