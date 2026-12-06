package domain

import (
	"crypto/sha256"
	"crypto/sha3"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// Supported integrity digest algorithm prefixes (REQ-SEC-023, DD-023).
const (
	DigestAlgSHA256   = "sha256"
	DigestAlgSHA3_256 = "sha3-256"
	DigestAlgSHA3_512 = "sha3-512"
)

// ErrInvalidDigest indicates a malformed, unprefixed, unsupported, or mismatched digest.
var ErrInvalidDigest = errors.New("invalid digest")

// Digest computes an algorithm-prefixed hex digest (`<alg>:<hex>`) for data.
func Digest(alg string, data []byte) (string, error) {
	switch alg {
	case DigestAlgSHA256:
		sum := sha256.Sum256(data)
		return DigestAlgSHA256 + ":" + hex.EncodeToString(sum[:]), nil
	case DigestAlgSHA3_256:
		sum := sha3.Sum256(data)
		return DigestAlgSHA3_256 + ":" + hex.EncodeToString(sum[:]), nil
	case DigestAlgSHA3_512:
		sum := sha3.Sum512(data)
		return DigestAlgSHA3_512 + ":" + hex.EncodeToString(sum[:]), nil
	default:
		return "", fmt.Errorf("%w: unsupported algorithm %q", ErrInvalidDigest, alg)
	}
}

// VerifyDigest checks data against an algorithm-prefixed expected digest (`<alg>:<hex>`)
// using constant-time comparison, refusing unprefixed, malformed, or unsupported digests.
func VerifyDigest(expected string, data []byte) error {
	alg, hexPart, ok := strings.Cut(expected, ":")
	if !ok || alg == "" || hexPart == "" {
		return fmt.Errorf("%w: missing algorithm prefix", ErrInvalidDigest)
	}
	gotBytes, err := hex.DecodeString(hexPart)
	if err != nil {
		return fmt.Errorf("%w: malformed hex: %w", ErrInvalidDigest, err)
	}
	var want []byte
	switch alg {
	case DigestAlgSHA256:
		sum := sha256.Sum256(data)
		want = sum[:]
	case DigestAlgSHA3_256:
		sum := sha3.Sum256(data)
		want = sum[:]
	case DigestAlgSHA3_512:
		sum := sha3.Sum512(data)
		want = sum[:]
	default:
		return fmt.Errorf("%w: unsupported algorithm %q", ErrInvalidDigest, alg)
	}
	if len(gotBytes) != len(want) || subtle.ConstantTimeCompare(gotBytes, want) != 1 {
		return fmt.Errorf("%w: digest mismatch", ErrInvalidDigest)
	}
	return nil
}

// BundlePQCDigest computes the canonical post-quantum SHA3-512 digest (`sha3-512:<hex>`)
// over a rule bundle's exact bytes (REQ-SEC-023, DD-023).
func BundlePQCDigest(bundle []byte) string {
	sum := sha3.Sum512(bundle)
	return DigestAlgSHA3_512 + ":" + hex.EncodeToString(sum[:])
}
