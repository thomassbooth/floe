package ui

import (
	"github.com/thomassbooth/floe/internal/domain"
	"github.com/thomassbooth/floe/internal/theme"
)

// The marks of a window's sandbox. Each stands where nothing that a window says comes:
// before its number on the frame, and at the end of its line in the sidebar.
const (
	sandboxedMark = "▣"
	guestMark     = "▢"
	bareMark      = "!"
)

// sandboxLook is the mark for what a window has to do with a sandbox, and the words for it
// where there is room for them.
func sandboxLook(mark domain.SandboxMark, t theme.Theme) (look agentLook, words string, ok bool) {
	switch mark {
	case domain.MarkSandboxed:
		return agentLook{marker: sandboxedMark, color: t.Success}, "sandbox", true
	case domain.MarkGuest:
		return agentLook{marker: guestMark, color: t.BarDim}, "sandbox by hand", true
	case domain.MarkBare:
		return agentLook{marker: bareMark, color: t.Warn, bold: true}, "no sandbox", true
	}
	return agentLook{}, "", false
}
