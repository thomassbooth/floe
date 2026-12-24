package domain

import "testing"

func TestTheClientInFrontOfTheUserIsToldOfAnAgent(t *testing.T) {
	const here, there = ClientID(1), ClientID(2) // there shows another machine
	type focus struct {
		client         ClientID
		focused, aside bool
	}
	for name, tc := range map[string]struct {
		detached bool // there never attached
		focus    []focus
		silent   ClientID
		want     ClientID
	}{
		"both show this machine":            {want: there},
		"looking here beats aside":          {focus: []focus{{there, true, true}}, want: here},
		"looking aside beats background":    {focus: []focus{{here, false, false}, {there, true, true}}, want: there},
		"even if it never attached":         {detached: true, focus: []focus{{here, false, false}, {there, true, true}}, want: there},
		"at neither, the one that shows it": {focus: []focus{{there, true, true}, {there, false, true}, {here, false, false}}, want: here},
		"a silent one is not in front":      {focus: []focus{{there, true, true}}, silent: here, want: there},
		"nor a silent one aside":            {focus: []focus{{here, false, false}, {there, true, true}}, silent: there, want: here},
	} {
		s := NewServer()
		s.AddClient(here)
		s.AddClient(there)
		sess, _ := s.CreateSession("work")
		for _, c := range []ClientID{here, there} {
			if c == there && tc.detached {
				continue
			}
			_ = s.Attach(c, sess.ID())
			s.Touch(c)
		}
		for _, f := range tc.focus {
			s.SetClientFocus(f.client, f.focused, f.aside)
		}
		if tc.silent != 0 {
			s.SetClientSilent(tc.silent, true)
		}
		if got, ok := s.ClientToNotify(); !ok || got.ID != tc.want {
			t.Errorf("%s: told %d, want %d", name, got.ID, tc.want)
		}
	}
}

func TestAClientThatNeverAttachedIsToldOnlyOnceItSaysSo(t *testing.T) {
	s := NewServer()
	s.AddClient(1) // such as a command
	if c, ok := s.ClientToNotify(); ok {
		t.Fatalf("told %d", c.ID)
	}
	s.SetClientFocus(1, true, true)
	if _, ok := s.ClientToNotify(); !ok {
		t.Fatal("nobody is told")
	}
}

func TestNobodyLooksAtASessionThroughATerminalThatShowsAnotherMachine(t *testing.T) {
	s := NewServer()
	s.AddClient(1)
	sess, _ := s.CreateSession("work")
	_ = s.Attach(1, sess.ID())
	s.SetClientFocus(1, true, true)
	if s.Watched(sess.ID()) {
		t.Fatal("it is watched")
	}
}
