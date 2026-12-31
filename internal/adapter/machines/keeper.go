package machines

import (
	"context"
	"errors"
	"io"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/thomassbooth/floe/internal/adapter/settings"
	"github.com/thomassbooth/floe/internal/adapter/ssh"
	"github.com/thomassbooth/floe/internal/domain"
)

const (
	// dialLimit is for ssh and floe there together. ssh alone can take minutes
	// to give up on a machine that is off.
	dialLimit = 30 * time.Second
	// silentLimit is how long a connection may stay silent, once it counts as
	// that, before a new one is tried in its place.
	silentLimit = 10 * time.Second
	// lookEvery is how often a connection is looked at for whether it answers,
	// and a wait for whether this machine slept.
	lookEvery = time.Second
)

// Machine is a saved machine and how it is doing.
type Machine struct {
	Entry
	State State
	// Problem is a line on why it is not connected, or "".
	Problem string
	// SameAs is the name of another saved machine that turned out to be this
	// one, or "", and Here whether it is the one this floe runs on.
	SameAs string
	Here   bool
	// Host is which machine it is, as far as a connection has told.
	Host domain.MachineID
	// Need is what it takes in a NoFloe or OtherFloe, or nil if that is not known.
	Need *Need
	// Link is nil unless the machine is Connected.
	Link Link
}

// Keeper keeps a connection to each saved machine. Its methods are safe to call
// from any goroutine, and only Login waits for anything but the disk.
type Keeper struct {
	file *File
	here domain.MachineID
	// dial connects quietly, or with stderr has ssh ask on the terminal.
	dial func(ctx context.Context, address string, stderr io.Writer) (Link, error)
	// put installs, updates or restarts floe there, and connects.
	put     func(ctx context.Context, e Entry, need *Need, out io.Writer) (Link, error)
	roll    func() float64
	finders finders
	changed chan struct{}

	ctx  context.Context
	stop context.CancelFunc
	wg   sync.WaitGroup

	mu       sync.Mutex
	machines []*kept
	// broken is why the file could not be read. The machines are those from
	// before.
	broken error
	// giveUp ends a Login that waits for the user, and is nil without one.
	giveUp context.CancelFunc
}

// kept is a saved machine with the goroutine that connects it, run. The Keeper's
// mu guards all but the channels.
type kept struct {
	entry   Entry
	state   State
	problem string
	need    *Need
	link    Link
	id      domain.MachineID
	// asked is set from the user wanting the machine until run tries it, and
	// wake has run look.
	asked bool

	wake  chan struct{}
	given chan Link
	ctx   context.Context
	stop  context.CancelFunc
}

// Keep starts connecting to the machines in file, and follows it as it
// changes. here is this machine.
func Keep(file *File, connector Connector, here domain.MachineID) *Keeper {
	k := newKeeper(file, here, func(ctx context.Context, address string, stderr io.Writer) (Link, error) {
		c, err := connector.connect(ctx, address, stderr == nil, func() (*ssh.Link, error) {
			if stderr != nil {
				return ssh.DialAlone(ctx, address, stderr)
			}
			return ssh.DialQuietly(ctx, address)
		})
		if err != nil {
			return nil, err // a nil *Connection would be a Link that is not nil
		}
		return c, nil
	})
	k.put = func(ctx context.Context, e Entry, need *Need, out io.Writer) (Link, error) {
		c, err := connector.Install(ctx, e.Address, e.Name, need, true, out)
		if err != nil {
			return nil, err
		}
		return c, nil
	}
	k.finders = sshFinders()
	k.reload()
	watcher := settings.Watch(settings.WatchInterval, file.path)
	k.wg.Go(func() {
		defer watcher.Close()
		for {
			select {
			case <-watcher.Changed():
				k.reload()
			case <-k.ctx.Done():
				return
			}
		}
	})
	return k
}

func newKeeper(file *File, here domain.MachineID, dial func(context.Context, string, io.Writer) (Link, error)) *Keeper {
	k := &Keeper{file: file, here: here, dial: dial, roll: rand.Float64, changed: make(chan struct{}, 1)}
	k.ctx, k.stop = context.WithCancel(context.Background())
	return k
}

// Close ends every connection and returns when they are gone.
func (k *Keeper) Close() {
	k.stop()
	k.wg.Wait()
}

// Changed signals, coalesced, when List returns something else than before.
func (k *Keeper) Changed() <-chan struct{} { return k.changed }

func (k *Keeper) signal() {
	select {
	case k.changed <- struct{}{}:
	default:
	}
}

