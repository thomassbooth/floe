package script

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/thomassbooth/floe/internal/domain"
)

// ErrNoTarget is wrapped by every error for a target that names no window.
var ErrNoTarget = errors.New("no such window")

// ErrEmptyTarget is for a target given as "". A script whose variable is unset
// passes one, so it is not taken to mean the script's own window.
var ErrEmptyTarget = errors.New("the target is empty, as when a shell variable is not set")

// Place is where a script runs, for targets without a session.
type Place struct {
	// Pane is zero outside floe.
	Pane domain.PaneID
	// Unknown is why it is not known where the script runs, if it is not. Only a
	// target that names its session can be found then.
	Unknown error
	// Recent is the session a bare window belongs to outside floe.
	Recent domain.SessionID
}

// TargetHelp is the help text for the ways to name a window.
const TargetHelp = `A TARGET names a window:
  SESSION:WINDOW   a window of a session, such as main:2 or main:logs
  WINDOW           a window of this session (inside floe) or else of the
                   most recently used one, by number or name
  . or left out    this window, inside floe; an empty TARGET is refused
A window's name is the one it was given, or else its title.`

// ResolveTarget finds the window a target names, by number first and then
// by label; a label must name only one window of its session.
func ResolveTarget(target string, windows []domain.WindowInfo, at Place) (domain.WindowInfo, error) {
	if target == "" {
		return domain.WindowInfo{}, ErrEmptyTarget
	}
	if target == "." {
		if at.Unknown != nil {
			return domain.WindowInfo{}, at.Unknown
		}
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
	split, here := false, false
	for i := range len(target) {
		if target[i] != ':' {
			continue
		}
		split = true
		session, window := target[:i], target[i+1:]
		if session == "" {
			// ":2" is window 2 of this session, as tmux reads it.
			here = true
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
		if at.Unknown != nil && (here || !split) {
			return domain.WindowInfo{}, at.Unknown
		}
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

// inHere looks in the script's own session, or else the most recent one.
func inHere(window string, windows []domain.WindowInfo, at Place) []domain.WindowInfo {
	if at.Unknown != nil {
		return nil
	}
	session := at.Recent
	for _, w := range windows {
		if at.Pane != 0 && w.Pane == at.Pane {
			session = w.Session
		}
	}
	return inSession(window, windows, func(w domain.WindowInfo) bool { return w.Session == session })
}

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
		if of(w) && w.Label.ForUser() == window {
			out = append(out, w)
		}
	}
	return out
}

// dedup drops windows found twice, as by two splits of one target.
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
