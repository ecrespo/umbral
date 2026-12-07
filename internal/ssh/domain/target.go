// Package domain holds the pure types and validation rules for direct SSH hosts and
// transport-agnostic execution targets (DD-032, REQ-RMT-004..009). It imports nothing outside
// the standard library (Art. 3).
package domain

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
)

// TargetKind identifies where sessions and agent tool calls execute. It is an open string type
// so future targets (such as mobile_bridge or container) can be introduced without breaking
// existing wire contracts (REQ-RMT-009, DD-032).
type TargetKind string

// Execution target kinds supported by ExecutionTarget (DD-032, REQ-RMT-009).
const (
	TargetLocal        TargetKind = "local"
	TargetSSHDirect    TargetKind = "ssh_direct"
	TargetRemoteDaemon TargetKind = "remote_daemon"
)

// ExecutionTarget is the transport-agnostic value object persisted on threads and sessions
// (`local` or `ssh:<name>`).
type ExecutionTarget struct {
	Kind     TargetKind
	HostName string
	Raw      string
}

// LocalTarget returns the default local execution target ("This Computer").
func LocalTarget() ExecutionTarget {
	return ExecutionTarget{Kind: TargetLocal, Raw: string(TargetLocal)}
}

// ParseExecutionTarget parses a persisted or wire execution target string (`""`, `"local"`,
// `"ssh:<name>"`, or `"remote:<name>"`).
func ParseExecutionTarget(raw string) (ExecutionTarget, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == string(TargetLocal) {
		return LocalTarget(), nil
	}
	if strings.HasPrefix(trimmed, "ssh:") {
		name := strings.TrimPrefix(trimmed, "ssh:")
		if err := ValidateName(name); err != nil {
			return ExecutionTarget{}, err
		}
		return ExecutionTarget{
			Kind:     TargetSSHDirect,
			HostName: name,
			Raw:      "ssh:" + name,
		}, nil
	}
	if strings.HasPrefix(trimmed, "remote:") {
		name := strings.TrimPrefix(trimmed, "remote:")
		if err := ValidateName(name); err != nil {
			return ExecutionTarget{}, err
		}
		return ExecutionTarget{
			Kind:     TargetRemoteDaemon,
			HostName: name,
			Raw:      "remote:" + name,
		}, nil
	}
	return ExecutionTarget{}, fmt.Errorf("%w: unsupported execution_target %q (expected 'local' or 'ssh:<name>')", ErrValidation, raw)
}

// IsLocal reports whether execution stays on this computer.
func (t ExecutionTarget) IsLocal() bool {
	return t.Kind == "" || t.Kind == TargetLocal
}

// IsSSHDirect reports whether execution targets an agentless direct SSH host.
func (t ExecutionTarget) IsSSHDirect() bool {
	return t.Kind == TargetSSHDirect && t.HostName != ""
}

// String returns the canonical wire/DB representation ("local", "ssh:<name>", or "remote:<name>").
func (t ExecutionTarget) String() string {
	switch t.Kind {
	case TargetSSHDirect:
		if t.HostName != "" {
			return "ssh:" + t.HostName
		}
	case TargetRemoteDaemon:
		if t.HostName != "" {
			return "remote:" + t.HostName
		}
	}
	return string(TargetLocal)
}

// Badge returns the human-visible host badge displayed on composers and approval dialogs
// (REQ-RMT-006, REQ-RMT-008), or "" for local execution.
func (t ExecutionTarget) Badge() string {
	if t.IsSSHDirect() {
		return fmt.Sprintf("[SSH: %s]", t.HostName)
	}
	if t.Kind == TargetRemoteDaemon && t.HostName != "" {
		return fmt.Sprintf("[Remote: %s]", t.HostName)
	}
	return ""
}

// Sentinel errors returned by internal/ssh; internal/api maps them onto API §3 codes.
var (
	ErrValidation  = errors.New("ssh: invalid request")
	ErrNotFound    = errors.New("ssh: host not found")
	ErrConflict    = errors.New("ssh: host already exists")
	ErrAuthFailed  = errors.New("ssh: authentication failed")
	ErrUnavailable = errors.New("ssh: host unreachable")
)

// UnknownHostKeyError is returned when connecting to an SSH host whose public key is not yet
// present in known_hosts. Clients prompt the user to verify the SHA-256 fingerprint before
// calling ssh.host.trust_fingerprint (REQ-RMT-004).
type UnknownHostKeyError struct {
	Host           string
	Fingerprint    string
	KeyType        string
	AuthorizedLine string
}

func (e *UnknownHostKeyError) Error() string {
	return fmt.Sprintf("ssh: unknown host key for %s (fingerprint %s); confirm trust before connecting", e.Host, e.Fingerprint)
}

// HostKeyMismatchError is returned when a remote server presents a host key that differs from
// the recorded entry in known_hosts or ssh_hosts (MITM protection, REQ-RMT-004).
type HostKeyMismatchError struct {
	Host      string
	Presented string
	Expected  string
}

func (e *HostKeyMismatchError) Error() string {
	return fmt.Sprintf("ssh: HOST KEY MISMATCH for %s (presented %s, expected %s) — refusing connection", e.Host, e.Presented, e.Expected)
}

