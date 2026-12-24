package machines

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/ssh"
	"github.com/thomassbooth/floe/internal/domain"
)

type fakeLink struct {
	id     domain.MachineID
	mu     sync.Mutex
	silent bool
	done   chan struct{}
	once   sync.Once
}

func (l *fakeLink) Connected() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	select {
	case <-l.done:
		return false
	default:
		return !l.silent
	}
}

func (l *fakeLink) setSilent(silent bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.silent = silent
}

func (l *fakeLink) Done() <-chan struct{}     { return l.done }
func (l *fakeLink) Machine() domain.MachineID { return l.id }
func (l *fakeLink) Close()                    { l.once.Do(func() { close(l.done) }) }
func (l *fakeLink) Drop()                     { l.Close() }
func (l *fakeLink) Why() string               { return "it broke" }

// lab dials fake machines, by address.
type lab struct {
	*Keeper
	t  *testing.T
	mu sync.Mutex
	// fails has why dialing an address fails, and asks those that need a login.
	fails map[string]error
	asks  map[string]bool
	ids   map[string]domain.MachineID
	links map[string]*fakeLink
	dials map[string][]time.Time
	// takes is how long a dial lasts.
	takes time.Duration
	began time.Time
}

func newLab(t *testing.T) *lab {
	l := &lab{
		t: t, fails: map[string]error{}, asks: map[string]bool{}, ids: map[string]domain.MachineID{},
		links: map[string]*fakeLink{}, dials: map[string][]time.Time{}, began: time.Now(),
	}
	l.Keeper = newKeeper(&File{path: filepath.Join(t.TempDir(), "machines.json")}, "here", l.dialFake)
	l.roll = func() float64 { return 0.5 }
	return l
}

func (l *lab) dialFake(ctx context.Context, address string, stderr io.Writer) (Link, error) {
	l.mu.Lock()
	l.dials[address] = append(l.dials[address], time.Now())
	takes := l.takes
	l.mu.Unlock()
	select {
	case <-time.After(takes):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.fails[address]; err != nil {
		return nil, err
	}
	if l.asks[address] && stderr == nil {
		return nil, &ssh.Error{Cause: ssh.NeedsLogin, Said: "Permission denied (password)."}
	}
	link := &fakeLink{id: l.ids[address], done: make(chan struct{})}
	l.links[address] = link
	return link, nil
}

func (l *lab) link(address string) *fakeLink {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.links[address]
}

func (l *lab) fail(address string, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.fails[address] = err
}

func (l *lab) add(address string) string {
	l.t.Helper()
	id, err := l.Add(address, address)
	if err != nil {
		l.t.Fatal(err)
	}
	synctest.Wait()
	return id
}

func (l *lab) is(id string, want State) Machine {
	l.t.Helper()
	synctest.Wait()
	list, _ := l.List()
	for _, m := range list {
		if m.ID == id {
			if m.State != want || (m.Link != nil) != (want == Connected) {
				l.t.Fatalf("after %v: state %v (%s), link %v, want state %v", time.Since(l.began), m.State, m.Problem, m.Link, want)
			}
			return m
		}
	}
	l.t.Fatalf("no machine %s", id)
	return Machine{}
}

// tried is when an address was dialed, since the lab began.
func (l *lab) tried(address string) (at []time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, d := range l.dials[address] {
		at = append(at, d.Sub(l.began))
	}
	return at
}

func inLab(t *testing.T, f func(*testing.T, *lab)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		l := newLab(t)
		f(t, l)
		l.Close()
		for address, link := range l.links {
			if link.Connected() {
				t.Errorf("the connection to %s was left open", address)
			}
		}
	})
}

var errOff = &ssh.Error{Said: "Connection refused"}

func TestAMachineThatIsOffIsTriedLessAndLessOften(t *testing.T) {
	inLab(t, func(t *testing.T, l *lab) {
		l.fail("box", errOff)
		id := l.add("box")
		if m := l.is(id, Unreachable); m.Problem != "Connection refused" {
			t.Errorf("problem = %q", m.Problem)
		}
		time.Sleep(10 * time.Minute)
		at := l.tried("box")
		var gaps []time.Duration
		for i := range at[1:] {
			gaps = append(gaps, at[i+1]-at[i])
		}
		for i, want := range []time.Duration{1, 2, 4, 8, 16, 32, 64, 120, 120} {
			if gaps[i] != want*time.Second {
				t.Fatalf("waits were %v", gaps)
			}
		}
		l.fail("box", nil)
		time.Sleep(maxWait)
		l.is(id, Connected)
	})
}

func TestSelectingAMachineTriesItAtOnce(t *testing.T) {
	inLab(t, func(t *testing.T, l *lab) {
		l.fail("box", errOff)
		id := l.add("box")
		time.Sleep(3 * time.Minute)
		l.fail("box", nil)
		l.mu.Lock()
		l.takes = 100 * time.Millisecond
		l.mu.Unlock()
		l.Connect(id)
		l.is(id, Connecting)
		time.Sleep(150 * time.Millisecond)
		l.is(id, Connected)
		n := len(l.tried("box"))
		l.Connect(id)
		time.Sleep(time.Minute)
		if l.is(id, Connected); len(l.tried("box")) != n {
			t.Error("a machine that is connected was connected again")
		}
	})
}

