package machines

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/thomassbooth/floe/internal/adapter/release"
	"github.com/thomassbooth/floe/internal/adapter/ssh"
)

// Install does what need asks for on host, which the user calls name and has
// agreed to, and connects to the floe there. What happens goes to out, where ssh
// can ask too. alone is for a floe that goes on if the user gives up. An error
// says all that the user needs, and what became of floe there. If need is not what
// is so there by then, NeedOf the error is Anew.
func (c Connector) Install(ctx context.Context, host, name string, need *Need, alone bool, out io.Writer) (*Connection, error) {
	does, why := need.plan(name)
	if does == nothing || why != "" {
		return nil, errors.New(why)
	}
	say := func(format string, args ...any) { fmt.Fprintf(out, format+"\r\n", args...) }
	const changed = "Nothing on %s was changed."
	fail := func(err error, became string) error {
		var said *ssh.Error
		switch {
		case ctx.Err() != nil, errors.As(err, &said) && said.Cause == ssh.Interrupted:
			err = errors.New(need.verbNoun() + " was not finished")
			if became == changed {
				err = &gaveUp{err.Error()}
			}
		case said != nil && said.Said != "":
			// Without a word of what is above, which may be gone by then.
			err = errors.New(said.Said)
		}
		return &installFailed{fmt.Sprintf("%s\n"+became, upper(err.Error()), name), err}
	}
	var link *ssh.Link
	var err error
	if does == restart {
		say("Restarting floe on %s. ssh may have to ask you something.", name)
		if link, err = ssh.Replace(ctx, host, c.Release, need.agreed(), alone, out); err != nil {
			if again := c.again(err, need); again != nil {
				return nil, again
			}
			return nil, fail(err, "The server there may have been stopped. Selecting %s again shows how it is.")
		}
	} else {
		say("Putting floe %s on %s. ctrl+c stops this with nothing changed there.", c.Release, name)
		binary, err := c.binary(ctx, need, out)
		if err != nil {
			return nil, fail(err, changed)
		}
		say("Connecting to %s. ssh may have to ask you something.", name)
		parcel := ssh.Parcel{Binary: binary, Release: c.Release, Replace: does == update, Programs: need.agreed()}
		if does == update {
			parcel.Over = need.far.Floes[0].Release
		}
		sending := &meter{out: out, does: "Sending floe"}
		link, err = ssh.Install(ctx, host, parcel, alone, out, func(sent int) {
			sending.show(int64(sent), int64(len(binary)))
		})
		sending.end()
		if again := c.again(err, need); again != nil {
			return nil, again
		}
		var failed *ssh.InstallError
		switch {
		case err == nil:
		case errors.As(err, &failed) && failed.Placed:
			return nil, fail(err, "floe "+c.Release+" is installed on %s, but it could not be connected to.")
		case errors.As(err, &failed) && failed.Unsure:
			return nil, fail(err, "All of floe "+c.Release+" was sent, but not whether it was put in place on %s. If it was not, what was there is unchanged.")
		default:
			return nil, fail(err, changed)
		}
	}
	client, err := c.greet(ctx, host, link)
	var other *otherFloe
	switch {
	case errors.As(err, &other):
		found := c.need(link.Far())
		if does != restart {
			found.far = c.updated(need.far)
		}
		found.server = other.running
		return nil, &needError{fail(errors.New("floe "+c.Release+" is installed there now, but its server is still "+other.running), "Selecting %s again shows what can be done about it."), found}
	case err != nil:
		return nil, fail(err, "floe "+c.Release+" is installed on %s, but the connection was lost.")
	}
	return client, nil
}

// updated is a machine once this floe is installed there.
func (c Connector) updated(far ssh.Far) ssh.Far {
	far.Floes = []ssh.Floe{{Path: "~/.local/bin/floe", Own: true, Release: c.Release}}
	return far
}

// again returns an error with what is needed now, if err says that it is no longer
// what the user agreed to, or else nil.
func (c Connector) again(err error, agreed *Need) error {
	var said *ssh.Error
	if !errors.As(err, &said) {
		return nil
	}
	var need *Need
	switch said.Cause {
	case ssh.FloeChanged:
		need = c.need(said.Far)
		need.news = "floe there was changed meanwhile, so it was left as it is"
	case ssh.ServerKept:
		need = c.need(agreed.far)
		var failed *ssh.InstallError
		if errors.As(err, &failed) {
			need.far = c.updated(agreed.far)
		}
		need.server, need.programs, need.known = said.Kept.Release, said.Kept.Programs, said.Kept.Known
		need.news = "more programs run there by now, so none was stopped"
		if !need.known {
			need.news = "what runs there cannot be told any more, so nothing was stopped"
		}
	default:
		return nil
	}
	return &needError{errors.New(upper(need.news)), need}
}

// installFailed is told in full by text, with what became of floe there on a
// line of its own.
type installFailed struct {
	text  string
	cause error
}

func (e *installFailed) Error() string { return e.text }
func (e *installFailed) Unwrap() error { return e.cause }

// gaveUp is the user's own doing, and there is nothing else to tell them.
type gaveUp struct{ text string }

func (e *gaveUp) Error() string { return e.text }
func (e *gaveUp) Unwrap() error { return context.Canceled }

// verbNoun is what Install does, as the start of a sentence.
func (n *Need) verbNoun() string {
	switch n.Verb() {
	case "update":
		return "Updating floe"
	case "restart":
		return "Restarting floe"
	}
	return "Installing floe"
}

// upper starts a sentence and ends it.
func upper(s string) string {
	if !strings.HasPrefix(s, "floe") && !strings.HasPrefix(s, "ssh") && s != "" {
		s = strings.ToUpper(s[:1]) + s[1:]
	}
	return strings.TrimSuffix(s, ".") + "."
}

// binary is this very floe if it runs there too, which also makes a build that
// is no release work, or else the one that the release has for that platform.
func (c Connector) binary(ctx context.Context, need *Need, out io.Writer) ([]byte, error) {
	to, err := release.PlatformOf(need.far.System, need.far.Processor)
	if err != nil {
		return nil, err
	}
	if to == need.platform {
		path, err := os.Executable()
		if err != nil {
			return nil, fmt.Errorf("find this floe's own file: %w", err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read this floe's own file: %w", err)
		}
		return raw, nil
	}
	loading := &meter{out: out, does: fmt.Sprintf("Downloading floe %s for %s", c.Release, to)}
	loading.show(0, 0)
	defer loading.end()
	return c.Releases.Binary(ctx, c.Release, to, loading.show)
}

// meter shows on one line how far something is.
type meter struct {
	out  io.Writer
	does string

	mu    sync.Mutex
	last  string
	ended bool
}

func (m *meter) show(done, of int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	how := "..."
	switch {
	case of > 0:
		how = fmt.Sprintf(": %d%%", done*100/of)
	case done > 0:
		how = fmt.Sprintf(": %.1f MB", float64(done)/1e6)
	}
	if how == m.last || m.ended {
		return
	}
	m.last = how
	fmt.Fprintf(m.out, "\r%s%s\x1b[K", m.does, how)
}

func (m *meter) end() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.ended && m.last != "" {
		fmt.Fprint(m.out, "\r\n")
	}
	m.ended = true
}
