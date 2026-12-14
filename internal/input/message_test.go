package input

import (
	"reflect"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestParseMessage(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want domain.Command
	}{
		{[]string{"split-right"}, domain.SplitWindow{Dir: domain.Right}},
		{[]string{"focus-up"}, domain.FocusDirection{Dir: domain.Up}},
		{[]string{"close"}, domain.CloseWindow{}},
		{[]string{"kill-session"}, domain.KillSession{}},
		{[]string{"rename-window", "build", "logs"}, domain.RenameWindow{Name: "build logs"}},
		{[]string{"rename-session", "work"}, domain.RenameSession{Name: "work"}},
		{[]string{"resize-right"}, domain.ResizeWindow{Dir: domain.Right, Amount: resizeStep}},
		{[]string{"resize-right", "10"}, domain.ResizeWindow{Dir: domain.Right, Amount: 10}},
		{[]string{"move-down"}, domain.MoveWindow{Dir: domain.Down, Amount: 1}},
		{[]string{"move-left", "6"}, domain.MoveWindow{Dir: domain.Left, Amount: 6}},
	} {
		got, err := ParseMessage(tc.args)
		if err != nil {
			t.Errorf("%v: %v", tc.args, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%v = %#v, want %#v", tc.args, got, tc.want)
		}
	}
}

func TestParseMessageExplainsMistakes(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "no message given"},
		{[]string{"bogus"}, `unknown message "bogus"`},
		{[]string{"detach"}, "detach only works from the keyboard"},
		{[]string{"theme"}, "theme only works from the keyboard"},
		{[]string{"new-session"}, "new-session only works from the keyboard"},
		{[]string{"rename-window"}, "rename-window: needs a name"},
		{[]string{"rename-window", " "}, "rename-window: needs a name"},
		{[]string{"close", "now"}, "close: takes no arguments"},
		{[]string{"resize-left", "-3"}, `resize-left: "-3" is not a number of cells`},
		{[]string{"resize-left", "2", "3"}, "resize-left: takes at most one number of cells"},
	} {
		_, err := ParseMessage(tc.args)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%v: got %v, want %q", tc.args, err, tc.want)
		}
	}
}

func TestEveryMessageHasHelpAndAUniqueName(t *testing.T) {
	seen := map[string]bool{}
	for _, m := range Messages() {
		if m.Help == "" {
			t.Errorf("%s has no help", m.Name)
		}
		if seen[m.Name] {
			t.Errorf("%s is listed twice", m.Name)
		}
		seen[m.Name] = true
	}
}

// TestEveryMessageCanBeSentFromAScript keeps the list of messages and what
// the server accepts from a script in step: a message here that the server
// refused would only fail once someone ran it.
func TestEveryMessageCanBeSentFromAScript(t *testing.T) {
	for _, m := range Messages() {
		args := []string{}
		if m.Args == "NAME" {
			args = []string{"x"}
		}
		cmd, err := ParseMessage(append([]string{m.Name}, args...))
		if err != nil {
			t.Errorf("%s: %v", m.Name, err)
			continue
		}
		if _, err := (domain.Scripted{Command: cmd}).Aimed(1); err != nil {
			t.Errorf("%s: %v", m.Name, err)
		}
	}
}
