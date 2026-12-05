package domain

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestPQCTLSConfigPrefersX25519MLKEM768_REQ_SEC_021 verifies that PQCTLSConfig negotiates
// NIST FIPS 203 hybrid X25519MLKEM768 over a real TLS 1.3 loopback handshake and classifies
// post-quantum vs classical groups accurately.
func TestPQCTLSConfigPrefersX25519MLKEM768_REQ_SEC_021(t *testing.T) {
	t.Parallel()

	cfg := PQCTLSConfig()
	if cfg.MinVersion < tls.VersionTLS12 {
		t.Fatalf("MinVersion = %#x, want >= TLS 1.2", cfg.MinVersion)
	}
	if len(cfg.CurvePreferences) == 0 || cfg.CurvePreferences[0] != tls.X25519MLKEM768 {
		t.Fatalf("CurvePreferences = %v, want X25519MLKEM768 first", cfg.CurvePreferences)
	}

	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	srv.TLS = PQCTLSConfig()
	srv.StartTLS()
	defer srv.Close()

	client := srv.Client()
	tr := client.Transport.(*http.Transport).Clone()
	tr.TLSClientConfig.MinVersion = cfg.MinVersion
	tr.TLSClientConfig.CurvePreferences = cfg.CurvePreferences
	client.Transport = tr

	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatalf("NewRequestWithContext: %v", err)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("TLS GET failed: %v", err)
	}
	_ = resp.Body.Close()

	if resp.TLS == nil {
		t.Fatal("missing TLS connection state")
	}
	if resp.TLS.CurveID != tls.X25519MLKEM768 {
		t.Fatalf("negotiated CurveID = %v, want %v", resp.TLS.CurveID, tls.X25519MLKEM768)
	}
	if !IsPostQuantumCurve(resp.TLS.CurveID) {
		t.Fatalf("IsPostQuantumCurve(%v) = false, want true", resp.TLS.CurveID)
	}
	if IsPostQuantumCurve(tls.X25519) || IsPostQuantumCurve(tls.CurveP256) {
		t.Fatal("classical curves must not report IsPostQuantumCurve=true")
	}
}