// Host modes.
const (
	ModeDirect = "direct"
	ModeDaemon = "daemon"
)

// Host sources and live connection states.
const (
	SourceSaved     = "saved"
	SourceSSHConfig = "ssh_config"

	StateConnected    = "connected"
	StateDisconnected = "disconnected"
	StateUnknown      = "unknown"
)

// MaxNameLen caps host alias length.
const MaxNameLen = 32

var (
	namePattern        = regexp.MustCompile(`^[a-z][a-z0-9._-]*$`)
	userPattern        = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
	hostPattern        = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)
	fingerprintPattern = regexp.MustCompile(`^SHA256:[A-Za-z0-9+/=]{32,64}$`)
)

// Host represents one configured or discovered SSH host (`ssh_hosts`, migration 0019).
type Host struct {
	ID                   string
	Name                 string
	Hostname             string
	Port                 int
	Username             string
	IdentityFile         string
	RemoteCWD            string
	Mode                 string
	KnownHostFingerprint string
	CreatedAt            int64
	LastConnectedAt      int64
	Source               string
	State                string
}

// AddParams validates input for adding a direct SSH host.
type AddParams struct {
	Name         string
	Hostname     string
	Port         int
	Username     string
	IdentityFile string
	RemoteCWD    string
	Mode         string
}

// TestResult reports the outcome of testing connectivity and host-key verification for a host.
type TestResult struct {
	Name            string
	OK              bool
	Fingerprint     string
	UnknownHostKey  bool
	HostKeyMismatch bool
	Message         string
}

// ValidateName checks an SSH host alias (lowercase, starts with letter, letters/digits/._-, max 32).
func ValidateName(name string) error {
	if name == "" {
		return fmt.Errorf("%w: name is required", ErrValidation)
	}
	if len(name) > MaxNameLen || !namePattern.MatchString(name) {
		return fmt.Errorf("%w: name must be at most %d lowercase letters, digits, dots, underscores, or dashes, starting with a letter", ErrValidation, MaxNameLen)
	}
	return nil
}

// ValidateFingerprint validates an OpenSSH SHA-256 host key fingerprint ("SHA256:...").
func ValidateFingerprint(fp string) error {
	if !fingerprintPattern.MatchString(strings.TrimSpace(fp)) {
		return fmt.Errorf("%w: fingerprint must be a SHA256:<base64> host key fingerprint", ErrValidation)
	}
	return nil
}

// ValidateAdd normalizes and strictly validates AddParams (REQ-RMT-004).
// Never accepts passwords in hostnames/usernames or control characters in paths.
func ValidateAdd(p AddParams) (AddParams, error) {
	p.Name = strings.TrimSpace(strings.ToLower(p.Name))
	if err := ValidateName(p.Name); err != nil {
		return p, err
	}
	p.Hostname = strings.TrimSpace(p.Hostname)
	if p.Hostname == "" {
		return p, fmt.Errorf("%w: hostname is required", ErrValidation)
	}
	if strings.ContainsAny(p.Hostname, "@:/ \t\r\n") {
		return p, fmt.Errorf("%w: hostname must be a plain host or IP address (no credentials, scheme, or port)", ErrValidation)
	}
	if net.ParseIP(p.Hostname) == nil && !hostPattern.MatchString(p.Hostname) {
		return p, fmt.Errorf("%w: hostname %q is not a valid host name or IP", ErrValidation, p.Hostname)
	}
	if p.Port == 0 {
		p.Port = 22
	}
	if p.Port < 1 || p.Port > 65535 {
		return p, fmt.Errorf("%w: port must be between 1 and 65535", ErrValidation)
	}
	p.Username = strings.TrimSpace(p.Username)
	if p.Username != "" {
		if strings.Contains(p.Username, ":") {
			return p, fmt.Errorf("%w: username must not carry a password", ErrValidation)
		}
		if !userPattern.MatchString(p.Username) {
			return p, fmt.Errorf("%w: username %q is not a valid plain user name", ErrValidation, p.Username)
		}
	}
	p.IdentityFile = strings.TrimSpace(p.IdentityFile)
	if strings.ContainsAny(p.IdentityFile, "\x00\r\n") {
		return p, fmt.Errorf("%w: identity_file contains control characters", ErrValidation)
	}
	p.RemoteCWD = strings.TrimSpace(p.RemoteCWD)
	if strings.ContainsAny(p.RemoteCWD, "\x00\r\n") {
		return p, fmt.Errorf("%w: remote_cwd contains control characters", ErrValidation)
	}
	p.Mode = strings.TrimSpace(strings.ToLower(p.Mode))
	if p.Mode == "" {
		p.Mode = ModeDirect
	}
	if p.Mode != ModeDirect && p.Mode != ModeDaemon {
		return p, fmt.Errorf("%w: mode must be 'direct' or 'daemon'", ErrValidation)
	}
	return p, nil
}

// Address returns host:port formatted for net.Dial / known_hosts lookup.
func (h Host) Address() string {
	port := h.Port
	if port <= 0 {
		port = 22
	}
	return net.JoinHostPort(h.Hostname, fmt.Sprintf("%d", port))
}

// ShellQuote wraps s in POSIX single quotes so it reaches a remote shell safely as one token.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
