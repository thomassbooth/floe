package cli

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

type attached struct {
	host  string
	first domain.Command
}

// remoteApp fails the test if a command turns to the server here.
func remoteApp(t *testing.T) (*App, *[]attached) {
	var got []attached
	local := func() (Server, error) {
		t.Error("turned to the server on this machine")
		return nil, errors.New("not here")
	}
	return New(Options{
		Dial: local, DialOrStart: local,
		KillServer: func() error { t.Error("stopped the server on this machine"); return nil },
		Attach: func(host string, first domain.Command) error {
			got = append(got, attached{host, first})
			return nil
		},
	}), &got
}

func TestRemoteShowsASessionOfAnotherMachine(t *testing.T) {
	for args, want := range map[string]attached{
		"--remote box":               {"box", domain.AttachSession{}},
		"--remote=me@box":            {"me@box", domain.AttachSession{}},
		"--remote box attach":        {"box", domain.AttachSession{}},
		"--remote box attach work":   {"box", domain.AttachSession{Name: "work"}},
		"--remote box attach -t wo":  {"box", domain.AttachSession{Name: "wo"}},
		"--remote box new":           {"box", domain.CreateSession{}},
		"--remote box new -s work":   {"box", domain.CreateSession{Name: "work"}},
		"--remote -oProxyCommand=no": {"-oProxyCommand=no", domain.AttachSession{}}, // for ssh to refuse
	} {
		app, got := remoteApp(t)
		if err := app.Run(strings.Fields(args)); err != nil {
			t.Errorf("%s: %v", args, err)
		}
		if !reflect.DeepEqual(*got, []attached{want}) {
			t.Errorf("%s: attached %+v, want %+v", args, *got, want)
		}
	}
}

func TestRemoteRefusesWhatItCannotDoThere(t *testing.T) {
	for args, says := range map[string]string{
		"--remote":                     "takes the machine",
		"--remote=":                    "takes the machine",
		"--remote box ls":              "ls does not work with --remote",
		"--remote box kill-server":     "run floe kill-server on box itself",
		"--remote box split-right":     "split-right does not work with --remote",
		"--remote box profile":         "profile does not work with --remote",
		"--remote box nonsense":        `unknown command "nonsense"`,
		"--remote box --remote other":  `unknown command "--remote"`,
		"--remote box new -d":          "only -s",
		"--remote box new -c /tmp":     "only -s",
		"--remote box new -d --json":   "only -s",
		"attach --remote box":          "goes before the command",
		"new --remote=box":             "goes before the command",
		"--remote box attach -t a b c": "one session NAME",
	} {
		app, got := remoteApp(t)
		err := app.Run(strings.Fields(args))
		if ExitCode(err) != exitUsage || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want it to say %q", args, err, says)
		}
		if len(*got) != 0 {
			t.Errorf("%s: attached %+v", args, *got)
		}
	}
}
