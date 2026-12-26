package input

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

var prefix = domain.Key{Code: 'b', Mod: domain.ModCtrl}

type step struct {
	key  domain.Key
	want any // a domain.Command, an Action, or nil for nothing
	mode Mode
}

func run(t *testing.T, steps []step) {
	t.Helper()
	m := NewMachine(DefaultKeymap())
	for i, s := range steps {
		got, ok := m.Handle(s.key)
		var want Result
		switch w := s.want.(type) {
		case domain.Command:
			want.Command = w
		case Action:
			want.Action = w
		}
		if (s.want == nil) == ok {
			t.Fatalf("step %d (%s): got %+v (%v), want %v", i, s.key, got, ok, s.want)
		}
		if ok && got != want {
			t.Fatalf("step %d (%s): got %#v, want %#v", i, s.key, got, want)
		}
		if m.Mode() != s.mode {
			t.Fatalf("step %d (%s): mode %v, want %v", i, s.key, m.Mode(), s.mode)
		}
	}
}

func TestPlainKeysGoToThePane(t *testing.T) {
	a := char('a')
	run(t, []step{
		{a, domain.SendKey{Key: a}, Normal},
		{char('|'), domain.SendKey{Key: char('|')}, Normal},
	})
}

func TestPrefixRunsOneBinding(t *testing.T) {
	run(t, []step{
		{prefix, nil, Prefix},
		{char('|'), domain.SplitWindow{Dir: domain.Right}, Normal},
		{char('|'), domain.SendKey{Key: char('|')}, Normal},
	})
}

func TestPrefixTwiceSendsThePrefix(t *testing.T) {
	run(t, []step{
		{prefix, nil, Prefix},
		{prefix, domain.SendKey{Key: prefix}, Normal},
	})
}

func TestEscapeAndUnknownKeysCancelThePrefix(t *testing.T) {
	run(t, []step{
		{prefix, nil, Prefix},
		{special(domain.KeyEscape, 0), nil, Normal},
		{prefix, nil, Prefix},
		{char('y'), nil, Normal},
	})
}

func TestResizeRepeatsWithoutPrefix(t *testing.T) {
	grow := domain.ResizeWindow{Dir: domain.Right, Amount: resizeStep}
	shrink := domain.ResizeWindow{Dir: domain.Left, Amount: resizeStep}
	run(t, []step{
		{prefix, nil, Prefix},
		{char('L'), grow, Repeat},
		{char('L'), grow, Repeat},
		{special(domain.KeyLeft, domain.ModShift), shrink, Repeat},
		// A non-repeatable key ends repeat mode and is handled normally.
		{char('a'), domain.SendKey{Key: char('a')}, Normal},
	})
}

func TestRepeatModeHandsPrefixBackToNormal(t *testing.T) {
	run(t, []step{
		{prefix, nil, Prefix},
		{char('L'), domain.ResizeWindow{Dir: domain.Right, Amount: resizeStep}, Repeat},
		{prefix, nil, Prefix},
		{char('-'), domain.SplitWindow{Dir: domain.Down}, Normal},
	})
}

func TestNewWindowBinding(t *testing.T) {
	run(t, []step{
		{prefix, nil, Prefix},
		{char('c'), domain.NewWindow{}, Normal},
	})
}

func TestSessionBindings(t *testing.T) {
	run(t, []step{
		{prefix, nil, Prefix},
		{char('s'), ActionSessionSwitcher, Normal},
		{prefix, nil, Prefix},
		{char('C'), domain.CreateSession{}, Normal},
		{prefix, nil, Prefix},
		{char('$'), ActionRenameSession, Normal},
		{prefix, nil, Prefix},
		{char(','), ActionRenameWindow, Normal},
		{prefix, nil, Prefix},
		{char(')'), domain.CycleSession{Delta: 1}, Normal},
		{prefix, nil, Prefix},
		{char('d'), ActionDetach, Normal},
	})
}

