package machines

import (
	"context"
	"slices"
	"strings"

	"github.com/thomassbooth/floe/internal/adapter/ssh"
)

// Suggestion is a machine that is not saved yet.
type Suggestion struct {
	Address string
	// Announced is set if it is from the local network, and not from the user's
	// configuration of ssh.
	Announced bool
}

// finders are where suggestions come from.
type finders struct {
	configured func() []ssh.Host
	announced  func(ctx context.Context, found func(ssh.Host))
	// own are the names of this machine.
	own func(context.Context) []string
}

func sshFinders() finders {
	return finders{
		configured: func() []ssh.Host {
			file, err := ssh.ConfigFile()
			if err != nil {
				return nil
			}
			return ssh.Hosts(file)
		},
		announced: ssh.Announced,
		own:       ssh.OwnNames,
	}
}

// Suggest sends machines that could be added, each once, as it finds them. It
// closes the channel when ctx is done or there are no more to come.
func (k *Keeper) Suggest(ctx context.Context) <-chan Suggestion {
	out := make(chan Suggestion)
	ctx, stop := context.WithCancel(ctx)
	unhook := context.AfterFunc(k.ctx, stop)
	k.wg.Go(func() {
		defer close(out)
		defer stop()
		defer unhook()
		saved, _ := k.List()
		k.finders.suggest(ctx, saved, func(s Suggestion) {
			select {
			case out <- s:
			case <-ctx.Done():
			}
		})
	})
	return out
}

func (f finders) suggest(ctx context.Context, saved []Machine, send func(Suggestion)) {
	taken := map[ssh.Host]bool{}
	for _, name := range f.own(ctx) {
		taken[place(name, "")] = true
	}
	for _, m := range saved {
		taken[placeOf(m.Address)] = true
	}
	configured := f.configured()
	// What the user saved by the name in the configuration is the host too.
	free := slices.DeleteFunc(slices.Clone(configured), func(h ssh.Host) bool {
		return taken[place(h.Alias, "")] || h.Name != "" && taken[place(h.Name, h.Port)]
	})
	for _, h := range free {
		send(Suggestion{Address: h.Address()})
	}
	for _, h := range configured {
		taken[place(h.Alias, "")] = true
		if h.Name != "" {
			taken[place(h.Name, h.Port)] = true
		}
	}
	f.announced(ctx, func(h ssh.Host) {
		if at := place(h.Name, h.Port); !taken[at] {
			taken[at] = true
			send(Suggestion{Address: h.Address(), Announced: true})
		}
	})
}

// place is a host in the one form in which hosts are compared. The local network
// knows a machine called den as den.local.
func place(name, port string) ssh.Host {
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	if port == "22" {
		port = ""
	}
	return ssh.Host{Name: strings.TrimSuffix(name, ".local"), Port: port}
}

func placeOf(address string) ssh.Host {
	_, host, port := ssh.Split(address)
	return place(host, port)
}
