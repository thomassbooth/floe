package script

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

func text(s string) []domain.Key {
	var keys []domain.Key
	for _, r := range s {
		keys = append(keys, domain.Key{Code: r, Text: string(r)})
	}
	return keys
}

func TestParseKeys(t *testing.T) {
	enter := domain.Key{Code: domain.KeyEnter}
	ctrlC := domain.Key{Code: 'c', Mod: domain.ModCtrl}
	for _, tc := range []struct {
		args    []string
		literal bool
		want    []domain.Key
	}{
		{args: []string{"ls -la", "enter"}, want: append(text("ls -la"), enter)},
		{args: []string{"Enter"}, want: []domain.Key{enter}},
		{args: []string{"ctrl+c"}, want: []domain.Key{ctrlC}},
		{args: []string{"C-c"}, want: []domain.Key{ctrlC}},
		{args: []string{"esc", "Escape"}, want: []domain.Key{{Code: domain.KeyEscape}, {Code: domain.KeyEscape}}},
		{args: []string{"pageup", "PageDown", "BSpace"}, want: []domain.Key{{Code: domain.KeyPgUp}, {Code: domain.KeyPgDown}, {Code: domain.KeyBackspace}}},
		{args: []string{"alt+x", "M-x"}, want: []domain.Key{{Code: 'x', Text: "x", Mod: domain.ModAlt}, {Code: 'x', Text: "x", Mod: domain.ModAlt}}},
		{args: []string{"shift+tab"}, want: []domain.Key{{Code: domain.KeyTab, Mod: domain.ModShift}}},
		{args: []string{"f12", "space", "up"}, want: []domain.Key{{Code: domain.KeyF12}, {Code: domain.KeySpace}, {Code: domain.KeyUp}}},
		{args: []string{"BTab", "DC", "IC", "PgDn"}, want: []domain.Key{{Code: domain.KeyTab, Mod: domain.ModShift}, {Code: domain.KeyDelete}, {Code: domain.KeyInsert}, {Code: domain.KeyPgDown}}},
		{args: []string{"C-BTab", "S-BTab"}, want: []domain.Key{{Code: domain.KeyTab, Mod: domain.ModCtrl | domain.ModShift}, {Code: domain.KeyTab, Mod: domain.ModShift}}},
		{args: []string{"dc", "enter"}, want: append(text("dc"), enter)}, // the calculator
		{args: []string{"a"}, want: text("a")},
		{args: []string{"+"}, want: text("+")},
		{args: []string{"1+1"}, want: text("1+1")},
		{args: []string{"ctrl++"}, want: []domain.Key{{Code: '+', Mod: domain.ModCtrl}}},
		{args: []string{"two\nlines\t"}, want: slices.Concat(text("two"), []domain.Key{enter}, text("lines"), []domain.Key{{Code: domain.KeyTab}})},
		{args: []string{"enter", "ctrl+c"}, literal: true, want: text("enterctrl+c")},
	} {
		got, err := ParseKeys(tc.args, tc.literal)
		if err != nil {
			t.Errorf("%q: %v", tc.args, err)
			continue
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q = %v, want %v", tc.args, got, tc.want)
		}
	}
}

func TestParseKeysRefusesMistakesBeforeSendingAny(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "give the keys"},
		{[]string{"hello", "ctrl+nope"}, `"ctrl+nope" is not a key`},
		{[]string{"C-what"}, `"C-what" is not a key`},
		{[]string{"C-M-what"}, `"C-M-what" is not a key`},
		{[]string{"shift+1"}, `"shift+1" is not a key`},
		{[]string{"bell\a"}, "control character"},
	} {
		keys, err := ParseKeys(tc.args, false)
		if err == nil || !strings.Contains(err.Error(), tc.want) || keys != nil {
			t.Errorf("%q: got %v, %v; want error %q and no keys", tc.args, keys, err, tc.want)
		}
	}
}
