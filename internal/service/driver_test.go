package service

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/thomassbooth/floe/internal/agent"
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/observed"
)

// driven is a driver with one agent, in pane 1. Nothing runs the service, so that the
// test can call the driver as the actor would.
type driven struct {
	*driverService
	t     *testing.T
	svc   *Service
	host  *fakeHost
	clock *clock
	c     *Client
	pid   int
	// woken are the waits that the driver asked for, and came counts what it told of.
	woken []time.Duration
	came  int
}

func drive(t *testing.T) *driven {
	t.Helper()
	host, clk := newFakeHost(), &clock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	svc := New(host, Options{Title: "sh", Now: clk.Now, After: clk.After})
	d := &driven{driverService: svc.driver, t: t, svc: svc, host: host, clock: clk, c: svc.Connect(), pid: 1}
	svc.driver.wake = func(at time.Time) { d.woken = append(d.woken, at.Sub(clk.Now())) }
	svc.driver.came = func() { d.came++ }
	d.does(domain.SetArea{Size: domain.Size{W: 80, H: 24}})
	d.does(domain.AttachSession{})
	host.setBusy(1, true)
	d.rests()
	return d
}

func (d *driven) does(cmd domain.Command) {
	d.t.Helper()
	reply := d.c.Request(cmd)
	for _, req := range d.svc.inbox.Drain() {
		d.svc.handle(req)
	}
	d.svc.followAgents()
	if r := result(d.t, reply); r.Err != nil {
		d.t.Fatal(r.Err)
	}
}

func (d *driven) says(what ...observed.Claim) {
	d.t.Helper()
	who := observed.Origin{Harness: "claude", Window: paneWindow(1), Process: observed.Process{PID: d.pid, Started: 1}}
	var all []observed.Observation
	for _, w := range what {
		d.clock.advance(time.Millisecond)
		all = append(all, observed.Observation{Who: who, At: d.clock.Now(), What: w})
	}
	d.does(domain.ObserveAgent{Pane: 1, Observations: all})
}

func (d *driven) rests() { d.says(observed.Began{}, observed.TurnEnded{How: agent.Completed}) }
func (d *driven) works() { d.says(observed.PromptTaken{}, observed.NobodyWaits{}) }
func (d *driven) asks() {
	d.says(observed.PromptTaken{}, observed.Asked{Kind: agent.Permission, Text: "Trust this folder?"})
}

func (d *driven) replaced() {
	d.says(observed.Ended{Reason: agent.Finished})
	d.pid++
	d.rests()
}

func (d *driven) key() {
	d.clock.advance(time.Millisecond)
	d.does(domain.Scripted{Pane: 1, Command: domain.SendKeys{Keys: []domain.Key{{Code: 'h', Text: "h"}}}})
}

// reads has the agent read keys, or not.
func (d *driven) reads(keys bool) {
	d.host.setDeaf(1, !keys)
	d.svc.paneOutput()
}

func (d *driven) isFree() bool {
	d.t.Helper()
	w, ok := d.server.WindowOfPane(1)
	if !ok {
		d.t.Fatal("the window is gone")
	}
	d.woken = nil
	return d.free(w)
}

// freeAfter checks that the agent is left alone for just that long, and that its user
// is woken then.
func (d *driven) freeAfter(wait time.Duration) {
	d.t.Helper()
	if d.isFree() || !slices.Equal(d.woken, []time.Duration{wait}) {
		d.t.Fatalf("woken after %v, want only after %v", d.woken, wait)
	}
	d.clock.advance(wait - time.Millisecond)
	if d.isFree() {
		d.t.Fatalf("free before %v were over", wait)
	}
	d.clock.advance(time.Millisecond)
	if !d.isFree() {
		d.t.Fatalf("not free after %v", wait)
	}
}

func (d *driven) pasted(want ...string) {
	d.t.Helper()
	if got := d.host.pastes[1]; !slices.Equal(got, want) {
		d.t.Fatalf("typed %q, want %q", got, want)
	}
}

