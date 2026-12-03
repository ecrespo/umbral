package fyneapp

import (
	"strings"
	"unicode"
)

// SanitizeLine strips C0/C1 control characters, DEL, and Unicode format/bidi characters (Cf),
// collapses line breaks and tabs to spaces, and caps length at maxRunes (when maxRunes > 0).
// Mirrors REQ-TUI-001 / T-HRD-38 sanitization for untrusted PTY/daemon text.
func SanitizeLine(s string, maxRunes int) string {
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := false
	runes := 0
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			if !lastSpace && runes > 0 {
				if maxRunes > 0 && runes >= maxRunes {
					break
				}
				b.WriteByte(' ')
				runes++
				lastSpace = true
			}
			continue
		}
		if isUnsafeRune(r) {
			continue
		}
		if maxRunes > 0 && runes >= maxRunes {
			b.WriteRune('…')
			break
		}
		b.WriteRune(r)
		runes++
		lastSpace = r == ' '
	}
	return strings.TrimSpace(b.String())
}

// SanitizeMultiline strips C0/C1 control characters, DEL, and Unicode format/bidi characters (Cf)
// while keeping newlines and tabs for multi-line block output and tool descriptions.
func SanitizeMultiline(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\n' || r == '\t' {
			b.WriteRune(r)
			continue
		}
		if r == '\r' || isUnsafeRune(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func isUnsafeRune(r rune) bool {
	return r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || unicode.Is(unicode.Cf, r)
}
