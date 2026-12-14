package domain

import (
	"reflect"
	"testing"
)

func TestScriptedAimsAtItsWindow(t *testing.T) {
	for _, tc := range []struct {
		cmd, want Command
	}{
		{SplitWindow{Dir: Right}, SplitWindow{ID: 4, Dir: Right}},
		{RenameWindow{Name: "logs"}, RenameWindow{ID: 4, Name: "logs"}},
		{SendKey{Key: Key{Code: 'a'}}, SendKey{Key: Key{Code: 'a'}, Window: 4}},
		// A window named on purpose stays named.
		{CloseWindow{ID: 2}, CloseWindow{ID: 2}},
		// Commands about the whole session are left as they are.
		{Tidy{}, Tidy{}},
		{KillSession{}, KillSession{}},
	} {
		got, err := Scripted{Command: tc.cmd}.Aimed(4)
		if err != nil {
			t.Errorf("%#v: %v", tc.cmd, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%#v aimed = %#v, want %#v", tc.cmd, got, tc.want)
		}
	}
}

func TestScriptedRefusesWhatWouldChangeTheSendersView(t *testing.T) {
	for _, cmd := range []Command{
		SetArea{}, AttachSession{}, CreateSession{}, SwitchSession{},
		Paste{}, SendMouse{}, Scripted{Command: Tidy{}},
	} {
		if _, err := (Scripted{Command: cmd}).Aimed(1); err == nil {
			t.Errorf("%T should be refused", cmd)
		}
	}
}
