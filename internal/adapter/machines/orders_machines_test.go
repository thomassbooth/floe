package machines

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/ssh"
	"github.com/thomassbooth/floe/internal/domain"
)

// farWorld knows how the machine at each address really is, and every connection made.
type farWorld struct {
	*Keeper
	rnd *rand.Rand
	// far is for the goroutines of the Keeper that dial, beside the walk. Its mu guards it.
	far   *rand.Rand
	at    map[string]State // Connected, Unreachable, NeedsLogin or NoFloe
	links map[*fakeLink]string
	told  []string
}

var farAddresses = []string{"a", "b"}

func (w *farWorld) dial(ctx context.Context, address string, stderr io.Writer) (Link, error) {
	w.mu.Lock()
	takes := time.Duration(w.far.IntN(4)) * 1500 * time.Millisecond
	// ssh can be there just as floe gives it up.
	late := w.far.IntN(2) == 0
	w.mu.Unlock()
	select {
	case <-time.After(takes):
	case <-ctx.Done():
		if !late {
			return nil, ctx.Err()
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	switch w.at[address] {
	case Unreachable:
		return nil, errOff
	case NoFloe:
		return nil, &needError{&ssh.Error{Cause: ssh.NoFloe}, farNeed}
	case NeedsLogin:
		if stderr == nil {
			return nil, &ssh.Error{Cause: ssh.NeedsLogin}
		}
	}
	return w.open(address), nil
}

var farNeed = &Need{here: "v2.0.0", far: ssh.Far{System: "Linux", Processor: "x86_64"}}

func (w *farWorld) open(address string) *fakeLink {
	l := &fakeLink{id: domain.MachineID(address), done: make(chan struct{})}
	w.links[l] = address
	return l
}

func (w *farWorld) install(ctx context.Context, e Entry, _ *Need, _ io.Writer) (Link, error) {
	select {
	case <-time.After(500 * time.Millisecond):
	case <-ctx.Done():
		return nil, &gaveUp{"given up"}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.at[e.Address] == Unreachable {
		return nil, errOff
	}
	w.at[e.Address] = Connected
	return w.open(e.Address), nil
}

// lose ends the connections to an address, or has them fall silent, which ssh takes for
// an end after 45 seconds.
func (w *farWorld) lose(address string, silent bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for l, to := range w.links {
		if to != address {
			continue
		}
		l.setSilent(silent)
		if !silent {
			l.Close()
			continue
		}
		go func() {
			time.Sleep(45 * time.Second)
			if !l.Connected() {
				l.Close()
			}
		}()
	}
}

func (w *farWorld) step(user chan func()) {
	list, _ := w.List()
	address := farAddresses[w.rnd.IntN(len(farAddresses))]
	var m Machine
	if len(list) > 0 {
		m = list[w.rnd.IntN(len(list))]
	}
	tell := func(format string, args ...any) { w.told = append(w.told, fmt.Sprintf(format, args...)) }
	busy := func(what string, does func()) {
		select {
		case user <- does:
			tell("%s", what)
		default: // the user has one terminal, and ssh has it
		}
	}
	switch n := w.rnd.IntN(20); {
	case n < 2:
		if _, err := w.Add(address, fmt.Sprint("m", w.rnd.IntN(3))); err == nil {
			tell("add %s", address)
		}
	case n < 5:
		to := []State{Connected, Unreachable, NeedsLogin, NoFloe}[w.rnd.IntN(4)]
		tell("becomes %s %d", address, to)
		w.mu.Lock()
		w.at[address] = to
		w.mu.Unlock()
		if to != Connected {
			w.lose(address, false)
		}
	case n < 6:
		tell("lose %s", address)
		w.lose(address, false)
	case n < 7:
		tell("silent %s", address)
		w.lose(address, true)
	case n < 8:
		tell("answers %s", address)
		w.mu.Lock()
		for l, to := range w.links {
			if to == address {
				l.setSilent(false)
			}
		}
		w.mu.Unlock()
	case m.ID == "":
	case n < 11:
		tell("select %s", m.Address)
		w.Connect(m.ID)
	case n < 12:
		tell("address %s to %s", m.Address, address)
		_ = w.SetAddress(m.ID, address)
	case n < 13:
		tell("remove %s", m.Address)
		_ = w.Remove(m.ID)
	case n < 14:
		tell("rename %s", m.Address)
		_ = w.Rename(m.ID, "r"+m.ID)
	case m.State == NeedsLogin:
		busy("login "+m.Address, func() { _ = w.Login(m.ID, io.Discard) })
	case m.State == NoFloe && m.Need != nil:
		busy("install "+m.Address, func() { _ = w.Install(context.Background(), m.ID, m.Need, io.Discard) })
	case n == 19:
		tell("give up")
		w.GiveUpLogin()
	}
}

// wrong compares what the list says with what is so. Nothing is on its way any more.
// looked is set once the user has selected each machine.
func (w *farWorld) wrong(looked bool) string {
	list, _ := w.List()
	w.mu.Lock()
	defer w.mu.Unlock()
	used := map[*fakeLink]bool{}
	for _, m := range list {
		is := w.at[m.Address]
		link, _ := m.Link.(*fakeLink)
		if link != nil {
			used[link] = true
		}
		switch {
		case m.State == Connecting:
			return "it says connecting for good"
		case (m.State == Connected) != (link != nil && link.Connected()):
			return fmt.Sprintf("state %d with link %v", m.State, link != nil)
		case m.State == Connected && w.links[link] != m.Address:
			return "it is connected to another address"
		case m.State == Connected:
		case is == Connected && (looked || m.State.retried()):
			return fmt.Sprintf("a machine that is there stays in state %d", m.State)
		case looked && m.State != is:
			return fmt.Sprintf("it says %d of a machine that is %d", m.State, is)
		}
	}
	for l := range w.links {
		if l.Connected() && !used[l] {
			return "a connection that nobody uses is left open"
		}
	}
	return ""
}

// However machines come and go, once all is quiet the list says how each is, and no
// connection is left over. FLOE_ORDERS is how many random walks to try instead of a few.
func TestInAnyOrderTheListEndsUpRight(t *testing.T) {
	walks := 40
	if n, err := strconv.Atoi(os.Getenv("FLOE_ORDERS")); err == nil {
		walks = n
	}
	count, first := map[string]int{}, map[string]string{}
	did := map[string]int{}
	for seed := range walks {
		synctest.Test(t, func(t *testing.T) {
			w := &farWorld{rnd: rand.New(rand.NewPCG(uint64(seed), 1)), far: rand.New(rand.NewPCG(uint64(seed), 2)), links: map[*fakeLink]string{}, at: map[string]State{}}
			for _, a := range farAddresses {
				w.at[a] = Connected
			}
			w.Keeper = newKeeper(&File{path: filepath.Join(t.TempDir(), "machines.json")}, "here", w.dial)
			w.put, w.roll = w.install, func() float64 { return 0.5 }
			user := make(chan func())
			go func() {
				for does := range user {
					does()
				}
			}()
			for range 10 + w.rnd.IntN(30) {
				w.step(user)
				if w.rnd.IntN(3) > 0 {
					time.Sleep(time.Duration(w.rnd.IntN(15)) * 100 * time.Millisecond)
				}
			}
			note := func(when, wrong string) {
				if wrong == "" {
					return
				}
				if count[wrong]++; count[wrong] == 1 || len(w.told) < strings.Count(first[wrong], ";") {
					first[wrong] = fmt.Sprintf("seed %d %s: %s;", seed, when, strings.Join(w.told, "; "))
				}
			}
			time.Sleep(6 * time.Minute)
			synctest.Wait()
			note("at rest", w.wrong(false))
			list, _ := w.List()
			for _, m := range list {
				w.Connect(m.ID)
			}
			time.Sleep(6 * time.Minute)
			synctest.Wait()
			note("once selected", w.wrong(true))
			for _, s := range w.told {
				did[strings.Fields(s)[0]]++
			}
			close(user)
			w.Close()
			for l := range w.links {
				if l.Connected() {
					note("closed", "a connection is left open after floe ends")
				}
			}
		})
	}
	t.Logf("%d walks: %v", walks, did)
	for _, rare := range []string{"login", "install", "address", "remove"} {
		if did[rare] == 0 {
			t.Errorf("no walk had: %s", rare)
		}
	}
	for wrong, n := range count {
		t.Errorf("%s, in %d walks, such as %s", wrong, n, first[wrong])
	}
}
