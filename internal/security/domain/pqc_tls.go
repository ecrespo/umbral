package domain

import "crypto/tls"

// PQCTLSConfig returns a TLS configuration enforcing TLS 1.2+ with CurvePreferences
// prioritizing NIST FIPS 203 hybrid post-quantum key exchange (X25519MLKEM768) ahead of
// classical curves for seamless interoperability (REQ-SEC-021, DD-023).
func PQCTLSConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		CurvePreferences: []tls.CurveID{
			tls.X25519MLKEM768,
			tls.X25519,
			tls.CurveP256,
			tls.CurveP384,
		},
	}
}

// IsPostQuantumCurve reports whether a negotiated TLS CurveID uses a hybrid post-quantum KEM.
func IsPostQuantumCurve(id tls.CurveID) bool {
	switch id {
	case tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.SecP384r1MLKEM1024:
		return true
	default:
		return false
	}
}
