package screen

import (
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/northgain/cli/internal/ng"
)

const locks = tea.ModCapsLock | tea.ModNumLock | tea.ModScrollLock

// leavesSession is true for ng.LeaveKey, and for ctrl-5, which terminals have always sent as the same key and every keyboard has.
func leavesSession(press tea.KeyPressMsg) bool {
	if press.Mod&^(locks|tea.ModShift) != tea.ModCtrl {
		return false
	}
	typed := typedWith(press)
	return typed == ']' || typed == '}' || typed == '5'
}

// typedWith is the character of a key held with ctrl or alt: with shift what shift makes of it, and on a keyboard of another script the Latin one.
func typedWith(press tea.KeyPressMsg) rune {
	typed := press.Code
	if press.BaseCode != 0 && unicode.IsLetter(typed) && !unicode.Is(unicode.Latin, typed) {
		typed = press.BaseCode
	} else if press.Mod.Contains(tea.ModShift) && press.ShiftedCode != 0 && (press.BaseCode == 0 || unicode.IsDigit(press.BaseCode)) {
		// Bubble Tea writes a BaseCode over the ShiftedCode too. Only a digit is then still right, as on a French keyboard.
		return press.ShiftedCode
	}
	if press.Mod.Contains(tea.ModShift) {
		return unicode.ToUpper(typed)
	}
	return typed
}

// ownBytes is what the screen sends for a key the emulator would send wrongly, or not at all.
func ownBytes(press tea.KeyPressMsg) (string, bool) {
	mod := press.Mod &^ locks
	switch {
	case press.Code == tea.KeyEnter && mod == tea.ModShift:
		// The emulator sends a plain Enter, which submits. A harness reads Escape then Enter as a new line.
		return "\x1b\r", true
	case press.Text == "" && !emulatorKnows(press.Code):
		return "", true
	case press.Code > unicode.MaxRune || press.Code == tea.KeySpace || !unicode.IsGraphic(press.Code):
		return "", false
	}
	typed := typedWith(press)
	switch mod &^ tea.ModShift {
	case tea.ModCtrl:
		// With alt it is another key to tmux, which passes that on.
		if unicode.ToLower(typed) == 'b' {
			return ng.ToHarnessCtrlB, true
		}
		return controlOf(typed, mod.Contains(tea.ModShift)), true
	case tea.ModCtrl | tea.ModAlt:
		control := controlOf(typed, mod.Contains(tea.ModShift))
		if control == "" {
			return "", true
		}
		return "\x1b" + control, true
	case tea.ModAlt:
		return "\x1b" + string(typed), true
	}
	return "", false
}

// emulatorKnows is false for a key the emulator would send as a character no one typed.
func emulatorKnows(code rune) bool {
	switch code {
	case tea.KeyBegin, tea.KeyFind, tea.KeySelect, tea.KeyKpSep, tea.KeyKpBegin:
		return false
	}
	return code <= tea.KeyF12
}

// controlOf is the control character terminals have always sent for ctrl and a key, or nothing.
func controlOf(typed rune, shift bool) string {
	if shift {
		// A terminal may not say what shift makes of a key, so these are as on a US keyboard.
		switch typed {
		case '-':
			typed = '_'
		case '/':
			typed = '?'
		}
	}
	if letter := unicode.ToLower(typed); letter >= 'a' && letter <= 'z' {
		return string(letter - 'a' + 1)
	}
	switch typed {
	case '@', '`', '2':
		return "\x00"
	case '[', '{', '3':
		return "\x1b"
	case '\\', '|', '4':
		return "\x1c"
	// None for ctrl-] or ctrl-5, which is the same one: it is the screen's, and Docker's to detach.
	case '^', '~', '6':
		return "\x1e"
	case '_', '-', '/', '7':
		return "\x1f"
	case '?', '8':
		return "\x7f"
	}
	return ""
}

// plainer is a key without the modifiers the emulator would send nothing for.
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

// offKeypad is the ordinary key for one on the keypad that the emulator does not know, or knows only without modifiers.
func offKeypad(code rune) rune {
	switch code {
	case tea.KeyKpEnter:
		return tea.KeyEnter
	case tea.KeyKpDivide:
		return '/'
	case tea.KeyKpUp:
		return tea.KeyUp
	case tea.KeyKpDown:
		return tea.KeyDown
	case tea.KeyKpLeft:
		return tea.KeyLeft
	case tea.KeyKpRight:
		return tea.KeyRight
	case tea.KeyKpPgUp:
		return tea.KeyPgUp
	case tea.KeyKpPgDown:
		return tea.KeyPgDown
	case tea.KeyKpHome:
		return tea.KeyHome
	case tea.KeyKpEnd:
		return tea.KeyEnd
	case tea.KeyKpInsert:
		return tea.KeyInsert
	case tea.KeyKpDelete:
		return tea.KeyDelete
	}
	return code
}

// pastesPicture is ctrl-v, which a harness takes as a paste of the clipboard's picture, though in its container there is no clipboard to read.
func pastesPicture(press tea.KeyPressMsg) bool {
	return press.Mod&^locks == tea.ModCtrl && unicode.ToLower(typedWith(press)) == 'v'
}