func TestArrangeModeCapturesKeysUntilDone(t *testing.T) {
	run(t, []step{
		{prefix, nil, Prefix},
		{char('A'), ActionArrange, Arrange},
		{char('l'), domain.MoveWindow{Dir: domain.Right, Amount: 2}, Arrange},
		{char('j'), domain.MoveWindow{Dir: domain.Down, Amount: 1}, Arrange},
		{char('L'), domain.ResizeWindow{Dir: domain.Right, Amount: 2}, Arrange},
		{special(domain.KeyTab, domain.ModShift), domain.CycleFocus{Delta: -1}, Arrange},
		// Keys without a binding are swallowed, not typed into the pane.
		{char('w'), nil, Arrange},
		{prefix, nil, Arrange},
		{special(domain.KeyEscape, 0), ActionArrange, Normal},
		{char('l'), domain.SendKey{Key: char('l')}, Normal},
	})
}

func TestToggleArrangeAndReset(t *testing.T) {
	m := NewMachine(DefaultKeymap())
	m.ToggleArrange()
	if m.Mode() != Arrange {
		t.Fatal("expected arrange mode")
	}
	m.Reset()
	if m.Mode() != Arrange {
		t.Fatal("reset must not leave arrange mode")
	}
	m.ToggleArrange()
	if m.Mode() != Normal {
		t.Fatal("expected normal mode")
	}
	m.Handle(prefix)
	m.Reset()
	if m.Mode() != Normal {
		t.Fatal("reset should cancel the prefix")
	}
}

func TestSidebarBinding(t *testing.T) {
	run(t, []step{
		{prefix, nil, Prefix},
		{char('b'), ActionSidebar, Normal},
	})
}

func TestCopyModeCapturesKeysAndThePrefixComesBackToIt(t *testing.T) {
	m := NewMachine(DefaultKeymap())
	m.Handle(prefix)
	if res, ok := m.Handle(char('[')); !ok || res.Action != ActionCopyMode || m.Mode() != Normal {
		t.Fatalf("[ should ask the client for copy mode: %+v", res)
	}
	m.SetCopy(true)
	grow := domain.ResizeWindow{Dir: domain.Right, Amount: resizeStep}
	for i, s := range []struct {
		key  domain.Key
		want Result
		mode Mode
	}{
		{char('l'), Result{Action: ActionCursorRight}, Copy},
		{char('x'), Result{}, Copy}, // swallowed, not typed into the pane
		{prefix, Result{}, Prefix},
		{char('z'), Result{Command: domain.ToggleMaximize{}}, Copy},
		{prefix, Result{}, Prefix},
		{prefix, Result{}, Copy},
		{prefix, Result{}, Prefix},
		{special(domain.KeyEscape, 0), Result{}, Copy},
		{prefix, Result{}, Prefix},
		{char('L'), Result{Command: grow}, Repeat},
		{char('L'), Result{Command: grow}, Repeat},
		{char('l'), Result{Action: ActionCursorRight}, Copy},
		{special(domain.KeyEscape, 0), Result{Action: ActionLeaveCopy}, Copy},
	} {
		if got, ok := m.Handle(s.key); got != s.want || ok != (s.want != Result{}) || m.Mode() != s.mode {
			t.Fatalf("step %d (%s): got %+v in mode %v, want %+v in %v", i, s.key, got, m.Mode(), s.want, s.mode)
		}
	}
	m.Handle(prefix)
	m.Reset()
	if m.Mode() != Copy {
		t.Fatal("reset must not leave copy mode")
	}
	m.SetCopy(false)
	if m.Mode() != Normal {
		t.Fatal("copy mode should end")
	}
}

func TestArrangingEndsCopyMode(t *testing.T) {
	m := NewMachine(DefaultKeymap())
	m.SetCopy(true)
	m.Handle(prefix)
	m.Handle(char('A'))
	m.SetCopy(false)
	if m.Mode() != Arrange {
		t.Fatal("expected arrange mode")
	}
	m.Handle(special(domain.KeyEscape, 0))
	if m.Mode() != Normal {
		t.Fatal("copy mode must not come back after arranging")
	}
}
