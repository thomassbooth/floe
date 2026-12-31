// Package machines keeps the connections to floes on other machines: those the
// user has saved, made again when they are lost, and the one of floe --remote.
package machines

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/thomassbooth/floe/internal/adapter/release"
	"github.com/thomassbooth/floe/internal/adapter/remote"
	"github.com/thomassbooth/floe/internal/adapter/ssh"
	"github.com/thomassbooth/floe/internal/domain"
)

// Connector connects to floes on other machines. Only Install changes anything
// there.
type Connector struct {
	// Build is this floe's, which a server has to match.
	Build func() (string, error)
	// Release is this floe's version.
	Release string
	// Releases is where the floe for another platform comes from.
	Releases release.Source
}

// Connection is a client of the server on another machine.
type Connection struct {
	*remote.Client
	link *ssh.Link
}

// Connect has ssh ask on the terminal, for floe --remote, with its messages on
// stderr. An error says all that the user needs.
func (c Connector) Connect(ctx context.Context, host string, stderr io.Writer) (*Connection, error) {
	return c.connect(ctx, host, false, func() (*ssh.Link, error) { return ssh.Dial(ctx, host, stderr) })
}

// connect may dial twice without the user noticing if quiet is set, to find out
// more about a server of another build.
func (c Connector) connect(ctx context.Context, host string, quiet bool, dial func() (*ssh.Link, error)) (*Connection, error) {
	link, err := dial()
	var failed *ssh.Error
	if errors.As(err, &failed) && (failed.Cause == ssh.NoFloe || failed.Cause == ssh.OldFloe) {
		return nil, &needError{err, c.need(failed.Far)}
	}
	if err != nil {
		return nil, err
	}
	if link.Release() != c.Release {
		// The server will refuse this floe, which can ask it only one thing.
		other := &otherFloe{host: host, here: c.Release, installed: link.Release()}
		need := c.need(link.Far())
		if err := survey(ctx, link, need); err != nil {
			return nil, fmt.Errorf("connect to floe on %s: %w", host, err)
		}
		if other.running = need.server; other.running != c.Release {
			return nil, &needError{other, need}
		}
		if link, err = dial(); err != nil {
			return nil, err
		}
	}
	client, err := c.greet(ctx, host, link)
	var other *otherFloe
	if !errors.As(err, &other) {
		return client, err
	}
	need := c.need(link.Far())
	need.server = other.running
	if quiet && release.Newer(c.Release, other.running) {
		if link, err := dial(); err == nil {
			_ = survey(ctx, link, need)
		}
	}
	return nil, &needError{other, need}
}

// survey asks a server what it is and runs, which ends the connection.
func survey(ctx context.Context, link *ssh.Link, need *Need) error {
	stop := context.AfterFunc(ctx, link.Drop)
	defer stop()
	found, err := remote.Survey(link)
	if err != nil {
		return err
	}
	need.server, need.known = found.Release, found.Known
	need.programs = Programs(found.Running)
	return nil
}

// Programs counts those that would stop, in what a server says would end with it.
func Programs(running []string) int {
	n := 0
	for _, r := range running {
		if !strings.HasSuffix(r, shownSomewhere) {
			n++
		}
	}
	return n
}

// shownSomewhere ends what a server says of a session that is open in a
// terminal, among the programs it runs.
const shownSomewhere = "  open in a terminal"

func (c Connector) greet(ctx context.Context, host string, link *ssh.Link) (*Connection, error) {
	build, err := c.Build()
	if err != nil {
		link.Drop()
		return nil, err
	}
	hungUp := context.AfterFunc(ctx, link.Drop)
	client, err := remote.Dial(link, build)
	if !hungUp() {
		link.Drop()
		return nil, fmt.Errorf("connecting to %s: %w", host, ctx.Err())
	}
	var other *remote.OtherBuildError
	if errors.As(err, &other) {
		return nil, &otherFloe{host: host, here: c.Release, installed: link.Release(), running: other.Release}
	}
	if err != nil {
		return nil, fmt.Errorf("connect to floe on %s: %w", host, err)
	}
	client.KeepAlive()
	return &Connection{Client: client, link: link}, nil
}

