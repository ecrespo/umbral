package domain

import (
	"testing"
)

// Security audit 2026-11-30, lead L12 (T-HRD-35): the socket path the remote side prints is
// joined into `ssh -L local:remote`, where the OpenSSH client expands %-tokens and ${VAR}
// (shown against the installed ssh by the sshtunnel adapter's
// TestAnAcceptedSocketPathReachesSshAsIs_REQ_RMT_001). The run against a loopback sshd is the
// Tech Lead's.

// TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001 asserts the secure invariant: the
// endpoint check refuses a socket path holding any character the ssh client would expand.
func TestARemoteSocketPathIsNotExpandedBySsh_REQ_RMT_001(t *testing.T) {
	cases := map[string]string{
		"%": "/tmp/%d/umbral.sock",
		"$": "/tmp/$HOME/umbral.sock",
		"{": "/tmp/{x/umbral.sock",
		"}": "/tmp/x}/umbral.sock",
	}
	for _, char := range []string{"%", "$", "{", "}"} {
		path := cases[char]
		t.Run(char, func(t *testing.T) {
			err := ValidateEndpoint(Endpoint{Socket: path, Token: "dummy-token"})
			if err == nil {
				t.Errorf("ValidateEndpoint accepted socket %q (holds %q); it would reach ssh -L unfiltered", path, char)
			}
		})
	}
	// A control character, which the earlier check refused only as a line ending or a NUL.
	t.Run("control", func(t *testing.T) {
		if err := ValidateEndpoint(Endpoint{Socket: "/tmp/a\x1bb/umbral.sock", Token: "dummy-token"}); err == nil {
			t.Error("ValidateEndpoint accepted a socket holding ESC")
		}
	})
	// A backslash, which ssh strips as an escape, and a format character.
	for _, path := range []string{`/tmp/a\b/umbral.sock`, "/tmp/a\u202eb/umbral.sock"} {
		if err := ValidateEndpoint(Endpoint{Socket: path, Token: "dummy-token"}); err == nil {
			t.Errorf("ValidateEndpoint accepted socket %q", path)
		}
	}
	// An ordinary path, spaces and all, still passes.
	t.Run("ordinary", func(t *testing.T) {
		if err := ValidateEndpoint(Endpoint{Socket: "/Users/me/Library/Application Support/Umbral/umbral.sock", Token: "dummy-token"}); err != nil {
			t.Errorf("ValidateEndpoint refused an ordinary path: %v", err)
		}
	})
	// The combined form the audit names.
	t.Run("${VAR}", func(t *testing.T) {
		path := "/tmp/${UMBRAL_CANARY}-%u"
		if err := ValidateEndpoint(Endpoint{Socket: path, Token: "dummy-token"}); err == nil {
			t.Errorf("ValidateEndpoint accepted socket %q", path)
		}
	})
}
