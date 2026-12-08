package domain

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// MaxCanonicalArgsRunes bounds the canonicalized MCP argument string used as a policy
// target (REQ-SEC-033).
const MaxCanonicalArgsRunes = 4096

// CanonicalArgs produces a deterministic, key-sorted, single-line canonical representation of
// MCP tool call arguments with ANSI/CSI/OSC escape sequences, C0/C1 control characters, and
// Unicode bidi override/isolate runes stripped, bounded to maxRunes (REQ-SEC-033).
func CanonicalArgs(args json.RawMessage, maxRunes int) string {
	if len(bytes.TrimSpace(args)) == 0 {
		return "{}"
	}
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.UseNumber()
	var parsed any
	var out string
	if err := dec.Decode(&parsed); err != nil {
		out = SanitizeText(string(args))
	} else {
		clean := sanitizeJSONValue(parsed)
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(clean); err != nil {
			out = SanitizeText(string(args))
		} else {
			// encoding/json sorts map keys deterministically; trim trailing newline from Encode.
			out = strings.TrimSuffix(buf.String(), "\n")
		}
	}
	if maxRunes > 0 {
		if r := []rune(out); len(r) > maxRunes {
			return string(r[:maxRunes]) + "…"
		}
	}
	return out
}

func sanitizeJSONValue(v any) any {
	switch x := v.(type) {
	case string:
		return SanitizeText(x)
	case []any:
		res := make([]any, len(x))
		for i, elem := range x {
			res[i] = sanitizeJSONValue(elem)
		}
		return res
	case map[string]any:
		res := make(map[string]any, len(x))
		for k, val := range x {
			res[SanitizeText(k)] = sanitizeJSONValue(val)
		}
		return res
	default:
		return v
	}
}

// SanitizeText strips ANSI/CSI/OSC escape sequences, C0/C1 control characters, and Unicode
// bidirectional override/isolate runes from untrusted text (REQ-SEC-033).
func SanitizeText(s string) string {
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	for i < len(s) {
		if s[i] == 0x1b {
			i = skipANSI(s, i)
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r == '\t' || r == '\n' || r == '\r' {
			b.WriteByte(' ')
			continue
		}
		if isControlOrBidi(r) {
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func skipANSI(s string, i int) int {
	n := len(s)
	if i+1 >= n {
		return n
	}
	switch s[i+1] {
	case '[':
		j := i + 2
		for j < n {
			c := s[j]
			j++
			if c >= 0x40 && c <= 0x7e {
				break
			}
		}
		return j
	case ']':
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
	case 'P', '^', '_', 'X':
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

func isControlOrBidi(r rune) bool {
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