// TestHybridEd25519MLDSA65BundleSignAndVerify_REQ_SEC_022 verifies NIST FIPS 204 ML-DSA-65 +
// Ed25519 hybrid signing and verification with strict AND-combiner enforcement, while keeping
// classical Ed25519 rule bundles backward-compatible.
func TestHybridEd25519MLDSA65BundleSignAndVerify_REQ_SEC_022(t *testing.T) {
	t.Parallel()

	bundle := []byte(`{"version":1,"redaction":[],"destructive":[]}` + "\n")

	pub, priv, err := GenerateHybridSigningKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateHybridSigningKey: %v", err)
	}
	encodedPub := FormatHybridPublicKey(pub)
	if !strings.HasPrefix(encodedPub, HybridSigningAlg+":") {
		t.Fatalf("encoded hybrid pubkey = %q, want prefix %q", encodedPub, HybridSigningAlg+":")
	}
	parsedPub, err := ParseAnyPublicKey(encodedPub)
	if err != nil {
		t.Fatalf("ParseAnyPublicKey(hybrid): %v", err)
	}
	if !bytes.Equal(parsedPub, pub) {
		t.Fatal("parsed hybrid public key bytes mismatch")
	}

	key := TrustKey{
		ID:          "key_pqc_1",
		PublicKey:   parsedPub,
		Fingerprint: Fingerprint(parsedPub),
		AddedAt:     100,
	}

	sigBytes, err := SignBundleHybrid(priv, bundle, nil)
	if err != nil {
		t.Fatalf("SignBundleHybrid: %v", err)
	}
	gotKey, reason := VerifyBundle(bundle, sigBytes, []TrustKey{key})
	if reason != "" || gotKey.ID != key.ID {
		t.Fatalf("VerifyBundle(valid hybrid) = (%+v, %q), want (%s, \"\")", gotKey, reason, key.ID)
	}

	// Mutation 1: tampered bundle payload must fail.
	tamperedBundle := append([]byte(nil), bundle...)
	tamperedBundle[0] ^= 0xff
	if _, reason := VerifyBundle(tamperedBundle, sigBytes, []TrustKey{key}); reason != RejectInvalidSignature {
		t.Fatalf("tampered bundle reason = %q, want %q", reason, RejectInvalidSignature)
	}

	// Mutation 2: tampered Ed25519 half alone must fail (AND-combiner).
	var sf signatureFile
	if err := json.Unmarshal(sigBytes, &sf); err != nil {
		t.Fatalf("unmarshal sig: %v", err)
	}
	edSigRaw, _ := base64.StdEncoding.DecodeString(sf.Signatures[0].Sig)
	edSigRaw[0] ^= 0x01
	sfBadEd := sf
	sfBadEd.Signatures = []signatureEntry{sf.Signatures[0]}
	sfBadEd.Signatures[0].Sig = base64.StdEncoding.EncodeToString(edSigRaw)
	badEdBytes, _ := json.Marshal(sfBadEd)
	if _, reason := VerifyBundle(bundle, badEdBytes, []TrustKey{key}); reason != RejectInvalidSignature {
		t.Fatalf("tampered Ed25519 sig reason = %q, want %q", reason, RejectInvalidSignature)
	}

	// Mutation 3: tampered ML-DSA-65 half alone must fail (AND-combiner).
	pqcSigRaw, _ := base64.StdEncoding.DecodeString(sf.Signatures[0].PQCSig)
	pqcSigRaw[0] ^= 0x01
	sfBadPQC := sf
	sfBadPQC.Signatures = []signatureEntry{sf.Signatures[0]}
	sfBadPQC.Signatures[0].PQCSig = base64.StdEncoding.EncodeToString(pqcSigRaw)
	badPQCBytes, _ := json.Marshal(sfBadPQC)
	if _, reason := VerifyBundle(bundle, badPQCBytes, []TrustKey{key}); reason != RejectInvalidSignature {
		t.Fatalf("tampered ML-DSA-65 sig reason = %q, want %q", reason, RejectInvalidSignature)
	}

	// Mutation 4: stripping pqc_sig on a hybrid key must fail (downgrade attack).
	sfStrip := sf
	sfStrip.Signatures = []signatureEntry{sf.Signatures[0]}
	sfStrip.Signatures[0].PQCSig = ""
	stripBytes, _ := json.Marshal(sfStrip)
	if _, reason := VerifyBundle(bundle, stripBytes, []TrustKey{key}); reason != RejectInvalidSignature {
		t.Fatalf("stripped pqc_sig reason = %q, want %q", reason, RejectInvalidSignature)
	}

	// Backward compatibility: classical Ed25519 key still verifies alongside hybrid keys.
	edPub, edPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519.GenerateKey: %v", err)
	}
	edKey := TrustKey{ID: "key_ed", PublicKey: edPub, Fingerprint: Fingerprint(edPub), AddedAt: 50}
	edSig, err := SignBundle(edPriv, bundle, nil)
	if err != nil {
		t.Fatalf("SignBundle: %v", err)
	}
	if got, reason := VerifyBundle(bundle, edSig, []TrustKey{edKey, key}); reason != "" || got.ID != "key_ed" {
		t.Fatalf("classical Ed25519 verify = (%+v, %q), want (key_ed, \"\")", got, reason)
	}
}

