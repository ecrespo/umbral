package domain

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestOAuthTokenBundleRedactsAndChecksExpiry_REQ_SEC_020(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 4, 18, 0, 0, 0, time.UTC)
	bundle := OAuthTokenBundle{
		AccessToken:  NewSecret("ya29.secret-access-token-value-123456"),
		RefreshToken: NewSecret("1//0g-secret-refresh-token-value-999"),
		TokenType:    "Bearer",
		ExpiresAtMs:  now.Add(10 * time.Minute).UnixMilli(),
		Scope:        "openid email",
	}

	// Safe formatting: neither access nor refresh token may appear in %s, %v, or %#v.
	for _, formatted := range []string{
		bundle.String(),
		fmt.Sprint(bundle),
		fmt.Sprintf("%+v", bundle),
		fmt.Sprintf("%#v", bundle),
	} {
		if strings.Contains(formatted, "ya29.secret") || strings.Contains(formatted, "1//0g-secret") {
			t.Fatalf("OAuthTokenBundle leaked token in formatted output: %s", formatted)
		}
	}

	// Expiry math with skew.
	if bundle.NeedsRefresh(now, 2*time.Minute) {
		t.Fatal("fresh token 10m from expiry should not need refresh with 2m skew")
	}
	if !bundle.NeedsRefresh(now.Add(8*time.Minute+time.Second), 2*time.Minute) {
		t.Fatal("token within 2m skew should need refresh")
	}
	if !bundle.NeedsRefresh(now.Add(11*time.Minute), 2*time.Minute) {
		t.Fatal("expired token should need refresh")
	}

	// Non-expiring token (ExpiresAtMs == 0) never reports expired.
	noExp := OAuthTokenBundle{AccessToken: NewSecret("tok-forever")}
	if noExp.NeedsRefresh(now, 5*time.Minute) {
		t.Fatal("non-expiring token should not need refresh")
	}

	// Keyring JSON round-trip.
	raw, err := bundle.MarshalKeyring()
	if err != nil {
		t.Fatalf("MarshalKeyring: %v", err)
	}
	parsed, err := ParseOAuthTokenBundle(raw)
	if err != nil {
		t.Fatalf("ParseOAuthTokenBundle: %v", err)
	}
	if parsed.AccessToken.Reveal() != bundle.AccessToken.Reveal() {
		t.Errorf("access token mismatch after round-trip")
	}
	if parsed.RefreshToken.Reveal() != bundle.RefreshToken.Reveal() {
		t.Errorf("refresh token mismatch after round-trip")
	}
	if parsed.ExpiresAtMs != bundle.ExpiresAtMs || parsed.Scope != bundle.Scope || parsed.TokenType != bundle.TokenType {
		t.Errorf("metadata mismatch: got %+v", parsed)
	}

	// Reject malformed or empty access_token bundles.
	if _, err := ParseOAuthTokenBundle(`{"refresh_token":"r"}`); err == nil {
		t.Fatal("expected error for empty access_token")
	}
	if _, err := ParseOAuthTokenBundle(`not-json`); err == nil {
		t.Fatal("expected error for invalid json")
	}
}

func TestPKCEChallengeMatchesRFC7636_REQ_SEC_020(t *testing.T) {
	t.Parallel()

	// RFC 7636 Appendix B exact test vector.
	const rfcVerifier = "dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk"
	const wantChallenge = "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"
	if got := PKCEChallengeS256(rfcVerifier); got != wantChallenge {
		t.Fatalf("PKCEChallengeS256(%q) = %q, want %q", rfcVerifier, got, wantChallenge)
	}

	p1, err := NewPKCE()
	if err != nil {
		t.Fatalf("NewPKCE: %v", err)
	}
	p2, err := NewPKCE()
	if err != nil {
		t.Fatalf("NewPKCE #2: %v", err)
	}
	if len(p1.Verifier) < 43 || len(p1.Verifier) > 128 {
		t.Fatalf("verifier len = %d, want 43..128", len(p1.Verifier))
	}
	if strings.ContainsAny(p1.Verifier, "+/=") || strings.ContainsAny(p1.Challenge, "+/=") {
		t.Fatalf("PKCE values must be raw base64url without padding: verifier=%q challenge=%q", p1.Verifier, p1.Challenge)
	}
	if p1.Challenge != PKCEChallengeS256(p1.Verifier) {
		t.Fatalf("NewPKCE challenge does not match PKCEChallengeS256(verifier)")
	}
	if p1.Method != "S256" {
		t.Fatalf("Method = %q, want S256", p1.Method)
	}
	if p1.Verifier == p2.Verifier {
		t.Fatal("two PKCE verifiers must not collide")
	}
}
