// Package winjob implements Windows process isolation for Umbral's sandbox port using
// Windows Job Objects (process count caps, memory caps, KILL_ON_JOB_CLOSE, and
// JOB_OBJECT_UILIMIT_ALL UI isolation) with honest `system.status` disclosure
// (REQ-SBX-003, REQ-SBX-012, DD-027).
package winjob

import (
	"errors"
	"fmt"

	"github.com/ecrespo/umbral/internal/sandbox/domain"
	"github.com/ecrespo/umbral/internal/sandbox/ports"
)

// Mechanism is what `system.status` reports on Windows when winjob enforces.
const Mechanism = "winjob"

// HelperFlag is the flag `umbrald` recognizes at startup to confine itself in a Windows Job
// Object before spawning the target command.
const HelperFlag = "--winjob-exec"

// Limits configures resource and UI isolation applied to the Windows Job Object.
type Limits struct {
	MaxProcesses   uint32
	MaxMemoryBytes uint64
	KillOnClose    bool
	RestrictUI     bool
}

// DefaultLimits returns conservative process and UI confinement limits for sandboxed Windows commands.
func DefaultLimits() Limits {
	return Limits{
		MaxProcesses:   64,
		MaxMemoryBytes: 2 << 30, // 2 GiB per job
		KillOnClose:    true,
		RestrictUI:     true,
	}
}

// Sandbox is the Windows Job Object adapter of sandbox/ports.Sandbox.
type Sandbox struct {
	helper string
	status domain.Status
}

var _ ports.Sandbox = (*Sandbox)(nil)

// New probes Windows Job Object availability once and returns a Sandbox adapter.
func New(helper string) *Sandbox {
	return &Sandbox{
		helper: helper,
		status: probe(helper),
	}
}

// Status reports the sandbox's honest enforcement state on this operating system.
// Network is always false because Windows Job Objects do not mediate TCP ports; profiles that
// require network confinement are refused fail-closed with domain.ErrNoNetwork.
func (s *Sandbox) Status() domain.Status { return s.status }

// Command wraps argv with the daemon's winjob helper when enforcing, or returns argv unchanged
// when unavailable (refusing network profiles fail-closed).
func (s *Sandbox) Command(p domain.Profile, argv []string) ([]string, error) {
	if len(argv) == 0 {
		return nil, errors.New("sandbox: no command to confine")
	}
	if p.Net != nil {
		return nil, domain.ErrNoNetwork
	}
	if !s.status.Enforcing() {
		return argv, nil
	}
	if err := p.Validate(); err != nil {
		return nil, err
	}
	encoded, err := p.Encode()
	if err != nil {
		return nil, fmt.Errorf("sandbox: encode profile: %w", err)
	}
	out := make([]string, 0, 4+len(argv))
	out = append(out, s.helper, HelperFlag, encoded, "--")
	out = append(out, argv...)
	return out, nil
}