func TestAnAgentIsTypedIntoOnlyWhileItIsFree(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		does func(*driven)
		wait time.Duration
	}{
		"it has yet to start on what was typed": {func(d *driven) { d.send(1, "one", func() {}, nil) }, startGrace},
		"it was not ready in time": {func(d *driven) {
			d.reads(false)
			d.send(1, "one", func() {}, nil)
			d.clock.advance(promptReady)
			d.svc.prompts.tick()
		}, startGrace},
		"someone types": {(*driven).key, draftGrace},
		"it rests with a draft from while it worked": {func(d *driven) {
			d.works()
			d.key()
			d.clock.advance(time.Hour)
			d.rests()
		}, draftGrace},
	} {
		t.Run(name, func(t *testing.T) {
			d := drive(t)
			if !d.isFree() || len(d.woken) != 0 {
				t.Fatal("an agent at rest is not free")
			}
			tc.does(d)
			d.freeAfter(tc.wait)
		})
	}
	for name, does := range map[string]func(*driven){
		"it works": (*driven).works,
		"it asks":  (*driven).asks,
		"a prompt is held for it": func(d *driven) {
			d.reads(false)
			d.send(1, "one", func() {}, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := drive(t)
			does(d)
			if d.isFree() || len(d.woken) != 0 {
				t.Fatalf("time alone does not make it free, but it is to be looked at after %v", d.woken)
			}
		})
	}
	t.Run("it has had a turn since", func(t *testing.T) {
		d := drive(t)
		d.send(1, "one", func() {}, nil)
		d.works()
		d.rests()
		if !d.isFree() {
			t.Fatal("not free")
		}
	})
}

func TestWhatIsHeldForAnAgentIsTypedUnlessItHasMovedOn(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		does func(d *driven, reason *bool)
		want error
	}{
		"nothing happens":               {func(*driven, *bool) {}, nil},
		"the reason is gone":            {func(_ *driven, reason *bool) { *reason = false }, errMoot},
		"it has had a turn":             {func(d *driven, _ *bool) { d.works(); d.rests() }, errMoot},
		"someone types":                 {func(d *driven, _ *bool) { d.key() }, errMoot},
		"another agent takes its place": {func(d *driven, _ *bool) { d.replaced() }, errReplaced},
		"it is never ready":             {func(d *driven, _ *bool) { d.clock.advance(promptReady); d.svc.prompts.tick() }, errNotReady},
	} {
		t.Run(name, func(t *testing.T) {
			d := drive(t)
			d.reads(false)
			reason, typed, before := true, 0, d.agents.turn(1).id
			var failed []error
			d.sendWhile(func() bool { return reason }, 1, "one", func() { typed++ }, func(err error) { failed = append(failed, err) })
			if !d.isTyping(1) || d.came != 0 || typed != 0 {
				t.Fatalf("not held: %+v", d)
			}
			tc.does(d, &reason)
			d.woken = nil
			if tc.want != errNotReady {
				d.reads(true)
				if !slices.Equal(d.woken, []time.Duration{startGrace}) {
					t.Errorf("woken after %v", d.woken)
				}
			}
			if d.isTyping(1) || d.came != 1 {
				t.Errorf("still typing: %v, and told of %d things", d.isTyping(1), d.came)
			}
			if tc.want != nil {
				d.pasted()
				if typed != 0 || len(failed) != 1 || !errors.Is(failed[0], tc.want) || !d.lastTyped(1).IsZero() {
					t.Errorf("typed %d times, last at %v, and failed with %v, want %v", typed, d.lastTyped(1), failed, tc.want)
				}
				return
			}
			d.pasted("one")
			if typed != 1 || len(failed) != 0 || !d.lastTyped(1).Equal(d.clock.Now()) || d.turnBefore(1) != before {
				t.Errorf("typed %d times, last at %v after turn %v, and failed with %v", typed, d.lastTyped(1), d.turnBefore(1), failed)
			}
		})
	}
}

func TestWhatAnAgentWasStartedForIsKeptWhileItAsks(t *testing.T) {
	t.Parallel()
	d := drive(t)
	d.asks()
	var got domain.Result
	d.promptFirst(0, domain.PromptAgent{Pane: 1, Text: "lead them"}, func(r domain.Result) { got = r })
	if got.Err != nil || !got.PromptKept {
		t.Fatalf("got %+v", got)
	}
	d.handFirst()
	d.pasted()
	d.works()
	d.rests()
	d.handFirst()
	d.pasted("lead them")
	d.clock.advance(time.Hour)
	d.handFirst()
	d.pasted("lead them")
}

func TestAClosedPaneLeavesNothingWithTheDriver(t *testing.T) {
	t.Parallel()
	d := drive(t)
	d.send(1, "one", func() {}, nil)
	d.keepFirst(1, "two")
	d.clock.advance(startGrace)
	d.reads(false)
	told := d.came
	d.send(1, "three", func() { t.Error("typed") }, func(err error) { t.Errorf("failed with %v", err) })
	d.svc.paneExited(domain.PaneExit{Pane: 1})
	if d.came != told {
		t.Error("told of a prompt whose window is gone")
	}
	if n := len(d.first) + len(d.typing) + len(d.typed) + len(d.paused) + len(d.before); n != 0 {
		t.Errorf("%d things are left of the pane", n)
	}
}

func TestAnAgentHasTimeToStartBeforeItsRestCounts(t *testing.T) {
	t.Parallel()
	if domain.TaskGrace < startGrace {
		t.Errorf("a task is acted on %v after floe typed, while its agent has %v to start", domain.TaskGrace, startGrace)
	}
}
