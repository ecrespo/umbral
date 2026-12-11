package domain

import (
	"fmt"
	"strings"
)

const (
	// ForwardStateActive means the local loopback listener is accepting connections.
	ForwardStateActive = "active"
	// ForwardStateClosed means the forward was removed or torn down on disconnect/shutdown.
	ForwardStateClosed = "closed"
	// DefaultForwardRemoteHost is the loopback target used when remote_host is omitted.
	DefaultForwardRemoteHost = "127.0.0.1"
)

// Forward represents one active or closed localhost-only SSH TCP port forward (REQ-RMT-011, DD-036).
type Forward struct {
	ID         string
	Host       string
	LocalAddr  string
	RemoteHost string
	RemotePort int
	State      string
	CreatedAt  int64
}

// ForwardParams is the input to `ssh.forward.add` (API §5.59).
type ForwardParams struct {
	Host       string
	RemotePort int
	RemoteHost string
	LocalPort  int
}

// ValidateForwardParams validates and normalizes SSH port-forward parameters (REQ-RMT-011).
//
// Security invariant: RemoteHost is strictly restricted to loopback (`127.0.0.1`, `localhost`,
// `::1`) so tunnels cannot pivot through an SSH host to arbitrary external or LAN targets.
func ValidateForwardParams(p ForwardParams) (ForwardParams, error) {
	host := strings.TrimSpace(strings.ToLower(p.Host))
	if err := ValidateName(host); err != nil {
		return ForwardParams{}, err
	}
	if p.RemotePort < 1 || p.RemotePort > 65535 {
		return ForwardParams{}, fmt.Errorf("%w: remote_port must be 1..65535", ErrValidation)
	}
	if p.LocalPort < 0 || p.LocalPort > 65535 {
		return ForwardParams{}, fmt.Errorf("%w: local_port must be 0..65535", ErrValidation)
	}
	remoteHost := strings.TrimSpace(strings.ToLower(p.RemoteHost))
	if remoteHost == "" {
		remoteHost = DefaultForwardRemoteHost
	}
	switch remoteHost {
	case "127.0.0.1", "localhost", "::1":
	default:
		return ForwardParams{}, fmt.Errorf("%w: remote_host %q must be loopback (127.0.0.1, localhost, or ::1)", ErrValidation, p.RemoteHost)
	}
	return ForwardParams{
		Host:       host,
		RemotePort: p.RemotePort,
		RemoteHost: remoteHost,
		LocalPort:  p.LocalPort,
	}, nil
}
