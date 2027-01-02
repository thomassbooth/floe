package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// runsWorld is a Runs whose windows open in two projects, join and close in any order, while
// fsb has each run up or not. It goes by the registry alone, so it needs no fsb.
type runsWorld struct {
	r    *Runs
	home string
	next domain.PaneID
	open []domain.PaneID
	// guests are windows outside of any run, in which a sandbox was started by hand.
	guests []domain.PaneID
	// gates are the panes that have one, and twice those whose gate was ended without one.
	gates map[domain.PaneID]bool
	twice []domain.PaneID
	log   []string
}

func newRunsWorld(home string) *runsWorld {
	w := &runsWorld{home: home, gates: map[domain.PaneID]bool{}}
	w.r = w.runs()
	return w
}

func (w *runsWorld) runs() *Runs {
	return New(Options{Program: func() string { return "/nonexistent/fsb" }, Home: w.home, Gate: w.gate, Drop: w.drop})
}

func (w *runsWorld) gate(pane domain.PaneID) (path string, made bool, err error) {
	made = !w.gates[pane]
	w.gates[pane] = true
	return fmt.Sprintf("/gates/%d", pane), made, nil
}

func (w *runsWorld) drop(pane domain.PaneID) {
	if !w.gates[pane] {
		w.twice = append(w.twice, pane)
	}
	delete(w.gates, pane)
}

// The steps: a window opens in a project, one is opened from inside a run or by a guest's
// sandbox, also as the guest's window closes, one closes, and fsb begins or ends listening for
// a run.
func (w *runsWorld) steps() []string {
	// a2 is another worktree of the repository of a: the same home with fsb, another root.
	steps := []string{"open a", "open a2", "open b"}
	if len(w.guests) == 0 && w.next < 3 {
		steps = append(steps, "guest")
	}
	for _, pane := range w.guests {
		steps = append(steps, fmt.Sprintf("from %d", pane), fmt.Sprintf("shut %d", pane), fmt.Sprintf("late %d", pane))
	}
	for _, pane := range w.open {
		steps = append(steps, fmt.Sprintf("close %d", pane))
	}
	w.r.mu.Lock()
	defer w.r.mu.Unlock()
	for group := range w.r.runs {
		steps = append(steps, fmt.Sprintf("inside %d", group), fmt.Sprintf("listen %d", group))
	}
	slices.Sort(steps)
	return steps
}

func (w *runsWorld) do(step string) error {
	w.log = append(w.log, step)
	var arg domain.PaneID
	switch {
	case strings.HasPrefix(step, "open "):
		w.next++
		name := strings.TrimPrefix(step, "open ")
		in, err := w.r.enter(w.next, 0, project{home: name[:1], root: "/" + name}, true)
		if err != nil {
			return fmt.Errorf("a window cannot be opened in a sandbox: %w", err)
		}
		if in.root != "/"+name {
			return fmt.Errorf("a window in /%s joined the run of %s, which fsb refuses", name, in.root)
		}
		w.open = append(w.open, w.next)
	case step == "guest":
		w.next++
		w.guests, w.gates[w.next] = append(w.guests, w.next), true
	case strings.HasPrefix(step, "from "), strings.HasPrefix(step, "late "):
		// A window that the guest's sandbox opens is in a run of its own, with the guest's
		// gate. It was let in before the guest's window closed, and enters after that if late.
		fmt.Sscanf(step[len("from "):], "%d", &arg)
		if strings.HasPrefix(step, "late ") {
			w.shut(arg)
		}
		w.next++
		if _, err := w.r.enter(w.next, arg, project{home: "g", root: "/g"}, false); err == nil {
			w.open = append(w.open, w.next)
		}
	case strings.HasPrefix(step, "shut "):
		fmt.Sscanf(step, "shut %d", &arg)
		w.shut(arg)
	case strings.HasPrefix(step, "inside "):
		fmt.Sscanf(step, "inside %d", &arg)
		w.next++
		// A run that never came up refuses, and its window closes.
		if _, err := w.r.enter(w.next, arg, project{}, false); err == nil {
			w.open = append(w.open, w.next)
		}
	case strings.HasPrefix(step, "close "):
		fmt.Sscanf(step, "close %d", &arg)
		if !w.r.Over(arg) {
			return fmt.Errorf("pane %d was in no run", arg)
		}
		w.open = slices.DeleteFunc(w.open, func(p domain.PaneID) bool { return p == arg })
	case strings.HasPrefix(step, "listen "):
		fmt.Sscanf(step, "listen %d", &arg)
		w.r.mu.Lock()
		name := w.r.runs[arg].name
		w.r.mu.Unlock()
		socket := filepath.Join(w.home, ".fsb", "runs", name, "socket")
		if os.Remove(socket) != nil {
			_ = os.MkdirAll(filepath.Dir(socket), 0o755)
			_ = os.WriteFile(socket, nil, 0o600)
		}
	}
	return w.holds()
}

