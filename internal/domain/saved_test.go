package domain

import "testing"

func TestWhoOpenedAnAgentIsKeptOverARestart(t *testing.T) {
	server := NewServer()
	open := func(session string) (*Session, Window) {
		sess, err := server.CreateSession(session)
		if err != nil {
			t.Fatal(err)
		}
		sess.SetArea(Rect{W: 80, H: 24})
		w, err := sess.OpenAt("sh", server.NewPaneID(), Rect{})
		if err != nil {
			t.Fatal(err)
		}
		return sess, w
	}
	// The first to be restored was opened by one that comes later.
	first, helper := open("one")
	_, lead := open("two")
	first.OpenedBy(helper.ID, lead.Pane)

	saved := server.Save()
	again := NewServer()
	again.NewPaneID() // so that the numbers differ from before
	for _, ss := range saved {
		if _, err := again.RestoreSession(ss, "sh"); err != nil {
			t.Fatal(err)
		}
	}
	again.RestoreOpeners(saved)
	windows := again.Windows()
	if len(windows) != 2 || windows[0].OpenedBy != windows[1].Pane || windows[1].OpenedBy != 0 {
		t.Fatalf("restored %+v", windows)
	}
}
