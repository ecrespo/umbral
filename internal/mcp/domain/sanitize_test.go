package domain

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

// TestMCPToolArgsCanonicalizedAndSanitizedForApproval_REQ_SEC_033 verifies that MCP tool
// arguments are deterministically key-sorted, have ANSI/CSI/OSC escapes, C0/C1 controls,
// and Unicode bidi override runes stripped, and are bounded in length for policy and approval UI.
func TestMCPToolArgsCanonicalizedAndSanitizedForApproval_REQ_SEC_033(t *testing.T) {
	t.Parallel()

	// 1. Deterministic key-sorted canonical JSON regardless of input key order or whitespace.
	a := CanonicalArgs(json.RawMessage(`{ "z" : 1 , "a" : { "d" : 4, "b" : 2 } }`), 1024)
	b := CanonicalArgs(json.RawMessage(`{"a":{"b":2,"d":4},"z":1}`), 1024)
	if a != b {
		t.Fatalf("non-deterministic canonical args:\n  a=%s\n  b=%s", a, b)
	}
	if a != `{"a":{"b":2,"d":4},"z":1}` {
		t.Fatalf("got %q, want sorted compact JSON", a)
	}

	// 2. ANSI/OSC escapes, C0/C1 controls, and Unicode bidi override runes are stripped.
	spoof := json.RawMessage(`{"path":"\u001b[31m/tmp/ok\u001b[0m\u202e\u0007","note":"\u001b]0;pwn\u0007safe\u2066x\u2069"}`)
	got := CanonicalArgs(spoof, 1024)
	if strings.ContainsAny(got, "\x1b\x07\u202e\u2066\u2069") {
		t.Errorf("canonical args retained unsafe sequences: %q", got)
	}
	if got != `{"note":"safex","path":"/tmp/ok"}` {
		t.Errorf("got %q, want %q", got, `{"note":"safex","path":"/tmp/ok"}`)
	}

	// 3. Length bound is enforced by runes.
	long := json.RawMessage(`{"data":"` + strings.Repeat("a", 500) + `"}`)
	bounded := CanonicalArgs(long, 64)
	if n := utf8.RuneCountInString(bounded); n > 65 {
		t.Errorf("bounded length = %d runes, want <= 65 (%q)", n, bounded)
	}
	if !strings.HasSuffix(bounded, "…") {
		t.Errorf("bounded output %q should end with ellipsis", bounded)
	}

	// 4. Compact delegates to canonical + sanitized form.
	if c := Compact(spoof); c != `{"note":"safex","path":"/tmp/ok"}` {
		t.Errorf("Compact(spoof) = %q, want sanitized canonical JSON", c)
	}
}