// upgrade has the Runs of a next server take over what there is, as the service hands it on:
// each pane with its sandbox, its run and the pane whose gate that run has.
func (w *runsWorld) upgrade() {
	var held []Held
	w.r.mu.Lock()
	for pane, group := range w.r.panes {
		in := w.r.runs[group]
		h := Held{Pane: pane, Group: in.sandbox, Gate: in.group, Run: in.name}
		if h.Gate == h.Group {
			h.Gate = 0
		}
		held = append(held, h)
	}
	w.r.mu.Unlock()
	guests := slices.Clone(w.guests)
	w.r = w.runs()
	w.r.Adopt(held, func(pane domain.PaneID) string { return fmt.Sprintf("/gates/%d", pane) }, func(pane domain.PaneID) bool { return slices.Contains(guests, pane) })
}

// shut closes a guest's window. Its gate ends with it, as whoever owns the panes does for a
// pane that Over says is in no run.
func (w *runsWorld) shut(pane domain.PaneID) {
	if !w.r.Over(pane) {
		w.drop(pane)
	}
	w.guests = slices.DeleteFunc(w.guests, func(p domain.PaneID) bool { return p == pane })
}

// holds says which rule is broken, if any.
func (w *runsWorld) holds() error {
	r := w.r
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.panes) != len(w.open) {
		return fmt.Errorf("%d panes are in runs, and %d windows are open", len(r.panes), len(w.open))
	}
	for pane, group := range r.panes {
		if in := r.runs[group]; in == nil || !in.panes[pane] {
			return fmt.Errorf("pane %d is in the run of %d, which does not have it", pane, group)
		}
	}
	names, live := map[string]bool{}, map[string]bool{}
	for group, in := range r.runs {
		if in.owns && !in.dead {
			if live[in.key()] {
				return fmt.Errorf("project %s has two runs that windows could join", in.root)
			}
			live[in.key()] = true
			if r.homes[in.key()] != group {
				return fmt.Errorf("the run of %d is up and no window of its project %s would join it", group, in.root)
			}
		}
		switch {
		case len(in.panes) == 0:
			return fmt.Errorf("the run of %d has no window and is still there", group)
		case in.gate != fmt.Sprintf("/gates/%d", group) || in.group != group:
			return fmt.Errorf("the run of %d has the gate %s", group, in.gate)
		case !w.gates[group]:
			return fmt.Errorf("the gate of the run of %d was ended while it has windows", group)
		case names[in.name]:
			return fmt.Errorf("two runs are called %s", in.name)
		}
		names[in.name] = true
	}
	for home, group := range r.homes {
		if in := r.runs[group]; in == nil || in.key() != home {
			return fmt.Errorf("project %s has the run of %d, which is not its own", home, group)
		}
	}
	for group := range w.gates {
		if r.runs[group] == nil && !slices.Contains(w.guests, group) {
			return fmt.Errorf("the gate of %d is still there, and nobody is to end it", group)
		}
	}
	if len(w.twice) > 0 {
		return fmt.Errorf("the gates of %v were ended twice", w.twice)
	}
	return nil
}

func TestWindowsJoinAndLeaveRunsInAnyOrder(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	const depth = 5
	orders := 0
	var try func(done []string)
	try = func(done []string) {
		home := filepath.Join(base, fmt.Sprint(orders))
		orders++
		w := newRunsWorld(home)
		for _, step := range done {
			if err := w.do(step); err != nil {
				t.Fatalf("after %q: %v", w.log, err)
			}
		}
		// Whatever went before, all windows can close, and nothing of a run is left.
		for _, pane := range slices.Clone(w.open) {
			if err := w.do(fmt.Sprintf("close %d", pane)); err != nil {
				t.Fatalf("after %q: %v", w.log, err)
			}
		}
		for _, pane := range slices.Clone(w.guests) {
			w.shut(pane)
		}
		if err := w.holds(); err != nil {
			t.Fatalf("after %q: %v", w.log, err)
		}
		if len(w.gates) != 0 {
			t.Fatalf("after %q the gates of %v are left", w.log, w.gates)
		}
		if len(w.r.runs)+len(w.r.homes)+len(w.r.panes) != 0 {
			t.Fatalf("after %q there are %d runs, %d projects and %d panes left", w.log, len(w.r.runs), len(w.r.homes), len(w.r.panes))
		}
		_ = os.RemoveAll(home)
		if len(done) == depth {
			return
		}
		// So it is after an upgrade of floe, whose next server knows the runs only by what
		// the one before says of their panes.
		up := newRunsWorld(home)
		for _, step := range done {
			_ = up.do(step)
		}
		up.upgrade()
		for _, pane := range up.open {
			if !up.r.Over(pane) {
				t.Fatalf("after %q and an upgrade, pane %d is in no run", up.log, pane)
			}
		}
		for _, pane := range slices.Clone(up.guests) {
			up.shut(pane)
		}
		if len(up.twice)+len(up.gates)+len(up.r.runs)+len(up.r.panes) != 0 {
			t.Fatalf("after %q and an upgrade, the gates of %v were ended twice, and the gates of %v, %d runs and %d panes are left", up.log, up.twice, up.gates, len(up.r.runs), len(up.r.panes))
		}
		_ = os.RemoveAll(home)
		again := newRunsWorld(home)
		for _, step := range done {
			_ = again.do(step)
		}
		next := again.steps()
		_ = os.RemoveAll(home)
		for _, step := range next {
			try(append(slices.Clone(done), step))
		}
	}
	try(nil)
	if orders < 1000 {
		t.Fatalf("only %d orders were tried", orders)
	}
	t.Logf("%d orders", orders)
}
