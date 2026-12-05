package domain

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/cloudflare/circl/sign/mldsa/mldsa65"
)

const (
	// HybridSigningAlg identifies a combined Ed25519 + NIST FIPS 204 ML-DSA-65 signature
	// (REQ-SEC-022, DD-023).
	HybridSigningAlg = "ed25519+mldsa65"

	// HybridPublicKeySize is the raw concatenated byte size of Ed25519 + ML-DSA-65 public keys.
	HybridPublicKeySize = ed25519.PublicKeySize + mldsa65.PublicKeySize

	// HybridSeedSize is the raw concatenated byte size of Ed25519 + ML-DSA-65 private seeds.
	HybridSeedSize = ed25519.SeedSize + mldsa65.SeedSize
)

// hybridSigContext binds ML-DSA-65 signatures to Umbral rule bundles per FIPS 204 §5.2.
var hybridSigContext = []byte("umbral-rules-v1")

// HybridSigningKey holds both Ed25519 and ML-DSA-65 private signing keys.
type HybridSigningKey struct {
	Ed25519 ed25519.PrivateKey
	MLDSA65 *mldsa65.PrivateKey
	seed    [HybridSeedSize]byte
}

// Seed returns the 64-byte concatenated Ed25519 || ML-DSA-65 seed.
func (k *HybridSigningKey) Seed() []byte {
	out := make([]byte, HybridSeedSize)
	copy(out, k.seed[:])
	return out
}

// PublicBytes returns the raw concatenated Ed25519 || ML-DSA-65 public key bytes.
func (k *HybridSigningKey) PublicBytes() ([]byte, error) {
	edPub, ok := k.Ed25519.Public().(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("not an Ed25519 key")
	}
	mlPub, ok := k.MLDSA65.Public().(*mldsa65.PublicKey)
	if !ok {
		return nil, errors.New("not an ML-DSA-65 key")
	}
	mlRaw, err := mlPub.MarshalBinary()
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, HybridPublicKeySize)
	out = append(out, edPub...)
	out = append(out, mlRaw...)
	return out, nil
}

// GenerateHybridSigningKey generates a fresh Ed25519 + ML-DSA-65 hybrid signing key pair.
func GenerateHybridSigningKey(r io.Reader) ([]byte, *HybridSigningKey, error) {
	var seed [HybridSeedSize]byte
	if _, err := io.ReadFull(r, seed[:]); err != nil {
		return nil, nil, err
	}
	return NewHybridSigningKeyFromSeed(seed[:])
}

// NewHybridSigningKeyFromSeed reconstructs a hybrid key pair from its 64-byte seed.
func NewHybridSigningKeyFromSeed(seed []byte) ([]byte, *HybridSigningKey, error) {
	if len(seed) != HybridSeedSize {
		return nil, nil, fmt.Errorf("hybrid seed must be %d bytes, got %d", HybridSeedSize, len(seed))
	}
	var s [HybridSeedSize]byte
	copy(s[:], seed)
	edPriv := ed25519.NewKeyFromSeed(s[:ed25519.SeedSize])
	var mlSeed [mldsa65.SeedSize]byte
	copy(mlSeed[:], s[ed25519.SeedSize:])
	_, mlPriv := mldsa65.NewKeyFromSeed(&mlSeed)
	hk := &HybridSigningKey{Ed25519: edPriv, MLDSA65: mlPriv, seed: s}
	pub, err := hk.PublicBytes()
	if err != nil {
		return nil, nil, err
	}
	return pub, hk, nil
}

// FormatHybridPublicKey encodes raw hybrid public key bytes as
// `ed25519+mldsa65:<base64(ed25519)>:<base64(mldsa65)>`.
func FormatHybridPublicKey(pub []byte) string {
	if len(pub) != HybridPublicKeySize {
		return ""
	}
	edPart := base64.StdEncoding.EncodeToString(pub[:ed25519.PublicKeySize])
	mlPart := base64.StdEncoding.EncodeToString(pub[ed25519.PublicKeySize:])
	return HybridSigningAlg + ":" + edPart + ":" + mlPart
}

