package domain

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/sha3"
	"errors"
	"fmt"
	"io"
)

const (
	// HybridKEMAlg names the FIPS 203 ML-KEM-768 + X25519 + AES-256-GCM envelope scheme.
	HybridKEMAlg         = "x25519+mlkem768-aes256gcm"
	hybridEnvelopeDomain = "umbral-pqc-envelope-v1"
)

// HybridKEMPublicKey holds the classical X25519 and post-quantum ML-KEM-768 recipient keys.
type HybridKEMPublicKey struct {
	X25519   []byte `json:"x25519"`
	MLKEM768 []byte `json:"mlkem768"`
}

// HybridKEMPrivateKey holds the private halves for decapsulating a HybridEnvelope.
type HybridKEMPrivateKey struct {
	x25519   *ecdh.PrivateKey
	mlkem768 *mlkem.DecapsulationKey768
}

// HybridEnvelope is a self-describing hybrid post-quantum encrypted payload (REQ-SEC-024, DD-023).
type HybridEnvelope struct {
	Alg             string `json:"alg"`
	X25519Ephemeral []byte `json:"x25519_ephemeral"`
	MLKEMCiphertext []byte `json:"mlkem_ciphertext"`
	Nonce           []byte `json:"nonce"`
	Ciphertext      []byte `json:"ciphertext"`
}

// GenerateHybridKEMKey generates a fresh X25519 + NIST FIPS 203 ML-KEM-768 key pair.
func GenerateHybridKEMKey() (HybridKEMPublicKey, *HybridKEMPrivateKey, error) {
	xPriv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return HybridKEMPublicKey{}, nil, fmt.Errorf("pqc envelope: x25519 keygen: %w", err)
	}
	mlPriv, err := mlkem.GenerateKey768()
	if err != nil {
		return HybridKEMPublicKey{}, nil, fmt.Errorf("pqc envelope: mlkem768 keygen: %w", err)
	}
	pub := HybridKEMPublicKey{
		X25519:   xPriv.PublicKey().Bytes(),
		MLKEM768: mlPriv.EncapsulationKey().Bytes(),
	}
	return pub, &HybridKEMPrivateKey{x25519: xPriv, mlkem768: mlPriv}, nil
}

// SealHybrid encrypts plaintext for recipient pub using hybrid X25519 + ML-KEM-768 key
// encapsulation and AES-256-GCM authenticated with aad (REQ-SEC-024).
func SealHybrid(pub HybridKEMPublicKey, plaintext, aad []byte) (HybridEnvelope, error) {
	recipX, err := ecdh.X25519().NewPublicKey(pub.X25519)
	if err != nil {
		return HybridEnvelope{}, fmt.Errorf("pqc envelope: invalid x25519 public key: %w", err)
	}
	recipML, err := mlkem.NewEncapsulationKey768(pub.MLKEM768)
	if err != nil {
		return HybridEnvelope{}, fmt.Errorf("pqc envelope: invalid mlkem768 encapsulation key: %w", err)
	}

	ephemX, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return HybridEnvelope{}, fmt.Errorf("pqc envelope: ephemeral x25519: %w", err)
	}
	xSecret, err := ephemX.ECDH(recipX)
	if err != nil {
		return HybridEnvelope{}, fmt.Errorf("pqc envelope: x25519 ecdh: %w", err)
	}
	mlSecret, mlCT := recipML.Encapsulate()

	ephemBytes := ephemX.PublicKey().Bytes()
	aesKey := deriveHybridEnvelopeKey(xSecret, mlSecret, ephemBytes, pub.X25519, mlCT)
	defer clear(aesKey[:])
	defer clear(xSecret)
	defer clear(mlSecret)

	block, err := aes.NewCipher(aesKey[:])
	if err != nil {
		return HybridEnvelope{}, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return HybridEnvelope{}, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return HybridEnvelope{}, fmt.Errorf("pqc envelope: nonce: %w", err)
	}

	ct := gcm.Seal(nil, nonce, plaintext, envelopeAAD(aad, ephemBytes, mlCT))
	return HybridEnvelope{
		Alg:             HybridKEMAlg,
		X25519Ephemeral: ephemBytes,
		MLKEMCiphertext: mlCT,
		Nonce:           nonce,
		Ciphertext:      ct,
	}, nil
}

// OpenHybrid decapsulates and decrypts env using priv and aad, failing closed on any tampering.
func OpenHybrid(priv *HybridKEMPrivateKey, env HybridEnvelope, aad []byte) ([]byte, error) {
	if priv == nil || priv.x25519 == nil || priv.mlkem768 == nil {
		return nil, errors.New("pqc envelope: nil private key")
	}
	if env.Alg != HybridKEMAlg {
		return nil, fmt.Errorf("pqc envelope: unsupported algorithm %q", env.Alg)
	}
	ephemX, err := ecdh.X25519().NewPublicKey(env.X25519Ephemeral)
	if err != nil {
		return nil, fmt.Errorf("pqc envelope: invalid ephemeral x25519 key: %w", err)
	}
	xSecret, err := priv.x25519.ECDH(ephemX)
	if err != nil {
		return nil, fmt.Errorf("pqc envelope: x25519 ecdh: %w", err)
	}
	mlSecret, err := priv.mlkem768.Decapsulate(env.MLKEMCiphertext)
	if err != nil {
		return nil, fmt.Errorf("pqc envelope: mlkem768 decapsulate: %w", err)
	}

	aesKey := deriveHybridEnvelopeKey(xSecret, mlSecret, env.X25519Ephemeral, priv.x25519.PublicKey().Bytes(), env.MLKEMCiphertext)
	defer clear(aesKey[:])
	defer clear(xSecret)
	defer clear(mlSecret)

	block, err := aes.NewCipher(aesKey[:])
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(env.Nonce) != gcm.NonceSize() {
		return nil, errors.New("pqc envelope: invalid nonce size")
	}
	pt, err := gcm.Open(nil, env.Nonce, env.Ciphertext, envelopeAAD(aad, env.X25519Ephemeral, env.MLKEMCiphertext))
	if err != nil {
		return nil, fmt.Errorf("pqc envelope: authentication failed: %w", err)
	}
	return pt, nil
}

// deriveHybridEnvelopeKey binds both classical X25519 and post-quantum ML-KEM-768 shared secrets
// together with the public transcripts via SHA3-256 (NIST SP 800-56C hybrid KDF combiner).
func deriveHybridEnvelopeKey(xSecret, mlSecret, ephemPub, recipPub, mlCT []byte) [32]byte {
	h := sha3.New256()
	_, _ = h.Write([]byte(hybridEnvelopeDomain))
	_, _ = h.Write([]byte{0})
	_, _ = h.Write(xSecret)
	_, _ = h.Write(mlSecret)
	_, _ = h.Write(ephemPub)
	_, _ = h.Write(recipPub)
	_, _ = h.Write(mlCT)
	var out [32]byte
	h.Sum(out[:0])
	return out
}

func envelopeAAD(aad, ephemPub, mlCT []byte) []byte {
	out := make([]byte, 0, len(hybridEnvelopeDomain)+1+len(ephemPub)+len(mlCT)+len(aad))
	out = append(out, hybridEnvelopeDomain...)
	out = append(out, 0)
	out = append(out, ephemPub...)
	out = append(out, mlCT...)
	out = append(out, aad...)
	return out
}
