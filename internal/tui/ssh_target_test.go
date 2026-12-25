package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

type sshFakeDaemon struct {
	*fakeDaemon
	saved      []ports.SSHHost
	discovered []ports.SSHHost
	trustedFP  string
}

func (d *sshFakeDaemon) SSHHostList(_ context.Context) ([]ports.SSHHost, error) {
	return append([]ports.SSHHost(nil), d.saved...), nil
}

func (d *sshFakeDaemon) SSHHostDiscover(_ context.Context) ([]ports.SSHHost, error) {
	return append([]ports.SSHHost(nil), d.discovered...), nil
}

func (d *sshFakeDaemon) SSHHostAdd(_ context.Context, host ports.SSHHost) (ports.SSHHost, error) {
	host.Source = "saved"
	d.saved = append(d.saved, host)
	return host, nil
}

func (d *sshFakeDaemon) SSHHostTest(_ context.Context, name string) (ports.SSHTestResult, error) {
	if d.trustedFP == "" {
		return ports.SSHTestResult{
			Name:           name,
			OK:             false,
			Fingerprint:    "SHA256:0123456789abcdef0123456789abcdef0123456789a",
			UnknownHostKey: true,
			Message:        "unknown host key",
		}, nil
	}
	return ports.SSHTestResult{Name: name, OK: true, Fingerprint: d.trustedFP, Message: "connected"}, nil
}

func (d *sshFakeDaemon) SSHHostTrustFingerprint(_ context.Context, name, fp string) (ports.SSHHost, error) {
	d.trustedFP = fp
	return ports.SSHHost{Name: name, KnownHostFingerprint: fp}, nil
}

func TestTUIExecutionTargetSelectorAndSSHBadge_REQ_TUI_008(t *testing.T) {
	t.Parallel()
	fd := newFakeDaemon()
	sfd := &sshFakeDaemon{
		fakeDaemon: fd,
		saved: []ports.SSHHost{
			{Name: "prod-api", Hostname: "10.0.1.5", Port: 22, Username: "deploy", State: "disconnected", Source: "saved"},
		},
		discovered: []ports.SSHHost{
			{Name: "cfg-box", Hostname: "10.0.1.9", Port: 22, Source: "ssh_config"},
		},
	}

	m := New(sfd, func(size sessdomain.Size) (ports.Screen, error) {
		return &fakeScreen{size: size}, nil
	})
	m.width, m.height = 120, 40
	m.agent.open = true
	m.agent.mode = true

	// 1. Open execution target selector via alt+h.
	cmd := m.handleAgentKey(tea.KeyPressMsg{Code: 'h', Mod: tea.ModAlt})
	if !m.TargetSelectorOpen() {
		t.Fatal("expected alt+h to open target selector overlay")
	}
	if cmd != nil {
		if msg := cmd(); msg != nil {
			if loaded, ok := msg.(sshHostsLoadedMsg); ok {
				m.sshHostsLoaded(loaded)
			}
		}
	}

	// 2. Render shows This Computer, saved SSH host, and discovered ~/.ssh/config host.
	rendered := strings.Join(m.renderTargetSelectorLines(100, 20), "\n")
	if !strings.Contains(rendered, "This Computer") || !strings.Contains(rendered, "prod-api") || !strings.Contains(rendered, "cfg-box") {
		t.Fatalf("rendered target selector missing expected items:\n%s", rendered)
	}

	// 3. Move down to prod-api, press 't' to trigger TOFU prompt, press 'y' to trust and select!
	_ = m.handleTargetSelectorKey(tea.KeyPressMsg{Code: tea.KeyDown})
	testCmd := m.handleTargetSelectorKey(tea.KeyPressMsg{Code: 't', Text: "t"})
	if testCmd == nil {
		t.Fatal("expected test command")
	}
	if msg, ok := testCmd().(sshHostTestedMsg); ok {
		m.sshHostTested(msg)
	}
	if m.agent.sshTarget.pendingTrustHost != "prod-api" {
		t.Fatalf("expected TOFU pending trust for prod-api, got %+v", m.agent.sshTarget)
	}
	trustCmd := m.handleTargetSelectorKey(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if trustCmd == nil {
		t.Fatal("expected trust command")
	}
	if msg, ok := trustCmd().(sshHostTrustedMsg); ok {
		_ = m.sshHostTrusted(msg)
	}
	if m.ExecutionTarget() != "ssh:prod-api" || m.ExecutionTargetBadge() != "[SSH: prod-api]" {
		t.Fatalf("after trust: target=%q badge=%q", m.ExecutionTarget(), m.ExecutionTargetBadge())
	}

	// 4. Close overlay and verify composer renders [SSH: prod-api] badge.
	_ = m.handleTargetSelectorKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.TargetSelectorOpen() {
		t.Fatal("expected Esc to close target selector")
	}
	panelView := strings.Join(m.renderAgentPanel(24), "\n")
	if !strings.Contains(panelView, "[SSH: prod-api]") {
		t.Fatalf("expected agent panel composer to render [SSH: prod-api] badge:\n%s", panelView)
	}

	// 5. Approval prompt also displays [SSH: prod-api] badge clearly (with SQLite-safe Reason enum).
	m.agent.approvals = []ports.Approval{{
		ID: "apr_1", ThreadID: m.agent.threadID, Tool: "run_command", Risk: "exec",
		Reason: "policy", Summary: "[SSH: prod-api] systemctl status api",
	}}
	aprView := strings.Join(m.renderAgentPanel(24), "\n")
	if !strings.Contains(aprView, "[SSH: prod-api] approve run_command") {
		t.Fatalf("expected approval prompt to display [SSH: prod-api] badge:\n%s", aprView)
	}
}
