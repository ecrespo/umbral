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

var appCursorKeySequences = map[fyne.KeyName]string{
	fyne.KeyUp:    "\x1bOA",
	fyne.KeyDown:  "\x1bOB",
	fyne.KeyRight: "\x1bOC",
	fyne.KeyLeft:  "\x1bOD",
	fyne.KeyHome:  "\x1bOH",
	fyne.KeyEnd:   "\x1bOF",
}

// EncodeKey translates a Fyne key name and modifier bitmask into VT input bytes or a local
// terminal UI action (copy, paste, or Ctrl+] take-over per REQ-FTU-002), assuming normal
// cursor-key mode (DECCKM off).
func EncodeKey(name fyne.KeyName, mods fyne.KeyModifier) (string, KeyAction) {
	return EncodeKeyWithMode(name, mods, false)
}

// EncodeKeyWithMode translates a Fyne key name and modifier bitmask into VT input bytes or
// a local terminal UI action, honouring DEC mode 1 (DECCKM) application cursor keys.
func EncodeKeyWithMode(name fyne.KeyName, mods fyne.KeyModifier, appCursorKeys bool) (string, KeyAction) {
	if mods&fyne.KeyModifierSuper != 0 {
		// macOS Cmd+L clears the terminal screen (matching Ctrl+L / zsh clear-screen).
		if mods == fyne.KeyModifierSuper && name == fyne.KeyL {
			return "\x0c", KeyActionNone
		}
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
		if isAppCanvasShortcut(name, mods) {
			return "", KeyActionNone
		}
	}

	if isAppCanvasShortcut(name, mods) {
		return "", KeyActionNone
	}

	if ctrl && !alt {
		switch name {
		case fyne.KeyLeft:
			return "\x1b[1;5D", KeyActionNone
		case fyne.KeyRight:
			return "\x1b[1;5C", KeyActionNone
		case fyne.KeyUp:
			return "\x1b[1;5A", KeyActionNone
		case fyne.KeyDown:
			return "\x1b[1;5B", KeyActionNone
		}
		return encodeCtrlKey(name)
	}

	if alt && !ctrl {
		switch name {
		case fyne.KeyLeft:
			return "\x1bb", KeyActionNone
		case fyne.KeyRight:
			return "\x1bf", KeyActionNone
		case fyne.KeyBackspace:
			return "\x1b\x7f", KeyActionNone
		}
		if ch, ok := printableKeyChar(name, shift); ok {
			return "\x1b" + ch, KeyActionNone
		}
	}

	if shift && !ctrl && !alt && name == fyne.KeyTab {
		return "\x1b[Z", KeyActionNone
	}

	if appCursorKeys && !ctrl && !alt && !shift {
		if seq, ok := appCursorKeySequences[name]; ok {
			return seq, KeyActionNone
		}
	}

	if seq, ok := specialKeySequences[name]; ok {
		return seq, KeyActionNone
	}

	return "", KeyActionNone
}

// isAppCanvasShortcut reports chords owned by the window's global Canvas shortcuts (app.go)
// so focusing a Terminal widget forwards them to the window instead of leaking PTY bytes.
func isAppCanvasShortcut(name fyne.KeyName, mods fyne.KeyModifier) bool {
	if mods&fyne.KeyModifierSuper != 0 {
		// Cmd+L is handled locally by the terminal to clear the screen.
		return mods != fyne.KeyModifierSuper || name != fyne.KeyL
	}
	switch mods {
	case fyne.KeyModifierControl:
		return name == fyne.KeyTab
	case fyne.KeyModifierControl | fyne.KeyModifierShift:
		switch name {
		case fyne.KeyTab, fyne.KeyD, fyne.KeyE, fyne.KeyF, fyne.KeyI,
			fyne.KeyP, fyne.KeyT, fyne.KeyW, fyne.KeyUp, fyne.KeyDown:
			return true
		}
	case fyne.KeyModifierControl | fyne.KeyModifierAlt:
		switch name {
		case fyne.KeyLeft, fyne.KeyRight, fyne.KeyUp, fyne.KeyDown:
			return true
		}
	case fyne.KeyModifierAlt:
		switch name {
		case fyne.Key1, fyne.Key2, fyne.Key3, fyne.Key4, fyne.Key5,
			fyne.Key6, fyne.Key7, fyne.Key8, fyne.Key9:
			return true
		}
	}
	return false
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
