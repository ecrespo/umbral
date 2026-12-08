package config

import (
	"testing"
)

// TestWindowsPipeSDDLAndOwnerSIDEnforcement_REQ_SEC_036 verifies owner-only SDDL
// construction/validation and peer-SID verification for Windows named-pipe IPC.
func TestWindowsPipeSDDLAndOwnerSIDEnforcement_REQ_SEC_036(t *testing.T) {
	t.Parallel()

	const userSID = "S-1-5-21-3623811015-3361044348-30300820-1013"
	const otherSID = "S-1-5-21-3623811015-3361044348-30300820-1014"

	sddl, err := OwnerOnlyPipeSDDL(userSID)
	if err != nil {
		t.Fatalf("OwnerOnlyPipeSDDL(%q): %v", userSID, err)
	}
	if want := "D:P(A;;GA;;;" + userSID + ")"; sddl != want {
		t.Fatalf("OwnerOnlyPipeSDDL = %q, want %q", sddl, want)
	}
	if err := ValidateOwnerOnlySDDL(sddl); err != nil {
		t.Fatalf("ValidateOwnerOnlySDDL(%q): %v", sddl, err)
	}

	for _, badSID := range []string{
		"",
		"WD",
		"AU",
		"S-1-1-0",  // Everyone
		"S-1-5-7",  // Anonymous Logon
		"S-1-5-11", // Authenticated Users
		"S-1-5-2",  // Network
		"S-1-5-21-123)(A;;GA;;;WD",
		"not-a-sid",
	} {
		if _, err := OwnerOnlyPipeSDDL(badSID); err == nil {
			t.Errorf("OwnerOnlyPipeSDDL(%q) succeeded, want error", badSID)
		}
	}

	for _, badSDDL := range []string{
		"",
		"D:(A;;GA;;;" + userSID + ")", // missing P (protected DACL)
		"D:P(A;;GA;;;WD)",             // Everyone
		"D:P(A;;GA;;;AU)",             // Authenticated Users
		"D:P(A;;GA;;;S-1-1-0)",        // Everyone SID
		"D:P(A;;GA;;;S-1-5-11)",       // Authenticated Users SID
		"D:P(A;;GA;;;" + userSID + ")(A;;GA;;;WD)", // extra ACE
		"D:P(A;;GR;;;" + userSID + ")",
	} {
		if err := ValidateOwnerOnlySDDL(badSDDL); err == nil {
			t.Errorf("ValidateOwnerOnlySDDL(%q) succeeded, want error", badSDDL)
		}
	}

	if err := VerifyPipePeerSID(userSID, userSID); err != nil {
		t.Errorf("VerifyPipePeerSID matching SIDs: %v", err)
	}
	for _, pair := range [][2]string{
		{userSID, otherSID},
		{userSID, ""},
		{"", userSID},
		{userSID, "S-1-1-0"},
	} {
		if err := VerifyPipePeerSID(pair[0], pair[1]); err == nil {
			t.Errorf("VerifyPipePeerSID(%q, %q) succeeded, want error", pair[0], pair[1])
		}
	}
}
