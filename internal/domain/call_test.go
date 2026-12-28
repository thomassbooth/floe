package domain

import "testing"

func TestAMessageThatEndsByAskingSomething(t *testing.T) {
	for message, want := range map[string]bool{
		"":              false,
		"All done.":     false,
		"Which format?": true,
		"Two are done. Which format do you want? I would take CSV.":       true,
		"CSV or JSON?\n\nI recommend CSV.":                                true,
		"Which one?\n\n- CSV\n- JSON\n\nI recommend CSV.\n\nThanks!":      true,
		"Is it CSV?\n\nI took it.\n\nIt works.\n\nAll is done.":           false,
		"See:\n\n````md\n```sh\nmake\n```\nwhat?\n````\n\nShall I go on?": true,
		"See:\n\n````md\n```sh\nwhat?\n```\nwhy?\n````":                   false,
		"Shall I go on?🙂":                                         true,
		"Shall I go on (y/n)?:":                                   true,
		"<q>Shall I go on?</q>":                                   true,
		"Is 5\" ok? I think 6\" is better.":                       true,
		"It asks \"why?\" at 5\" or \"how?\"":                     false,
		"It is x ?= y":                                            false,
		"It is built.\n\n**Shall I go on?**":                      true,
		"It is built (shall I go on?)":                            true,
		"Really?!":                                                true,
		"どちらにしますか？":                                               true,
		"Which one?\n\n1. CSV\n2. JSON":                           true,
		"Which one?\n\n- CSV\n  for sheets\n- JSON\n":             true,
		"Which one?\r\n\r\n- CSV\r\n- JSON":                       true,
		"What I did?\n\nMuch.\n\nMore.\n\nThis:\n\n- CSV\n- JSON": false,
		"Which one?\n```\na\n\nb\n```":                            true,
		"I ran this:\n```\nwhat?\n```":                            false,
		"I ran this:\n```\nwhat?":                                 false,
		"The pattern is `a?` now":                                 false,
		"The pattern is `a?`":                                     false,
		"It said \"are you sure?\"":                               false,
		"It said “are you sure?”":                                 false,
		"> are you sure?\n\nI said yes.":                          false,
		"I said yes.\n\n> are you sure?":                          false,
		"See https://x.y/z?a=b and go":                            false,
		"See [Why?](https://x.y)":                                 false,
		"Is it https://x.y/z?":                                    true,
		"Shall I call it \"csv\"?":                                true,
		"Shall I run `make`?":                                     true,
		"The query is a?b=c":                                      false,
	} {
		if got := AsksAtEnd(message); got != want {
			t.Errorf("%q: %v", message, got)
		}
	}
}

func TestAJobGoesOnWhileAnythingIsToComeOfIt(t *testing.T) {
	js := planned(t) // button comes after api
	goesOn := func(helped bool) bool {
		return js.GoesOn(js.List()[0], func(Task) bool { return helped })
	}
	if !goesOn(false) {
		t.Error("not though the first task waits for its agent")
	}
	js.Begin(1, js.tick())
	js.end(server.Pane, TaskStuck, "which name?")
	if !goesOn(false) {
		t.Error("not though its leader has yet to hear")
	}
	stuck, _ := js.Task(1)
	js.Hear(1, stuck.Since)
	if goesOn(false) {
		t.Error("though its first task is stuck and the other waits for it")
	}
	if !goesOn(true) {
		t.Error("not though someone helped")
	}
	if js.GoesOn(Job{Name: "x"}, nil) {
		t.Error("one without tasks does")
	}
}

func TestACallLastsAsLongAsTheRest(t *testing.T) {
	s := NewServer()
	sess := twoAgents(t, s, "work")
	set := func(state AgentState) Agent {
		sess.SetAgent(1, Agent{Kind: "k", State: state}, t0, false)
		got, _ := s.WindowOfPane(1)
		return got.Agent
	}
	before := set(AgentWorking)
	set(AgentIdle)
	if !sess.CallFor(1, Call{}, true) || sess.CallFor(1, Call{}, true) {
		t.Error("it changes once")
	}
	if a := set(AgentIdle); !a.Hushed || a.Calls(before) || !a.Done() || !a.Attention() {
		t.Errorf("at rest: %+v", a)
	}
	if a := set(AgentWorking); a.Hushed || sess.CallFor(1, Call{}, true) {
		t.Errorf("at work again: %+v", a)
	}
	set(AgentIdle)
	sess.CallFor(1, Call{Reason: CallAsks}, false)
	got, _ := s.WindowOfPane(1)
	if a := got.Agent; !a.Calls(before) || a.Call.Reason != CallAsks {
		t.Errorf("one that asks: %+v", a)
	}
}