// List returns the saved machines in order, and why the file cannot be read if
// it cannot.
func (k *Keeper) List() ([]Machine, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := make([]Machine, len(k.machines))
	for i, m := range k.machines {
		out[i] = Machine{Entry: m.entry, State: m.state, Problem: m.problem, Link: m.link, Host: m.id, Here: m.id.Same(k.here), Need: m.need}
		for _, o := range k.machines {
			if o != m && m.id.Same(o.id) {
				out[i].SameAs = o.entry.Name
				break
			}
		}
	}
	return out, k.broken
}

// reload takes over what the file says now. A machine whose address changed
// starts afresh; another name changes nothing else.
func (k *Keeper) reload() {
	// With mu held, so that an older reading never comes after a newer one.
	k.mu.Lock()
	defer k.mu.Unlock()
	defer k.signal()
	list, err := k.file.Load()
	k.broken = err
	if err != nil || k.ctx.Err() != nil {
		return
	}
	next := make([]*kept, len(list))
	for i, e := range list {
		j := slices.IndexFunc(k.machines, func(m *kept) bool { return m.entry.ID == e.ID && m.entry.Address == e.Address })
		if j >= 0 {
			next[i] = k.machines[j]
			next[i].entry = e
			continue
		}
		next[i] = k.start(e)
	}
	for _, m := range k.machines {
		if !slices.Contains(next, m) {
			m.stop()
		}
	}
	k.machines = next
}

func (k *Keeper) start(e Entry) *kept {
	m := &kept{entry: e, wake: make(chan struct{}, 1), given: make(chan Link)}
	m.ctx, m.stop = context.WithCancel(k.ctx)
	k.wg.Go(func() { k.run(m, e.Address) })
	return m
}

// Add saves a machine and starts connecting to it.
func (k *Keeper) Add(address, name string) (id string, err error) {
	e, err := k.file.Add(address, name)
	if err != nil {
		return "", err
	}
	k.reload()
	return e.ID, nil
}

// Rename changes only what a machine is called.
func (k *Keeper) Rename(id, name string) error { return k.after(k.file.Rename(id, name)) }

// SetAddress connects to the machine at its new address.
func (k *Keeper) SetAddress(id, address string) error {
	return k.after(k.file.SetAddress(id, address))
}

// Remove forgets a machine and ends the connection. All there runs on.
func (k *Keeper) Remove(id string) error { return k.after(k.file.Remove(id)) }

func (k *Keeper) after(err error) error {
	if err == nil {
		k.reload()
	}
	return err
}

func (k *Keeper) find(id string) *kept {
	i := slices.IndexFunc(k.machines, func(m *kept) bool { return m.entry.ID == id })
	if i < 0 {
		return nil
	}
	return k.machines[i]
}

// Connect is for a machine that the user wants now: unless it is Connected and
// answers, it is Connecting once this returns, and tried without further wait.
func (k *Keeper) Connect(id string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	m := k.find(id)
	if m == nil || m.link != nil && m.link.Connected() {
		return
	}
	m.asked = true
	m.state, m.problem, m.need = Connecting, "", nil
	select {
	case m.wake <- struct{}{}:
	default:
	}
	k.signal()
}

// Login connects to a machine with ssh asking on the terminal, which must be
// free for it. What ssh says goes to stderr.
func (k *Keeper) Login(id string, stderr io.Writer) error {
	m, e, ctx, done, err := k.withUser(id)
	if err != nil {
		return err
	}
	defer done()
	link, err := k.dial(ctx, e.Address, stderr)
	if err != nil {
		state, problem := judge(err)
		k.fail(m, state, problem, NeedOf(err))
		return errors.New(problem)
	}
	return k.give(m, link)
}

// Install does what the Need of a machine asks for, which the user agreed to,
// and connects to it. The terminal is as for Login. An error says all that the
// user needs, and wraps context.Canceled if they gave up.
func (k *Keeper) Install(ctx context.Context, id string, need *Need, out io.Writer) error {
	m, e, own, done, err := k.withUser(id)
	if err != nil {
		return err
	}
	defer done()
	defer context.AfterFunc(ctx, done)()
	state := k.stateOf(m)
	link, err := k.put(own, e, need, out)
	if err != nil {
		problem := need.verbNoun() + " failed; enter looks at it again"
		if errors.Is(err, context.Canceled) {
			problem = need.verbNoun() + " was not finished"
		}
		if found := NeedOf(err); found != nil {
			var why string
			if state, why = judge(err); found.Anew() {
				problem = why
			}
			need = found
		}
		k.fail(m, state, problem, need)
		return err
	}
	return k.give(m, link)
}

// withUser is for what waits for the user, which GiveUpLogin ends.
func (k *Keeper) withUser(id string) (m *kept, e Entry, ctx context.Context, done func(), err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if m = k.find(id); m == nil {
		return nil, Entry{}, nil, nil, errGone
	}
	ctx, cancel := context.WithCancel(m.ctx)
	k.giveUp = cancel
	return m, m.entry, ctx, func() {
		k.mu.Lock()
		k.giveUp = nil
		k.mu.Unlock()
		cancel()
	}, nil
}