// The result has to be of a try that the user asked for, or an old one would
// have floe ask for a login on the spot.
func TestAFailureFromBeforeTheMachineWasSelectedDoesNotCount(t *testing.T) {
	inLab(t, func(t *testing.T, l *lab) {
		l.takes = time.Second
		l.asks["box"] = true
		id := l.add("box")
		time.Sleep(500 * time.Millisecond)
		l.Connect(id)
		time.Sleep(600 * time.Millisecond)
		l.is(id, Connecting)
		time.Sleep(time.Second)
		l.is(id, NeedsLogin)
		if n := len(l.tried("box")); n != 2 {
			t.Errorf("tried %d times", n)
		}
	})
}

func TestWhatOnlyTheUserCanChangeIsNotTriedAgain(t *testing.T) {
	for want, err := range map[State]error{
		NeedsLogin: &ssh.Error{Cause: ssh.NeedsLogin},
		NoFloe:     &ssh.Error{Cause: ssh.NoFloe},
		OtherFloe:  &otherFloe{host: "box", here: "v2", installed: "v1", running: "v1"},
	} {
		inLab(t, func(t *testing.T, l *lab) {
			l.fail("box", err)
			id := l.add("box")
			time.Sleep(time.Hour)
			l.is(id, want)
			if n := len(l.tried("box")); n != 1 {
				t.Errorf("state %v: tried %d times", want, n)
			}
			l.fail("box", nil)
			l.Connect(id)
			l.is(id, Connected)
		})
	}
}

func TestALostConnectionIsMadeAgain(t *testing.T) {
	inLab(t, func(t *testing.T, l *lab) {
		id := l.add("box")
		first := l.is(id, Connected).Link
		time.Sleep(time.Hour)
		l.link("box").Close()
		if m := l.is(id, Disconnected); m.Problem != "it broke" {
			t.Errorf("problem = %q", m.Problem)
		}
		time.Sleep(2 * time.Second)
		if l.is(id, Connected).Link == first {
			t.Error("it is the connection that was lost")
		}
	})
}

func TestAConnectionThatBreaksAtOnceIsNotMadeAgainEverySecond(t *testing.T) {
	inLab(t, func(t *testing.T, l *lab) {
		l.add("box")
		for range 600 {
			time.Sleep(time.Second)
			synctest.Wait()
			l.link("box").Close()
		}
		if n := len(l.tried("box")); n > 15 {
			t.Errorf("tried %d times in ten minutes", n)
		}
	})
}

func TestASilentConnectionComesBackOrIsReplaced(t *testing.T) {
	inLab(t, func(t *testing.T, l *lab) {
		id := l.add("box")
		first := l.link("box")
		first.setSilent(true)
		time.Sleep(5 * time.Second)
		l.is(id, Disconnected)
		first.setSilent(false)
		time.Sleep(lookEvery)
		if l.is(id, Connected).Link != Link(first) {
			t.Error("it was given up too soon")
		}
		first.setSilent(true)
		time.Sleep(silentLimit + 5*time.Second)
		if l.is(id, Connected).Link == Link(first) {
			t.Error("it was not replaced")
		}
	})
}

func TestAConnectionThatTookALoginIsNotGivenUpEarly(t *testing.T) {
	inLab(t, func(t *testing.T, l *lab) {
		l.asks["box"] = true
		id := l.add("box")
		l.is(id, NeedsLogin)
		if err := l.Login(id, io.Discard); err != nil {
			t.Fatal(err)
		}
		if list, _ := l.List(); list[0].State == NeedsLogin {
			t.Error("it would be asked for another login")
		}
		l.is(id, Connected)
		link := l.link("box")
		link.setSilent(true)
		time.Sleep(5 * time.Minute)
		l.is(id, Disconnected)
		link.setSilent(false)
		time.Sleep(lookEvery)
		l.is(id, Connected)

		// Unless the user asks.
		link.setSilent(true)
		time.Sleep(2 * lookEvery)
		l.Connect(id)
		l.is(id, NeedsLogin)
	})
}

func TestWaitsStartOverOnceTheUserTookPart(t *testing.T) {
	inLab(t, func(t *testing.T, l *lab) {
		l.asks["box"] = true
		id := l.add("box")
		for range 4 {
			l.Connect(id)
			l.is(id, NeedsLogin)
		}
		if err := l.Login(id, io.Discard); err != nil {
			t.Fatal(err)
		}
		l.is(id, Connected)
		l.link("box").Close()
		l.is(id, Disconnected)
		time.Sleep(2 * time.Second)
		l.is(id, NeedsLogin)
	})
}

