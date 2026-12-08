package winjob

import (
	"errors"
	"runtime"
	"testing"

	"github.com/ecrespo/umbral/internal/sandbox/domain"
)

// TestWindowsSandboxAdapterStatusAndLimits_REQ_SBX_012 verifies DefaultLimits, honest
// OS-aware Status reporting (enforcing + winjob + Network=false on Windows; unavailable +
// unsupported_os elsewhere), fail-closed refusal of network profiles, and helper argv wrapping.
func TestWindowsSandboxAdapterStatusAndLimits_REQ_SBX_012(t *testing.T) {
	lim := DefaultLimits()
	if lim.MaxProcesses == 0 || lim.MaxMemoryBytes == 0 || !lim.KillOnClose || !lim.RestrictUI {
		t.Fatalf("unexpected default limits: %+v", lim)
	}

	sb := New("/path/to/umbrald")
	st := sb.Status()
	if runtime.GOOS == "windows" {
		if st.State != domain.StateEnforcing || st.Mechanism != Mechanism || st.Network {
			t.Fatalf("windows status = %+v, want enforcing/winjob/network=false", st)
		}
	} else {
		if st.State != domain.StateUnavailable || st.Reason != domain.ReasonUnsupportedOS || st.Network {
			t.Fatalf("non-windows status = %+v, want unavailable/unsupported_os", st)
		}
	}

	// Empty argv is rejected.
	if _, err := sb.Command(domain.Profile{}, nil); err == nil {
		t.Fatal("expected error for empty argv")
	}

	// Network profile is always refused fail-closed because winjob does not enforce TCP ports.
	if _, err := sb.Command(domain.Profile{Net: &domain.Net{Connect: []uint16{8080}}}, []string{"cmd.exe"}); !errors.Is(err, domain.ErrNoNetwork) {
		t.Fatalf("expected ErrNoNetwork, got %v", err)
	}

	// Simulated enforcing adapter wraps argv cleanly through HelperFlag.
	enforcing := &Sandbox{
		helper: "C:\\Program Files\\Umbral\\umbrald.exe",
		status: domain.Status{State: domain.StateEnforcing, Mechanism: Mechanism, Network: false},
	}
	dir := t.TempDir()
	wrapped, err := enforcing.Command(domain.Profile{Write: []string{dir}}, []string{"cmd.exe", "/C", "echo ok"})
	if err != nil {
		t.Fatalf("Command: %v", err)
	}
	if len(wrapped) != 7 || wrapped[0] != enforcing.helper || wrapped[1] != HelperFlag || wrapped[3] != "--" || wrapped[4] != "cmd.exe" {
		t.Fatalf("unexpected wrapped argv: %v", wrapped)
	}
	decoded, err := domain.Decode(wrapped[2])
	if err != nil || len(decoded.Write) != 1 || decoded.Write[0] != dir {
		t.Fatalf("decoded profile = (%+v, %v), want Write=[%s]", decoded, err, dir)
	}
}
