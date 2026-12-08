package config

import (
	"crypto/subtle"
	"fmt"
	"strings"
)

// broadWellKnownSIDs are Windows well-known principals that must never be granted access to
// Umbral's single-user named pipe (REQ-SEC-036).
var broadWellKnownSIDs = map[string]struct{}{
	"S-1-1-0":  {}, // Everyone
	"S-1-5-2":  {}, // Network
	"S-1-5-7":  {}, // Anonymous Logon
	"S-1-5-11": {}, // Authenticated Users
	"S-1-5-32": {}, // Builtin Domain
}

const (
	ownerOnlySDDLPrefix = "D:P(A;;GA;;;"
	ownerOnlySDDLSuffix = ")"
)

// OwnerOnlyPipeSDDL builds a protected DACL granting generic access exclusively to sid
// (`D:P(A;;GA;;;<sid>)`), rejecting malformed or broad well-known SIDs (REQ-SEC-036).
func OwnerOnlyPipeSDDL(sid string) (string, error) {
	if err := validateUserSID(sid); err != nil {
		return "", err
	}
	return ownerOnlySDDLPrefix + sid + ownerOnlySDDLSuffix, nil
}

// ValidateOwnerOnlySDDL verifies that sddl is a strict single-ACE protected DACL granting
// generic access exclusively to a single non-broad user SID (REQ-SEC-036).
func ValidateOwnerOnlySDDL(sddl string) error {
	if !strings.HasPrefix(sddl, ownerOnlySDDLPrefix) || !strings.HasSuffix(sddl, ownerOnlySDDLSuffix) {
		return fmt.Errorf("config: pipe SDDL must be a protected owner-only DACL (D:P(A;;GA;;;<SID>))")
	}
	sid := strings.TrimSuffix(strings.TrimPrefix(sddl, ownerOnlySDDLPrefix), ownerOnlySDDLSuffix)
	if strings.ContainsAny(sid, "();") {
		return fmt.Errorf("config: pipe SDDL must carry a single owner ACE")
	}
	return validateUserSID(sid)
}

// VerifyPipePeerSID validates both SIDs and compares them in constant time (REQ-SEC-036).
func VerifyPipePeerSID(expectedSID, peerSID string) error {
	if err := validateUserSID(expectedSID); err != nil {
		return fmt.Errorf("config: expected pipe SID: %w", err)
	}
	if err := validateUserSID(peerSID); err != nil {
		return fmt.Errorf("config: peer pipe SID: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(expectedSID), []byte(peerSID)) != 1 {
		return fmt.Errorf("config: pipe peer SID %s does not match owner %s", peerSID, expectedSID)
	}
	return nil
}

func validateUserSID(sid string) error {
	if !strings.HasPrefix(sid, "S-1-") {
		return fmt.Errorf("config: invalid Windows SID %q", sid)
	}
	parts := strings.Split(sid, "-")
	// Require at least S-1-<authority>-<subauthority>
	if len(parts) < 4 {
		return fmt.Errorf("config: incomplete Windows SID %q", sid)
	}
	for _, seg := range parts[1:] {
		if seg == "" {
			return fmt.Errorf("config: malformed Windows SID %q", sid)
		}
		for i := 0; i < len(seg); i++ {
			if seg[i] < '0' || seg[i] > '9' {
				return fmt.Errorf("config: non-numeric SID component in %q", sid)
			}
		}
	}
	if _, broad := broadWellKnownSIDs[sid]; broad {
		return fmt.Errorf("config: broad well-known SID %q is forbidden for private IPC", sid)
	}
	return nil
}