// TestAlgorithmAgileDigestsConstantTimeVerify_REQ_SEC_023 verifies sha256:, sha3-256:, and
// sha3-512: digest calculation and constant-time verification, rejecting malformed or unknown
// algorithms.
func TestAlgorithmAgileDigestsConstantTimeVerify_REQ_SEC_023(t *testing.T) {
	t.Parallel()

	payload := []byte("umbral post-quantum integrity check")
	for _, alg := range []string{DigestAlgSHA256, DigestAlgSHA3_256, DigestAlgSHA3_512} {
		d, err := Digest(alg, payload)
		if err != nil {
			t.Fatalf("Digest(%s): %v", alg, err)
		}
		if !strings.HasPrefix(d, alg+":") {
			t.Fatalf("Digest(%s) = %q, missing prefix", alg, d)
		}
		if err := VerifyDigest(d, payload); err != nil {
			t.Fatalf("VerifyDigest(%s) failed on matching payload: %v", alg, err)
		}
		if err := VerifyDigest(d, append(payload, '!')); err == nil {
			t.Fatalf("VerifyDigest(%s) accepted mutated payload", alg)
		}
	}

	if d := BundlePQCDigest(payload); !strings.HasPrefix(d, DigestAlgSHA3_512+":") || VerifyDigest(d, payload) != nil {
		t.Fatalf("BundlePQCDigest invalid: %q", d)
	}

	for _, bad := range []string{"", "deadbeef", "md5:d41d8cd98f00b204e9800998ecf8427e", "sha3-512:not-hex", "sha256:aa"} {
		if err := VerifyDigest(bad, payload); err == nil {
			t.Errorf("VerifyDigest(%q) succeeded, want error", bad)
		}
	}
}

// TestHybridMLKEM768X25519EnvelopeRoundTripAndTamperRejection_REQ_SEC_024 verifies pure-Go
// stdlib X25519 + ML-KEM-768 + AES-256-GCM hybrid encryption and tamper rejection.
func TestHybridMLKEM768X25519EnvelopeRoundTripAndTamperRejection_REQ_SEC_024(t *testing.T) {
	t.Parallel()

	pub, priv, err := GenerateHybridKEMKey()
	if err != nil {
		t.Fatalf("GenerateHybridKEMKey: %v", err)
	}
	plaintext := []byte("top-secret umbral export payload")
	aad := []byte("umbral:export:v1")

	env, err := SealHybrid(pub, plaintext, aad)
	if err != nil {
		t.Fatalf("SealHybrid: %v", err)
	}
	got, err := OpenHybrid(priv, env, aad)
	if err != nil {
		t.Fatalf("OpenHybrid: %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("OpenHybrid = %q, want %q", got, plaintext)
	}

	// Wrong AAD must fail.
	if _, err := OpenHybrid(priv, env, []byte("wrong-aad")); err == nil {
		t.Fatal("OpenHybrid accepted wrong AAD")
	}
	// Wrong recipient key must fail.
	_, otherPriv, err := GenerateHybridKEMKey()
	if err != nil {
		t.Fatalf("GenerateHybridKEMKey(other): %v", err)
	}
	if _, err := OpenHybrid(otherPriv, env, aad); err == nil {
		t.Fatal("OpenHybrid accepted wrong private key")
	}
	// Tampering with ciphertext, ML-KEM ciphertext, or X25519 ephemeral key must fail.
	tamper := func(name string, mutate func(*HybridEnvelope)) {
		t.Helper()
		cp := env
		cp.Ciphertext = append([]byte(nil), env.Ciphertext...)
		cp.MLKEMCiphertext = append([]byte(nil), env.MLKEMCiphertext...)
		cp.X25519Ephemeral = append([]byte(nil), env.X25519Ephemeral...)
		cp.Nonce = append([]byte(nil), env.Nonce...)
		mutate(&cp)
		if _, err := OpenHybrid(priv, cp, aad); err == nil {
			t.Fatalf("OpenHybrid accepted tampered %s", name)
		}
	}
	tamper("ciphertext", func(e *HybridEnvelope) { e.Ciphertext[0] ^= 0x01 })
	tamper("mlkem_ciphertext", func(e *HybridEnvelope) { e.MLKEMCiphertext[0] ^= 0x01 })
	tamper("x25519_ephemeral", func(e *HybridEnvelope) { e.X25519Ephemeral[0] ^= 0x01 })
	tamper("nonce", func(e *HybridEnvelope) { e.Nonce[0] ^= 0x01 })
}
