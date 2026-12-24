package machines

import (
	"context"
	"slices"
	"testing"

	"github.com/thomassbooth/floe/internal/adapter/ssh"
)

func TestSuggestionsLeaveOutWhatIsThere(t *testing.T) {
	f := finders{
		own: func(context.Context) []string { return []string{"localhost", "127.0.0.1", "My-Mac.local"} },
		configured: func() []ssh.Host {
			return []ssh.Host{
				{Alias: "den", Name: "den-mac.local"},
				{Alias: "one", Name: "127.0.0.1", Port: "2201"}, {Alias: "two", Name: "127.0.0.1", Port: "2202"},
				{Alias: "self", Name: "localhost"},
				{Alias: "saved"}, {Alias: "far", Name: "10.0.0.9"},
				{Alias: "kept", Name: "kept-mac.local"},
			}
		},
		announced: func(_ context.Context, found func(ssh.Host)) {
			for _, h := range []ssh.Host{
				{Name: "my-mac.local"}, {Name: "Den-Mac.local"}, {Name: "kept-mac.local"}, {Name: "attic.local"},
				{Name: "Attic.local"}, {Name: "attic.local", Port: "2222"}, {Name: "shed.local"},
			} {
				found(h)
			}
		},
	}
	var saved []Machine
	for _, address := range []string{"me@saved", "ssh://root@10.0.0.9:22/", "me@shed", "kept"} {
		saved = append(saved, Machine{Entry: Entry{Address: address}})
	}
	var got []Suggestion
	f.suggest(t.Context(), saved, func(s Suggestion) { got = append(got, s) })
	want := []Suggestion{
		{Address: "den"}, {Address: "one"}, {Address: "two"},
		{Address: "attic.local", Announced: true}, {Address: "ssh://attic.local:2222", Announced: true},
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestSuggestEndsWithItsContextAndTheKeeper(t *testing.T) {
	for _, end := range []string{"context", "keeper"} {
		l := newLab(t)
		l.finders = finders{
			own:        func(context.Context) []string { return nil },
			configured: func() []ssh.Host { return []ssh.Host{{Alias: "den"}, {Alias: "unread"}} },
			announced:  func(ctx context.Context, _ func(ssh.Host)) { <-ctx.Done() },
		}
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		out := l.Suggest(ctx)
		if s := <-out; s.Address != "den" {
			t.Errorf("%s: %+v", end, s)
		}
		if end == "context" {
			stop()
		} else {
			l.stop()
		}
		for range out { // until it is closed
		}
	}
}