// ParseAnyPublicKey parses either a classical 32-byte Ed25519 base64 public key or a hybrid
// `ed25519+mldsa65:<b64>:<b64>` public key (REQ-SEC-022).
func ParseAnyPublicKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if rest, ok := strings.CutPrefix(s, HybridSigningAlg+":"); ok {
		edB64, mlB64, ok := strings.Cut(rest, ":")
		if !ok {
			return nil, fmt.Errorf("%w: malformed hybrid public key", ErrInvalidPublicKey)
		}
		edRaw, err := base64.StdEncoding.DecodeString(edB64)
		if err != nil || len(edRaw) != ed25519.PublicKeySize {
			return nil, fmt.Errorf("%w: invalid ed25519 half", ErrInvalidPublicKey)
		}
		mlRaw, err := base64.StdEncoding.DecodeString(mlB64)
		if err != nil || len(mlRaw) != mldsa65.PublicKeySize {
			return nil, fmt.Errorf("%w: invalid mldsa65 half", ErrInvalidPublicKey)
		}
		var mlPub mldsa65.PublicKey
		if err := mlPub.UnmarshalBinary(mlRaw); err != nil {
			return nil, fmt.Errorf("%w: %w", ErrInvalidPublicKey, err)
		}
		out := make([]byte, 0, HybridPublicKeySize)
		out = append(out, edRaw...)
		out = append(out, mlRaw...)
		return out, nil
	}
	return ParsePublicKey(s)
}

// SignBundleHybrid adds a hybrid Ed25519 + ML-DSA-65 signature entry over bundle to sig.
func SignBundleHybrid(priv *HybridSigningKey, bundle, sig []byte) ([]byte, error) {
	if priv == nil || len(priv.Ed25519) != ed25519.PrivateKeySize || priv.MLDSA65 == nil {
		return nil, errors.New("invalid hybrid signing key")
	}
	var f signatureFile
	if len(bytes.TrimSpace(sig)) > 0 {
		if err := json.Unmarshal(sig, &f); err != nil {
			return nil, fmt.Errorf("the signature file: %w", err)
		}
	}
	pub, err := priv.PublicBytes()
	if err != nil {
		return nil, err
	}
	edSig := ed25519.Sign(priv.Ed25519, bundle)
	mlSig := make([]byte, mldsa65.SignatureSize)
	if err := mldsa65.SignTo(priv.MLDSA65, bundle, hybridSigContext, false, mlSig); err != nil {
		return nil, fmt.Errorf("mldsa65 sign: %w", err)
	}
	entry := signatureEntry{
		Fingerprint: Fingerprint(pub),
		Alg:         HybridSigningAlg,
		Sig:         base64.StdEncoding.EncodeToString(edSig),
		PQCSig:      base64.StdEncoding.EncodeToString(mlSig),
	}
	out := f.Signatures[:0:0]
	for _, e := range f.Signatures {
		if e.Fingerprint != entry.Fingerprint {
			out = append(out, e)
		}
	}
	f.Signatures = append(out, entry)
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// verifyHybridEntry enforces the strict AND-combiner: both the Ed25519 and ML-DSA-65
// signatures must verify over the exact bundle bytes.
func verifyHybridEntry(pub, bundle []byte, e signatureEntry) bool {
	if len(pub) != HybridPublicKeySize || e.Alg != HybridSigningAlg || e.Sig == "" || e.PQCSig == "" {
		return false
	}
	edRaw, err := base64.StdEncoding.DecodeString(e.Sig)
	if err != nil || !ed25519.Verify(pub[:ed25519.PublicKeySize], bundle, edRaw) {
		return false
	}
	mlSig, err := base64.StdEncoding.DecodeString(e.PQCSig)
	if err != nil || len(mlSig) != mldsa65.SignatureSize {
		return false
	}
	var mlPub mldsa65.PublicKey
	if err := mlPub.UnmarshalBinary(pub[ed25519.PublicKeySize:]); err != nil {
		return false
	}
	return mldsa65.Verify(&mlPub, bundle, hybridSigContext, mlSig)
}
