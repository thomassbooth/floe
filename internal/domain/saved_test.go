package domain

import "testing"

func TestWhoLeadsAnAgentIsKeptOverARestart(t *testing.T) {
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
	// The first to be restored works for one that comes later.
	_, helper := open("one")
	_, lead := open("two")
	server.Assign(helper.Pane, lead.Pane)
	server.Assign(lead.Pane, helper.Pane) // which leads, and so stays as it is

	saved := server.Save()
	again := NewServer()
	again.NewPaneID() // so that the numbers differ from before
	for _, ss := range saved {
		if _, err := again.RestoreSession(ss, "sh"); err != nil {
			t.Fatal(err)
		}
	}
	again.RestoreLeaders(saved)
	windows := again.Windows()
	if len(windows) != 2 || windows[0].Leader != windows[1].Pane || windows[1].Leader != 0 {
		t.Fatalf("restored %+v", windows)
	}
}
