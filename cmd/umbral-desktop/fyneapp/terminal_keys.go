package fyneapp

import (
	"strings"

	"fyne.io/fyne/v2"
)

// KeyAction describes a local terminal UI action triggered by a chord rather than PTY input.
type KeyAction uint8

const (
	// KeyActionNone indicates the key produces encoded terminal bytes (or nothing).
	KeyActionNone KeyAction = iota
	// KeyActionCopy copies terminal text to the clipboard (Ctrl+Shift+C).
	KeyActionCopy
	// KeyActionPaste pastes clipboard text into the PTY (Ctrl+Shift+V).
	KeyActionPaste
	// KeyActionTakeOver toggles human take-over of an agent-owned terminal (Ctrl+], REQ-FTU-002).
	KeyActionTakeOver
)

var specialKeySequences = map[fyne.KeyName]string{
	fyne.KeyReturn:    "\r",
	fyne.KeyEnter:     "\r",
	fyne.KeyBackspace: "\x7f",
	fyne.KeyTab:       "\t",
	fyne.KeyEscape:    "\x1b",
	fyne.KeyUp:        "\x1b[A",
	fyne.KeyDown:      "\x1b[B",
	fyne.KeyRight:     "\x1b[C",
	fyne.KeyLeft:      "\x1b[D",
	fyne.KeyHome:      "\x1b[H",
	fyne.KeyEnd:       "\x1b[F",
	fyne.KeyDelete:    "\x1b[3~",
	fyne.KeyPageUp:    "\x1b[5~",
	fyne.KeyPageDown:  "\x1b[6~",
	fyne.KeyInsert:    "\x1b[2~",
	fyne.KeyF1:        "\x1bOP",
	fyne.KeyF2:        "\x1bOQ",
	fyne.KeyF3:        "\x1bOR",
	fyne.KeyF4:        "\x1bOS",
	fyne.KeyF5:        "\x1b[15~",
	fyne.KeyF6:        "\x1b[17~",
	fyne.KeyF7:        "\x1b[18~",
	fyne.KeyF8:        "\x1b[19~",
	fyne.KeyF9:        "\x1b[20~",
	fyne.KeyF10:       "\x1b[21~",
	fyne.KeyF11:       "\x1b[23~",
	fyne.KeyF12:       "\x1b[24~",
}

// EncodeKey translates a Fyne key name and modifier bitmask into VT input bytes or a local
// terminal UI action (copy, paste, or Ctrl+] take-over per REQ-FTU-002).
func EncodeKey(name fyne.KeyName, mods fyne.KeyModifier) (string, KeyAction) {
	if mods&fyne.KeyModifierSuper != 0 {
		return "", KeyActionNone
	}

	ctrl := mods&fyne.KeyModifierControl != 0
	alt := mods&fyne.KeyModifierAlt != 0
	shift := mods&fyne.KeyModifierShift != 0

	if ctrl && shift && !alt {
		switch name {
		case fyne.KeyC:
			return "", KeyActionCopy
		case fyne.KeyV:
			return "", KeyActionPaste
		}
	}

	if ctrl && !alt {
		return encodeCtrlKey(name)
	}

	if seq, ok := specialKeySequences[name]; ok {
		return seq, KeyActionNone
	}

	if alt && !ctrl {
		if ch, ok := printableKeyChar(name, shift); ok {
			return "\x1b" + ch, KeyActionNone
		}
	}

	return "", KeyActionNone
}

func encodeCtrlKey(name fyne.KeyName) (string, KeyAction) {
	switch name {
	case fyne.KeyRightBracket:
		return "", KeyActionTakeOver
	case fyne.KeyLeftBracket:
		return "\x1b", KeyActionNone
	case fyne.KeyBackslash:
		return "\x1c", KeyActionNone
	case fyne.KeySpace:
		return "\x00", KeyActionNone
	}

	s := string(name)
	if len(s) == 1 {
		b := strings.ToLower(s)[0]
		if b >= 'a' && b <= 'z' {
			return string([]byte{b - 'a' + 1}), KeyActionNone
		}
	}
	return "", KeyActionNone
}

func printableKeyChar(name fyne.KeyName, shift bool) (string, bool) {
	s := string(name)
	if len(s) != 1 {
		return "", false
	}
	b := s[0]
	if b >= 'A' && b <= 'Z' {
		if shift {
			return s, true
		}
		return strings.ToLower(s), true
	}
	if b >= '0' && b <= '9' {
		return s, true
	}
	return "", false
}