// give hands a link that took the user to the goroutine of its machine.
func (k *Keeper) give(m *kept, link Link) error {
	// By the time this returns it must no longer be one that needs a login.
	k.set(m, Connecting, "", nil)
	select {
	case m.given <- link:
		return nil
	case <-m.ctx.Done():
		link.Close()
		return errGone
	}
}

// GiveUpLogin ends a Login, and reports whether there was one.
func (k *Keeper) GiveUpLogin() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.giveUp == nil {
		return false
	}
	k.giveUp()
	return true
}

// run connects m, again and again, until it is stopped.
func (k *Keeper) run(m *kept, address string) {
	var again retry
	for m.ctx.Err() == nil {
		k.answer(m)
		ctx, cancel := context.WithTimeout(m.ctx, dialLimit)
		link, err := k.dial(ctx, address, nil)
		cancel()
		if m.ctx.Err() != nil {
			if link != nil {
				link.Close()
			}
			return
		}
		// login is set for a link that took the user to make.
		login := false
		if err != nil {
			state, problem := judge(err)
			if !k.fail(m, state, problem, NeedOf(err)) {
				continue
			}
			link, login = k.rest(m, &again), true
		}
		for link != nil {
			began := time.Now()
			k.hold(m, link, login)
			if m.ctx.Err() != nil {
				return
			}
			again.lasted(time.Since(began))
			if !k.set(m, Disconnected, link.Why(), nil) {
				break
			}
			link, login = k.rest(m, &again), true
		}
	}
}

// rest waits until m should be tried again, and returns nil, or until Login has
// connected it. Where only the user can help, it waits for them.
func (k *Keeper) rest(m *kept, again *retry) Link {
	wait := again.next(k.roll())
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	last := time.Now()
	for {
		select {
		case <-m.ctx.Done():
			return nil
		case <-m.wake: // how often it failed before the user came says nothing now
			again.failed = 0
			return nil
		case link := <-m.given:
			again.failed = 0
			return link
		case <-tick.C:
		}
		now := time.Now()
		woke := slept(last, now, lookEvery)
		if woke {
			again.failed = 0
		}
		last = now
		wait -= lookEvery
		if (woke || wait <= 0) && k.stateOf(m).retried() {
			return nil
		}
	}
}

// hold returns when the link is gone. One that stays silent is given up before
// ssh does so, unless it took a login, which a new one would take again.
func (k *Keeper) hold(m *kept, link Link, login bool) {
	defer link.Close()
	k.mu.Lock()
	m.id = link.Machine()
	k.mu.Unlock()
	k.set(m, Connected, "", link)
	tick := time.NewTicker(lookEvery)
	defer tick.Stop()
	silent := time.Duration(0)
	for {
		wanted := false
		select {
		case <-m.ctx.Done():
			if k.ctx.Err() == nil {
				link.Drop() // it was taken off the list, and floe goes on
			}
			return
		case <-link.Done():
			return
		case extra := <-m.given:
			extra.Close()
			continue
		case <-m.wake:
			wanted = true
		case <-tick.C:
			silent += lookEvery
		}
		switch {
		case link.Connected():
			if wanted || k.stateOf(m) != Connected {
				k.set(m, Connected, "", link)
			}
			silent = 0
		case wanted || silent > silentLimit && !login:
			link.Drop()
			return
		case k.stateOf(m) == Connected:
			k.set(m, Disconnected, "it does not answer", nil)
		}
	}
}

func (k *Keeper) stateOf(m *kept) State {
	k.mu.Lock()
	defer k.mu.Unlock()
	return m.state
}

// answer marks what the user asked for as about to be done.
func (k *Keeper) answer(m *kept) {
	k.mu.Lock()
	defer k.mu.Unlock()
	m.asked = false
	select {
	case <-m.wake:
	default:
	}
}

// set reports false if the user has asked for the machine meanwhile, which is
// then still Connecting and to be tried at once.
func (k *Keeper) set(m *kept, state State, problem string, link Link) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.setLocked(m, state, problem, nil, link)
}

// fail is set for a connection that could not be made, with what it takes.
func (k *Keeper) fail(m *kept, state State, problem string, need *Need) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.setLocked(m, state, problem, need, nil)
}

func (k *Keeper) setLocked(m *kept, state State, problem string, need *Need, link Link) bool {
	defer k.signal()
	m.need = need
	if m.asked && link == nil {
		m.state, m.problem, m.link = Connecting, "", nil
		return false
	}
	m.asked = false
	m.state, m.problem, m.link = state, problem, link
	return true
}