func TestALoginThatFailsOrIsGivenUpLeavesTheMachineToTryAgain(t *testing.T) {
	inLab(t, func(t *testing.T, l *lab) {
		l.asks["box"] = true
		id := l.add("box")
		l.fail("box", &ssh.Error{Cause: ssh.NeedsLogin, Said: "Permission denied (password)."})
		if err := l.Login(id, io.Discard); err == nil || err.Error() != "Permission denied (password)." {
			t.Errorf("err = %v", err)
		}
		l.is(id, NeedsLogin)
		if l.GiveUpLogin() {
			t.Error("gave up a login that is over")
		}

		l.mu.Lock()
		l.takes = time.Hour
		l.mu.Unlock()
		result := make(chan error)
		go func() { result <- l.Login(id, io.Discard) }()
		synctest.Wait()
		if !l.GiveUpLogin() {
			t.Error("found no login to give up")
		}
		if err := <-result; err == nil {
			t.Error("the login went on")
		}
		if m := l.is(id, NeedsLogin); m.Problem != "the login was not finished" {
			t.Errorf("problem = %q", m.Problem)
		}
	})
}

func TestTheListFollowsTheFile(t *testing.T) {
	inLab(t, func(t *testing.T, l *lab) {
		a, b := l.add("a"), l.add("b")
		linkA, linkB := l.link("a"), l.link("b")
		// As another floe would.
		if err := l.file.Rename(a, "alpha"); err != nil {
			t.Fatal(err)
		}
		if err := l.file.SetAddress(b, "b2"); err != nil {
			t.Fatal(err)
		}
		l.reload()
		if m := l.is(a, Connected); m.Name != "alpha" || m.Link != Link(linkA) {
			t.Errorf("a name changed more than the name: %+v", m)
		}
		if l.is(b, Connected); linkB.Connected() || l.link("b2") == nil {
			t.Error("the new address was not taken")
		}
		if err := l.Remove(a); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if list, _ := l.List(); len(list) != 1 || linkA.Connected() {
			t.Errorf("after removing: %+v", list)
		}
	})
}

func TestTheSameMachineTwiceIsFoundOut(t *testing.T) {
	inLab(t, func(t *testing.T, l *lab) {
		l.ids = map[string]domain.MachineID{"a": "x", "b": "x", "c": "here", "d": "", "e": ""}
		a, b, c, d := l.add("a"), l.add("b"), l.add("c"), l.add("d")
		l.add("e")
		if m := l.is(a, Connected); m.SameAs != "b" || m.Here {
			t.Errorf("a = %+v", m)
		}
		if m := l.is(b, Connected); m.SameAs != "a" {
			t.Errorf("b = %+v", m)
		}
		if m := l.is(c, Connected); !m.Here || m.SameAs != "" {
			t.Errorf("c = %+v", m)
		}
		if m := l.is(d, Connected); m.Here || m.SameAs != "" {
			t.Errorf("d cannot say which it is, yet %+v", m)
		}
	})
}

func TestAMachineThatNeverAnswersIsGivenUp(t *testing.T) {
	inLab(t, func(t *testing.T, l *lab) {
		l.takes = time.Hour
		id := l.add("box")
		l.is(id, Connecting)
		time.Sleep(dialLimit)
		if m := l.is(id, Unreachable); m.Problem != "no answer within 30s" {
			t.Errorf("problem = %q", m.Problem)
		}
	})
}

func TestWaitsVaryWithinTheLimit(t *testing.T) {
	for _, roll := range []float64{0, 0.3, 0.999} {
		var r retry
		last := time.Duration(0)
		for i := range 50 {
			got := r.next(roll)
			if got < last || got > maxWait || got < 750*time.Millisecond {
				t.Fatalf("roll %v, wait %d is %v after %v", roll, i, got, last)
			}
			last = got
		}
		r.lasted(settled - 1)
		if got := r.next(roll); got < time.Minute {
			t.Errorf("a short connection had the waits start over: %v", got)
		}
		r.lasted(settled)
		if got := r.next(roll); got > 2*firstWait {
			t.Errorf("after a long connection the wait is %v", got)
		}
	}
}

func TestSleepIsAJumpInTheTimeOfDay(t *testing.T) {
	at := time.Now()
	if slept(at, at.Add(lookEvery), lookEvery) || slept(at, at.Add(3*time.Second), lookEvery) {
		t.Error("a late tick was taken for sleep")
	}
	if !slept(at, at.Add(time.Minute), lookEvery) {
		t.Error("a minute's sleep went unnoticed")
	}
}

func TestEachFailureHasItsState(t *testing.T) {
	for _, tt := range []struct {
		err  error
		want State
	}{
		{errors.New("read floe binary"), Unreachable},
		{&ssh.Error{Cause: ssh.OldFloe}, OtherFloe},
		{&ssh.Error{Cause: ssh.Interrupted}, NeedsLogin},
		{&ssh.Error{Cause: ssh.FloeFailed, Said: "no shell found"}, Unreachable},
		{&ssh.Error{}, Unreachable},
	} {
		if state, problem := judge(tt.err); state != tt.want || problem == "" {
			t.Errorf("%#v: %v, %q", tt.err, state, problem)
		}
	}
}
