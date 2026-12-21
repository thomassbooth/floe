package terminal

import (
	"testing"

	"github.com/thomassbooth/floe/internal/domain"
)

// "✳" is E2 9C B3 in UTF-8, and 0x9C alone is the 8-bit string terminator.
func TestHostKeepsTitlesWithCharactersBeyondASCII(t *testing.T) {
	h := newTestHost(t)
	h.Spawn(1, domain.Size{W: 60, H: 10}, "", 0, domain.Program{})
	h.Paste(1, `printf '\033]2;\342\234\263 Claude Code\007'`+"\r")
	waitNotice(t, h, domain.PaneNotice{Pane: 1, Kind: domain.NoticeTitle, Text: "✳ Claude Code"})
}

func TestCleanTitleDropsWhatCouldGarbleAScreen(t *testing.T) {
	for in, want := range map[string]string{
		"plain":            "plain",
		"✳ Claude Code":    "✳ Claude Code",
		"bad\xffbyte":      "badbyte",
		"esc\x1b[31m red":  "esc[31m red",
		"c1\u009bcontrol!": "c1control!",
	} {
		if got := cleanTitle(in); got != want {
			t.Errorf("cleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
}
