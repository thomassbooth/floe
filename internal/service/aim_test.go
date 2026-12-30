package service

import (
	"reflect"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/script"
)

func TestAimPointsAScriptAtItsWindow(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		cmd, want domain.Command
	}{
		{domain.SplitWindow{Dir: domain.Right}, domain.SplitWindow{ID: 4, Dir: domain.Right}},
		{domain.RenameWindow{Name: "logs"}, domain.RenameWindow{ID: 4, Name: "logs"}},
		{domain.SendKey{Key: domain.Key{Code: 'a'}}, domain.SendKey{Key: domain.Key{Code: 'a'}, Window: 4}},
		// A window named on purpose stays named.
		{domain.CloseWindow{ID: 2}, domain.CloseWindow{ID: 2}},
		// Commands about the whole session are left as they are.
		{domain.Tidy{}, domain.Tidy{}},
		{domain.KillSession{}, domain.KillSession{}},
	} {
		got, err := aim(tc.cmd, 4)
		if err != nil {
			t.Errorf("%#v: %v", tc.cmd, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%#v aimed = %#v, want %#v", tc.cmd, got, tc.want)
		}
	}
}

func TestAimRefusesWhatWouldChangeWhatSomeoneSees(t *testing.T) {
	t.Parallel()
	for _, cmd := range []domain.Command{
		domain.SetArea{}, domain.AttachSession{}, domain.CreateSession{}, domain.SwitchSession{}, domain.CycleSession{},
		domain.Paste{}, domain.SendMouse{}, domain.Scripted{Command: domain.Tidy{}},
		domain.FocusAgent{}, domain.ShowWindow{Session: 1, Window: 1},
	} {
		if _, err := aim(cmd, 1); err == nil {
			t.Errorf("%T should be refused", cmd)
		}
	}
}

// TestEveryMessageCanBeSentFromAScript keeps the messages floe msg offers and
// what the service accepts from a script in step: a message the service
// refused would only fail once someone ran it.
func TestEveryMessageCanBeSentFromAScript(t *testing.T) {
	t.Parallel()
	for _, m := range script.Messages() {
		args := []string{}
		if m.Args == "NAME" {
			args = []string{"x"}
		}
		cmd, err := script.Parse(append([]string{m.Name}, args...))
		if err != nil {
			t.Errorf("%s: %v", m.Name, err)
			continue
		}
		if _, err := aim(cmd, 1); err != nil {
			t.Errorf("%s: %v", m.Name, err)
		}
	}
}
