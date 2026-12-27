package screen

import (
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/ng"
)

const (
	leaveKey = "ctrl+]"
	// leaveKeyName is leaveKey as the screen writes it.
	leaveKeyName = "ctrl-]"
)

const locks = tea.ModCapsLock | tea.ModNumLock | tea.ModScrollLock

// ownBytes is what the screen sends for a key the emulator would send wrongly, or not at all.
func ownBytes(press tea.KeyPressMsg) (string, bool) {
	mod := press.Mod &^ locks
	switch {
	case press.Code == tea.KeyEnter && mod == tea.ModShift:
		// The emulator sends a plain Enter, which submits. A harness reads Escape then Enter as a new line.
		return "\x1b\r", true
	case press.Code == 'b' && mod == tea.ModCtrl:
		return ng.ToHarnessCtrlB, true
	case press.Code > unicode.MaxRune || !unicode.IsGraphic(press.Code) || press.Code == tea.KeySpace:
		return "", false
	}
	typed := press.Code
	if mod.Contains(tea.ModShift) {
		typed = unicode.ToUpper(typed)
		if press.ShiftedCode != 0 {
			typed = press.ShiftedCode
		}
	}
	switch mod &^ tea.ModShift {
	case tea.ModCtrl:
		return controlOf(typed, mod.Contains(tea.ModShift))
	case tea.ModAlt:
		return "\x1b" + string(typed), mod.Contains(tea.ModShift)
	}
	return "", false
}

// controlOf is the control character terminals have always sent for ctrl and a digit or a sign. A letter's is left to the emulator, and ctrl-5 is ctrl-], which is the screen's.
func controlOf(typed rune, shift bool) (string, bool) {
	if shift {
		// A terminal may not say what shift makes of a key, so these are as on a US keyboard.
		switch typed {
		case '-':
			typed = '_'
		case '/':
			typed = '?'
		}
	}
	switch typed {
	case '@', '`', '2':
		return "\x00", true
	case '3':
		return "\x1b", true
	case '4', '|':
		return "\x1c", true
	case '6', '^', '~':
		return "\x1e", true
	case '7', '/', '_', '-':
		return "\x1f", true
	case '8', '?':
		return "\x7f", true
	}
	return "", false
}

// plainer is a key without the modifiers that make the emulator send nothing for it, and that change nothing in a terminal.
func plainer(press tea.KeyPressMsg) tea.KeyPressMsg {
	press.Mod &^= locks
	switch press.Code {
	case tea.KeyBackspace, tea.KeySpace:
		press.Mod &^= tea.ModShift
	case tea.KeyEscape:
		press.Mod &^= tea.ModShift | tea.ModCtrl
	case tea.KeyTab:
		press.Mod &^= tea.ModCtrl
	}
	return press
}
