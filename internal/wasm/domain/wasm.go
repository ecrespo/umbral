// Package domain holds the pure-Go types, SHA-256 digest pinning, resource limits, and
// WASI confinement rules for Umbral's Phase F3c WASM plugin sandbox (DD-022, REQ-WSM-001..003).
package domain

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// Sentinel errors returned by internal/wasm.
var (
	ErrDigestMismatch = errors.New("wasm: module SHA-256 digest mismatch")
	ErrValidation     = errors.New("wasm: validation error")
	ErrTimeout        = errors.New("wasm: execution timed out")
	ErrMemoryLimit    = errors.New("wasm: memory limit exceeded")
)

// Default and maximum sandbox resource limits (REQ-WSM-001).
const (
	DefaultMaxMemoryPages uint32        = 256 // 16 MiB (64 KiB/page)
	MaxAllowedMemoryPages uint32        = 4096
	DefaultTimeout        time.Duration = 5 * time.Second
	MaxAllowedTimeout     time.Duration = 60 * time.Second
	DefaultMaxOutputBytes int           = 1 << 20 // 1 MiB
)

// Limits bounds memory, wall-clock execution time, and captured output for one WASM invocation.
type Limits struct {
	MaxMemoryPages uint32
	Timeout        time.Duration
	MaxOutputBytes int
}

// Normalize fills defaults and validates resource ceilings.
func (l Limits) Normalize() (Limits, error) {
	if l.MaxMemoryPages == 0 {
		l.MaxMemoryPages = DefaultMaxMemoryPages
	}
	if l.MaxMemoryPages > MaxAllowedMemoryPages {
		return l, fmt.Errorf("%w: max_memory_pages %d exceeds %d", ErrValidation, l.MaxMemoryPages, MaxAllowedMemoryPages)
	}
	if l.Timeout == 0 {
		l.Timeout = DefaultTimeout
	}
	if l.Timeout < 0 || l.Timeout > MaxAllowedTimeout {
		return l, fmt.Errorf("%w: timeout %s out of range (0..%s)", ErrValidation, l.Timeout, MaxAllowedTimeout)
	}
	if l.MaxOutputBytes == 0 {
		l.MaxOutputBytes = DefaultMaxOutputBytes
	}
	if l.MaxOutputBytes < 0 || l.MaxOutputBytes > 8<<20 {
		return l, fmt.Errorf("%w: max_output_bytes out of range", ErrValidation)
	}
	return l, nil
}

// Mount grants a WASM module capability-scoped access to one host directory (REQ-WSM-002).
type Mount struct {
	HostPath  string
	GuestPath string
	ReadOnly  bool
}

// Validate enforces explicit, non-root directory mounts.
func (m Mount) Validate() error {
	hp := filepath.Clean(strings.TrimSpace(m.HostPath))
	if !filepath.IsAbs(hp) || hp == string(filepath.Separator) {
		return fmt.Errorf("%w: mount host_path %q must be a non-root absolute directory", ErrValidation, m.HostPath)
	}
	gp := strings.TrimSpace(m.GuestPath)
	if gp == "" || !strings.HasPrefix(gp, "/") {
		return fmt.Errorf("%w: mount guest_path %q must start with '/'", ErrValidation, m.GuestPath)
	}
	return nil
}

// ModuleSpec describes a SHA-256 pinned WASM plugin module and its sandbox configuration.
type ModuleSpec struct {
	PluginName     string
	ToolName       string
	WASMBytes      []byte
	ExpectedSHA256 string
	Mounts         []Mount
	Limits         Limits
}

// Validate checks digest presence, mount safety, and resource bounds.
func (s ModuleSpec) Validate() (ModuleSpec, error) {
	if len(s.WASMBytes) == 0 {
		return s, fmt.Errorf("%w: empty wasm module bytes", ErrValidation)
	}
	if err := VerifyDigest(s.WASMBytes, s.ExpectedSHA256); err != nil {
		return s, err
	}
	norm, err := s.Limits.Normalize()
	if err != nil {
		return s, err
	}
	s.Limits = norm
	for _, m := range s.Mounts {
		if err := m.Validate(); err != nil {
			return s, err
		}
	}
	return s, nil
}

// Digest computes the lowercase hex SHA-256 digest of wasmBytes.
func Digest(wasmBytes []byte) string {
	sum := sha256.Sum256(wasmBytes)
	return hex.EncodeToString(sum[:])
}

// VerifyDigest checks that wasmBytes matches expectedHex in constant time (REQ-WSM-002).
func VerifyDigest(wasmBytes []byte, expectedHex string) error {
	want := strings.ToLower(strings.TrimSpace(expectedHex))
	if len(want) != 64 {
		return fmt.Errorf("%w: expected 64-char hex sha256", ErrDigestMismatch)
	}
	got := Digest(wasmBytes)
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return fmt.Errorf("%w: got %s, want %s", ErrDigestMismatch, got, want)
	}
	return nil
}

// Invocation carries stdin JSON input and explicit allowlisted env vars into one WASM run.
type Invocation struct {
	Input []byte
	Args  []string
	Env   map[string]string
}

// Output captures bounded stdout/stderr and WASI exit code from one WASM run.
type Output struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode uint32
}
