package api

import (
	"strings"
	"unicode"
)

const (
	issueUnsafe  = "unsafe"
	fieldCommand = "command"
)

// sanitizePeerText strips ANSI/CSI/OSC escape sequences, C0/C1 control runes, and Unicode
// bidirectional override/isolate runes from peer-reported strings (REQ-SEC-030).
func sanitizePeerText(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		// ESC sequences: CSI (ESC [ ... final), OSC (ESC ] ... BEL/ST), or 2-byte ESC.
		if s[i] == 0x1b {
			i = skipEscape(s, i)
			continue
		}
		// 8-bit C1 CSI (0x9b) or OSC (0x9d) encoded in UTF-8 is handled in rune pass below;
		// decode one rune cleanly.
		r, size := decodeRuneAt(s, i)
		i += size
		if r == '\t' || r == '\n' || r == '\r' {
			b.WriteByte(' ')
			continue
		}
		if isUnsafeRune(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func skipEscape(s string, i int) int {
	n := len(s)
	if i+1 >= n {
		return n
	}
	switch s[i+1] {
	case '[': // CSI: ESC [ params intermediates final(0x40..0x7E)
		j := i + 2
		for j < n {
			c := s[j]
			j++
			if c >= 0x40 && c <= 0x7e {
				break
			}
		}
		return j
	case ']': // OSC: ESC ] ... (BEL or ESC \)
		j := i + 2
		for j < n {
			if s[j] == 0x07 {
				return j + 1
			}
			if s[j] == 0x1b && j+1 < n && s[j+1] == '\\' {
				return j + 2
			}
			j++
		}
		return n
	case 'P', '^', '_', 'X': // DCS, PM, APC, SOS: terminated by ST (ESC \)
		j := i + 2
		for j < n {
			if s[j] == 0x1b && j+1 < n && s[j+1] == '\\' {
				return j + 2
			}
			j++
		}
		return n
	default:
		return i + 2
	}
}

func decodeRuneAt(s string, i int) (rune, int) {
	if s[i] < 0x80 {
		return rune(s[i]), 1
	}
	for _, r := range s[i:] {
		return r, len(string(r))
	}
	return unicode.ReplacementChar, 1
}

// isUnsafeRune reports C0/C1 control characters and Unicode bidi override/isolate controls.
func isUnsafeRune(r rune) bool {
	if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
		return true
	}
	switch {
	case r == 0x061c, r == 0x200e, r == 0x200f:
		return true
	case r >= 0x202a && r <= 0x202e:
		return true
	case r >= 0x2066 && r <= 0x2069:
		return true
	}
	return false
}

func sanitizeStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := sanitizePeerText(*p)
	return &v
}

func sanitizeStringPtrMap(in map[string]*string) map[string]*string {
	if len(in) == 0 {
		return in
	}
	out := make(map[string]*string, len(in))
	for k, v := range in {
		out[sanitizePeerText(k)] = sanitizeStringPtr(v)
	}
	return out
}

// sourceScopedToPane reports whether a notification source is explicitly scoped to paneID.
func sourceScopedToPane(source, paneID string) bool {
	if paneID == "" || source == "" {
		return false
	}
	return source == paneID ||
		source == "pane:"+paneID ||
		strings.HasPrefix(source, paneID+":") ||
		strings.HasPrefix(source, "pane:"+paneID+":")
}
