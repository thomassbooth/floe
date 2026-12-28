package ui

import (
	"errors"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/thomassbooth/floe/internal/domain"
)

// otherSession is what the server sends when it shows the client of
// newClient another session, whose only window is in the same place and
// has the same number.
func otherSession() domain.Snapshot {
	return domain.Snapshot{
		Session: 2,
		Name:    "play",
		Area:    domain.Rect{W: 100, H: 29},
		Focused: 1,
		Windows: []domain.WindowView{{
			ID: 1, Pane: 7, Title: "sh", Focused: true,
			Frame: testWindow, Content: testWindow.Inset(1),
		}},
	}
}

// closeWindow has window 1 of newClient close, leaving a window 2.
func (c *client) closeWindow() {
	c.t.Helper()
	c.change(func(s *domain.Snapshot) {
		s.Focused = 2
		s.Windows = []domain.WindowView{{
			ID: 2, Pane: 2, Title: "sh", Focused: true,
			Frame: testWindow, Content: testWindow.Inset(1),
		}}
	})
}

func (c *client) renaming() *prompt {
	c.t.Helper()
	c.prefix(',')
	p, ok := c.m.overlay.(*prompt)
	if !ok || p.label != "rename window" {
		c.t.Fatalf("overlay = %#v", c.m.overlay)
	}
	return p
}

func TestARenamePromptNamesTheWindowOfItsSession(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.renaming()
	// Anything else about the window may change under the prompt.
	c.change(func(s *domain.Snapshot) { s.Windows[0].Title = "vim" })
	c.typed("build")
	c.key(tea.Key{Code: tea.KeyEnter})
	want := domain.RenameWindow{Session: 1, ID: 1, Name: "build"}
	if got := sent[domain.RenameWindow](c.backend); len(got) != 1 || got[0] != want {
		t.Fatalf("sent %v, want %v", c.backend.applied, want)
	}
}

func TestARenamePromptClosesWithItsWindow(t *testing.T) {
	t.Parallel()
	for name, gone := range map[string]func(*client){
		"another session is shown": func(c *client) { c.show(otherSession()) },
		"the window closes":        (*client).closeWindow,
	} {
		t.Run(name, func(t *testing.T) {
			c := newClient(t)
			c.renaming()
			gone(c)
			if c.m.overlay != nil {
				t.Fatalf("the prompt is still open: %#v", c.m.overlay)
			}
			// What is typed next is for the window on the screen.
			c.typed("x")
			c.key(tea.Key{Code: tea.KeyEnter})
			if got := sent[domain.RenameWindow](c.backend); len(got) != 0 {
				t.Errorf("renamed with %v", got)
			}
			if got := sent[domain.SendKey](c.backend); len(got) != 2 {
				t.Errorf("typed %v, want x and enter", c.backend.applied)
			}
		})
	}
}

func TestARenamePromptForASessionOutlastsASwitch(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.prefix('$')
	c.show(otherSession())
	c.typed("x")
	c.key(tea.Key{Code: tea.KeyEnter})
	want := domain.RenameSession{ID: 1, Name: "workx"}
	if got := sent[domain.RenameSession](c.backend); len(got) != 1 || got[0] != want {
		t.Fatalf("sent %v, want %v", c.backend.applied, want)
	}
}

func TestADragEndsWithItsWindow(t *testing.T) {
	t.Parallel()
	for name, gone := range map[string]func(*client){
		"another session is shown": func(c *client) { c.show(otherSession()) },
		"the window closes":        (*client).closeWindow,
	} {
		for what, at := range map[string]domain.Point{
			"move":   {X: 20, Y: 5},
			"resize": {X: 49, Y: 16},
		} {
			t.Run(name+"/"+what, func(t *testing.T) {
				c := newClient(t)
				c.press(at.X, at.Y, tea.ModCtrl)
				c.move(at.X+3, at.Y+2, tea.ModCtrl)
				c.backend.applied = nil
				gone(c)
				if c.m.gesture != nil {
					t.Fatalf("still dragging: %#v", c.m.gesture)
				}
				c.move(0, 14, tea.ModCtrl)
				c.release(0, 14, tea.ModCtrl)
				if len(c.backend.applied) != 0 {
					t.Errorf("the rest of the drag sent %v", c.backend.applied)
				}
			})
		}
	}
}

func TestADragGoesOnWhileItsWindowMoves(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.press(20, 5, tea.ModCtrl)
	c.move(30, 8, tea.ModCtrl)
	c.change(func(s *domain.Snapshot) {
		s.Windows[0].Frame = domain.Rect{X: 20, Y: 8, W: 40, H: 12}
		s.Windows[0].Content = s.Windows[0].Frame.Inset(1)
	})
	c.move(31, 8, tea.ModCtrl)
	if got := sent[domain.PlaceWindow](c.backend); len(got) != 2 {
		t.Fatalf("placed %v, want twice", got)
	}
}

func TestAProgramsMouseEndsWithItsWindow(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.backend.states[1] = domain.PaneState{Mouse: domain.MouseReportDrags}
	c.backend.states[7] = domain.PaneState{Mouse: domain.MouseReportDrags}
	c.press(30, 10, 0)
	if got := sent[domain.SendMouse](c.backend); len(got) != 1 || got[0].Session != 1 || got[0].Window != 1 {
		t.Fatalf("the press sent %v", c.backend.applied)
	}
	c.backend.applied = nil
	c.show(otherSession())
	c.move(31, 10, 0)
	c.release(31, 10, 0)
	if len(c.backend.applied) != 0 {
		t.Errorf("the program of another session's window got %v", c.backend.applied)
	}
}

func TestASelectionEndsWithItsWindow(t *testing.T) {
	t.Parallel()
	c := newClient(t)
	c.backend.states[7] = domain.PaneState{}
	c.press(20, 8, 0)
	c.move(30, 8, 0)
	c.release(30, 8, 0)
	if c.m.selection == nil {
		t.Fatal("nothing was selected")
	}
	c.show(otherSession())
	if c.m.selection != nil {
		t.Error("the text of another session's window shows as selected")
	}
}

func TestAFailureForAWindowThatIsGoneIsNoNews(t *testing.T) {
	t.Parallel()
	failed := func(c *client, cmd domain.Command) string {
		c.m.notice = ""
		c.send(eventMsg{event: domain.CommandFailed{Command: cmd, Err: errors.New("unknown window")}})
		return c.m.notice
	}
	c := newClient(t)
	c.closeWindow()
	// The drag's last moves can cross the layout without the window.
	if got := failed(c, domain.PlaceWindow{Session: 1, ID: 1}); got != "" {
		t.Errorf("a closed window's failure says %q", got)
	}
	if got := failed(c, domain.PlaceWindow{Session: 1, ID: 2}); got == "" {
		t.Error("the failure for a window on the screen went unsaid")
	}
	// A window named with a key was never pointed at.
	if got := failed(c, domain.FocusWindow{ID: 1}); got == "" {
		t.Error("the failure of a key went unsaid")
	}
	if got := failed(c, nil); got == "" {
		t.Error("the server's own problem went unsaid")
	}
	c.show(otherSession())
	if got := failed(c, domain.CloseWindow{Session: 1, ID: 2}); got != "" {
		t.Errorf("another session's failure says %q", got)
	}
}
