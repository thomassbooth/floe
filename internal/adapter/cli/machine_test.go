package cli

import (
	"errors"
	"strings"
	"testing"
)

type fakeMachines struct {
	list []Machine
	did  []string
}

func (f *fakeMachines) List() ([]Machine, error) { return f.list, nil }

func (f *fakeMachines) Add(address, name string) (Machine, error) {
	f.did = append(f.did, "add "+address+" as "+name)
	return Machine{Name: name}, nil
}

func (f *fakeMachines) Rename(id, name string) error {
	f.did = append(f.did, "rename "+id+" to "+name)
	return nil
}

func (f *fakeMachines) Remove(id string) error {
	f.did = append(f.did, "remove "+id)
	return nil
}

func TestMachineCommandsChangeOnlyTheList(t *testing.T) {
	for args, want := range map[string]string{
		"add me@box":            "add me@box as ",
		"add me@box --name den": "add me@box as den",
		"add --name den me@box": "add me@box as den",
		"rename Workbox den":    "rename 1 to den",
		"remove workbox":        "remove 1",
		"list":                  "",
		"list --json":           "",
	} {
		app, _ := remoteApp(t)
		f := &fakeMachines{list: []Machine{{ID: "1", Name: "workbox", Address: "me@workbox"}}}
		app.opts.Machines = func() (Machines, error) { return f, nil }
		if err := app.Run(append([]string{"machine"}, strings.Fields(args)...)); err != nil {
			t.Errorf("%s: %v", args, err)
		}
		if got := strings.Join(f.did, ", "); got != want {
			t.Errorf("%s: %q, want %q", args, got, want)
		}
	}
}

func TestMachineCommandsRefuseWhatTheyCannotDo(t *testing.T) {
	for args, says := range map[string]string{
		"add":               "ADDRESS",
		"add a b":           "ADDRESS",
		"rename workbox":    "NEW",
		"rename nope other": "no machine called nope",
		"remove nope":       "no machine called nope",
		"list extra":        "no arguments",
		"connect workbox":   "unknown machine command",
	} {
		app, _ := remoteApp(t)
		f := &fakeMachines{list: []Machine{{ID: "1", Name: "workbox"}}}
		app.opts.Machines = func() (Machines, error) { return f, nil }
		err := app.Run(append([]string{"machine"}, strings.Fields(args)...))
		if err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v, want it to say %q", args, err, says)
		}
		if len(f.did) != 0 {
			t.Errorf("%s: did %v", args, f.did)
		}
	}
	app, _ := remoteApp(t)
	broken := errors.New("machines.json is broken")
	app.opts.Machines = func() (Machines, error) { return nil, broken }
	if err := app.Run([]string{"machine", "list"}); !errors.Is(err, broken) {
		t.Errorf("err = %v", err)
	}
}
