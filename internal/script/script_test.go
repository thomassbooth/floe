package script

import (
	"reflect"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func TestParse(t *testing.T) {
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
		{[]string{"resize-right"}, domain.ResizeWindow{Dir: domain.Right, Amount: 2}},
		{[]string{"resize-right", "10"}, domain.ResizeWindow{Dir: domain.Right, Amount: 10}},
		{[]string{"move-down"}, domain.MoveWindow{Dir: domain.Down, Amount: 1}},
		{[]string{"move-left", "6"}, domain.MoveWindow{Dir: domain.Left, Amount: 6}},
	} {
		got, err := Parse(tc.args)
		if err != nil {
			t.Errorf("%v: %v", tc.args, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%v = %#v, want %#v", tc.args, got, tc.want)
		}
	}
}

func TestParseExplainsMistakes(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "no message given"},
		{[]string{"bogus"}, `unknown message "bogus"`},
		{[]string{"detach"}, "detach only works from the keyboard"},
		{[]string{"theme"}, "theme only works from the keyboard"},
		{[]string{"new-session"}, "new-session only works from the keyboard"},
		{[]string{"next-agent"}, "next-agent only works from the keyboard"},
		{[]string{"agents"}, "agents only works from the keyboard"},
		{[]string{"rename-window"}, "rename-window: needs a name"},
		{[]string{"rename-window", " "}, "rename-window: needs a name"},
		{[]string{"close", "now"}, "close: takes no arguments"},
		{[]string{"resize-left", "-3"}, `resize-left: "-3" is not a number of cells`},
		{[]string{"resize-left", "2", "3"}, "resize-left: takes at most one number of cells"},
	} {
		_, err := Parse(tc.args)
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
