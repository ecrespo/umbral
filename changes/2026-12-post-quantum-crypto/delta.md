# Delta `2026-12-post-quantum-crypto` — Post-Quantum Hybrid Cryptography Across Umbral's Crypto Layers

- **Status:** Approved (Tech Lead request, 2026-12-05)
- **Touches:** `specs/prd/umbral-mvp.md` §6.6, `specs/technical/umbral-architecture.md` (DD-023, §5.2), `specs/tasks/umbral-hardening-tasks.md` (`T-PQC-01`…`T-PQC-04`), `.go-arch-lint.yml`
- **Target requirements:** `REQ-SEC-021`, `REQ-SEC-022`, `REQ-SEC-023`, `REQ-SEC-024`

## Context & Problem

Umbral relies on cryptography in four distinct layers:
1. **Outbound TLS transport** (model providers, OAuth endpoints, remote rule-bundle fetcher, `fetch_url`, OTLP telemetry) — vulnerable to harvest-now-decrypt-later (HNDL) if a peer or transport configuration drops hybrid post-quantum key exchange.
2. **Offline rule-bundle signing (`rulesign` & `internal/security/domain`)** — currently Ed25519-only (`DD-016`), vulnerable to a cryptographically relevant quantum computer (CRQC) via Shor's algorithm.
3. **Integrity digest pinning** (rule bundles, MCP tool listings, skills, plugins) — currently hardcoded to `sha256:` without an algorithm-agile verifier supporting NIST FIPS 202 `sha3-512:` (256-bit post-quantum collision/preimage margin).
4. **Encrypted at-rest envelopes** (key/bundle/state exports) — no hybrid post-quantum KEM envelope exists yet.

## Decisions

1. **Outbound TLS hybrid PQ preference (`REQ-SEC-021`, `T-PQC-01`):**
   - `internal/security/domain.PQCTLSConfig()` returns a `*tls.Config` enforcing `MinVersion: tls.VersionTLS12` and explicit `CurvePreferences` starting with `tls.X25519MLKEM768` (NIST FIPS 203 hybrid ML-KEM-768 + X25519), followed by classical `tls.X25519`, `tls.CurveP256`, and `tls.CurveP384` for seamless interoperability with servers that do not yet offer ML-KEM.
   - `domain.IsPostQuantumCurve(tls.CurveID) bool` identifies negotiated hybrid PQC key exchanges (`X25519MLKEM768`, `SecP256r1MLKEM768`, `SecP384r1MLKEM1024`).
   - All outbound HTTP/TLS adapters (`internal/llmgw/adapters/fantasyconv`, `internal/security/adapters/rules`, `internal/tools/adapters/builtin`, `internal/obs`) default to `domain.PQCTLSConfig()`.
2. **Hybrid `Ed25519 + ML-DSA-65` rule-bundle signatures (`REQ-SEC-022`, `T-PQC-02`):**
   - `internal/security/domain` supports both classical `Ed25519` (32-byte key, 100% backward compatible with `umbral-rules-2026a`) and hybrid `ed25519+mldsa65` (Ed25519 + NIST FIPS 204 ML-DSA-65 via pure-Go `github.com/cloudflare/circl/sign/mldsa/mldsa65`, permitted in `security-domain` under `.go-arch-lint.yml` `canUse`).
   - Hybrid public key wire encoding: `ed25519+mldsa65:<base64(ed25519_pub)>:<base64(mldsa65_pub)>`.
   - Hybrid signature entry in `.sig`: `{"fingerprint": "...", "alg": "ed25519+mldsa65", "sig": "<b64(ed25519)>", "pqc_sig": "<b64(mldsa65)>"}`.
   - **AND-combiner invariant:** verifying a hybrid key requires **both** the Ed25519 signature and the ML-DSA-65 signature (bound with domain-separation context `"umbral-rules-v1"`) to verify over the exact bundle bytes; tampering or omitting either returns `RejectInvalidSignature`.
   - `tools/rulesign` adds `rulesign keygen --pqc` and auto-detects classical vs hybrid keys on `sign` and `verify`.
3. **Algorithm-agile post-quantum digests (`REQ-SEC-023`, `T-PQC-03`):**
   - `internal/security/domain` provides `Digest(alg, data)` and constant-time `VerifyDigest(expected, data)` supporting `sha256:` (FIPS 180-4), `sha3-256:` (FIPS 202), and `sha3-512:` (FIPS 202), rejecting unknown or unprefixed formats.
   - `BundlePQCDigest(bundle)` computes the canonical `sha3-512:<hex>` digest alongside `BundleDigest`.
4. **Hybrid `X25519 + ML-KEM-768` + AES-256-GCM sealed envelope (`REQ-SEC-024`, `T-PQC-04`):**
   - Pure Go stdlib (`crypto/mlkem`, `crypto/ecdh`, `crypto/sha3`, `crypto/aes`, `crypto/cipher`) hybrid KEM envelope (`GenerateHybridKEMKey`, `SealHybrid`, `OpenHybrid`) combining X25519 and ML-KEM-768 shared secrets via SHA3-256 domain-separated KDF (`umbral-pqc-envelope-v1`) with authenticated AAD binding.
   - Any tampering with ciphertext, encapsulated keys, nonce, or AAD fails authentication cleanly.