// Close sends what is queued and ends the connection, or drops it if the
// machine does not answer.
func (c *Connection) Close() {
	if !c.Connected() {
		c.Drop()
	}
	c.Client.Close()
	_ = c.link.Close()
}

// Drop ends the connection as if it had been lost.
func (c *Connection) Drop() {
	c.link.Drop()
	<-c.Done()
}

// Why is the last thing ssh said about a connection that is gone, or "".
func (c *Connection) Why() string {
	_ = c.link.Close()
	return c.link.Why()
}

// otherFloe is a server that is another build than this floe. installed is the
// version of floe there, and running that of its server.
type otherFloe struct{ host, here, installed, running string }

func (e *otherFloe) Error() string {
	switch {
	case e.installed != e.here:
		return fmt.Sprintf(`floe on %[1]s is %[2]s, but this is floe %[3]s.
Both have to be the same: upgrade the older one, on %[1]s or here. Nothing on %[1]s was changed`, e.host, e.installed, e.here)
	case e.running != e.installed:
		return fmt.Sprintf(`the floe server running on %[1]s is still %[2]s, though floe there is %[3]s by now.
Run "floe" on %[1]s itself to replace it: windows and layouts are kept, but the programs in them stop`, e.host, e.running, e.installed)
	}
	return fmt.Sprintf(`floe on %[1]s is a different build of floe %[2]s.
Both have to be the same: install the same one on %[1]s and here. If they are, the server on %[1]s is an older one: running "floe" there says how to replace it`, e.host, e.installed)
}

// brief is Error for a list, where the machine is named already.
func (e *otherFloe) brief() string {
	switch {
	case e.installed != e.here:
		return fmt.Sprintf("floe there is %s, here %s: upgrade the older one", e.installed, e.here)
	case e.running != e.installed:
		return fmt.Sprintf("its server is still %s, floe there %s: run floe there to replace it", e.running, e.installed)
	}
	return fmt.Sprintf("a different build of floe %s: install the same one on both", e.installed)
}

// State is how a saved machine is doing.
type State int

const (
	Connecting State = iota
	Connected
	// Disconnected was connected, and is being connected again.
	Disconnected
	// Unreachable could not be connected to, which is tried again.
	Unreachable
	// NeedsLogin waits for the user to answer ssh.
	NeedsLogin
	// NoFloe and OtherFloe wait for the user to change something there.
	NoFloe
	OtherFloe
)

// retried reports whether trying again without the user can help.
func (s State) retried() bool { return s == Disconnected || s == Unreachable }

// judge turns why a connection failed into a state and a line about it.
func judge(err error) (State, string) {
	if need := NeedOf(err); need.Anew() {
		if len(need.far.Floes) == 0 {
			return NoFloe, need.news
		}
		return OtherFloe, need.news
	}
	var other *otherFloe
	if errors.As(err, &other) {
		return OtherFloe, other.brief()
	}
	if errors.Is(err, context.Canceled) {
		return NeedsLogin, "the login was not finished"
	}
	var failed *ssh.Error
	if !errors.As(err, &failed) {
		if errors.Is(err, context.DeadlineExceeded) {
			return Unreachable, fmt.Sprintf("no answer within %v", dialLimit)
		}
		return Unreachable, err.Error()
	}
	switch failed.Cause {
	case ssh.NeedsLogin:
		return NeedsLogin, failed.Said
	case ssh.Interrupted:
		return NeedsLogin, "the login was not finished"
	case ssh.NoFloe:
		return NoFloe, "floe is not installed there, or not on the PATH"
	case ssh.OldFloe:
		return OtherFloe, "floe there is too old to be reached from here"
	}
	if failed.Said == "" {
		return Unreachable, "ssh could not connect and did not say why"
	}
	return Unreachable, failed.Said
}

var _ Link = (*Connection)(nil)

// Link is what a Keeper needs of a Connection.
type Link interface {
	Connected() bool
	Done() <-chan struct{}
	Machine() domain.MachineID
	Close()
	Drop()
	Why() string
}
