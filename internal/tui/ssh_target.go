package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

const (
	keyAltH         = "alt+h"
	targetLocalName = "local"
)

type sshTargetItem struct {
	target string
	label  string
	host   *ports.SSHHost
}

type sshTargetView struct {
	loading          bool
	selected         int
	items            []sshTargetItem
	note             string
	pendingTrustHost string
	pendingTrustFP   string
}

type sshHostsLoadedMsg struct {
	saved      []ports.SSHHost
	discovered []ports.SSHHost
	err        error
}

type sshHostTestedMsg struct {
	res ports.SSHTestResult
	err error
}

type sshHostTrustedMsg struct {
	host ports.SSHHost
	err  error
}

// TargetSelectorOpen reports whether the `alt+h` execution target overlay is open (REQ-TUI-008).
func (m *Model) TargetSelectorOpen() bool { return m.agent.sshTarget != nil }

// ExecutionTarget returns the active composer execution target ("local" or "ssh:<name>").
func (m *Model) ExecutionTarget() string {
	if strings.TrimSpace(m.agent.executionTarget) == "" {
		return targetLocalName
	}
	return m.agent.executionTarget
}

// ExecutionTargetBadge returns "[SSH: <host>]" for direct SSH targets or "" for local.
func (m *Model) ExecutionTargetBadge() string {
	t := m.ExecutionTarget()
	if strings.HasPrefix(t, "ssh:") {
		return fmt.Sprintf("[SSH: %s]", strings.TrimPrefix(t, "ssh:"))
	}
	return ""
}

func (m *Model) openTargetSelectorView() tea.Cmd {
	m.agent.trust = nil
	m.agent.providers = nil
	m.agent.traces = nil
	m.agent.models = nil
	m.agent.extensions = nil
	m.agent.usage = nil
	m.agent.contextPicker = nil
	m.agent.about = nil
	m.agent.sshTarget = &sshTargetView{
		loading: true,
		items: []sshTargetItem{
			{target: targetLocalName, label: "This Computer — Runs on this machine"},
		},
	}
	return m.loadSSHHostsCmd()
}

func (m *Model) loadSSHHostsCmd() tea.Cmd {
	mgr, ok := m.daemon.(ports.SSHHostManager)
	if !ok {
		return func() tea.Msg { return sshHostsLoadedMsg{} }
	}
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		saved, err := mgr.SSHHostList(ctx)
		if err != nil {
			return sshHostsLoadedMsg{err: err}
		}
		disc, _ := mgr.SSHHostDiscover(ctx)
		return sshHostsLoadedMsg{saved: saved, discovered: disc}
	}
}

func (m *Model) sshHostsLoaded(msg sshHostsLoadedMsg) {
	v := m.agent.sshTarget
	if v == nil {
		return
	}
	v.loading = false
	if msg.err != nil {
		v.note = oneLine(msg.err.Error())
		return
	}
	items := []sshTargetItem{
		{target: targetLocalName, label: "This Computer — Runs on this machine"},
	}
	seen := map[string]bool{}
	for _, h := range msg.saved {
		hc := h
		seen[hc.Name] = true
		items = append(items, sshTargetItem{
			target: "ssh:" + hc.Name,
			label:  fmt.Sprintf("SSH Host: %s (%s:%d · %s)", hc.Name, hc.Hostname, hc.Port, hc.State),
			host:   &hc,
		})
	}
	for _, d := range msg.discovered {
		if seen[d.Name] {
			continue
		}
		dc := d
		items = append(items, sshTargetItem{
			target: "ssh:" + dc.Name,
			label:  fmt.Sprintf("SSH Config: %s (%s:%d · import)", dc.Name, dc.Hostname, dc.Port),
			host:   &dc,
		})
	}
	v.items = items
	if v.selected >= len(v.items) {
		v.selected = 0
	}
}

func (m *Model) sshHostTested(msg sshHostTestedMsg) {
	v := m.agent.sshTarget
	if v == nil {
		return
	}
	if msg.err != nil {
		v.note = oneLine(msg.err.Error())
		return
	}
	if msg.res.UnknownHostKey && msg.res.Fingerprint != "" {
		v.pendingTrustHost = msg.res.Name
		v.pendingTrustFP = msg.res.Fingerprint
		v.note = fmt.Sprintf("TOFU: trust %s (%s)? press y to trust, n to cancel", msg.res.Name, msg.res.Fingerprint)
		return
	}
	v.note = msg.res.Message
}

func (m *Model) sshHostTrusted(msg sshHostTrustedMsg) tea.Cmd {
	v := m.agent.sshTarget
	if v != nil {
		v.pendingTrustHost = ""
		v.pendingTrustFP = ""
		if msg.err != nil {
			v.note = oneLine(msg.err.Error())
			return nil
		}
		v.note = fmt.Sprintf("trusted %s (%s)", msg.host.Name, msg.host.KnownHostFingerprint)
		m.agent.executionTarget = "ssh:" + msg.host.Name
	}
	return m.loadSSHHostsCmd()
}

func (m *Model) handleTargetSelectorKey(msg tea.KeyPressMsg) tea.Cmd {
	v := m.agent.sshTarget
	if v == nil {
		return nil
	}
	if v.pendingTrustHost != "" {
		switch msg.String() {
		case "y", "Y":
			hostName, fp := v.pendingTrustHost, v.pendingTrustFP
			mgr, ok := m.daemon.(ports.SSHHostManager)
			if !ok {
				v.pendingTrustHost, v.pendingTrustFP = "", ""
				return nil
			}
			return func() tea.Msg {
				ctx, cancel := withTimeout()
				defer cancel()
				h, err := mgr.SSHHostTrustFingerprint(ctx, hostName, fp)
				return sshHostTrustedMsg{host: h, err: err}
			}
		case "n", "N", keyEsc:
			v.pendingTrustHost, v.pendingTrustFP = "", ""
			v.note = "fingerprint trust cancelled"
		}
		return nil
	}

	switch msg.String() {
	case keyEsc, "q", keyAltH:
		m.agent.sshTarget = nil
	case "up", "k":
		if v.selected > 0 {
			v.selected--
		}
	case "down", "j":
		if v.selected < len(v.items)-1 {
			v.selected++
		}
	case "enter":
		if v.selected >= 0 && v.selected < len(v.items) {
			it := v.items[v.selected]
			if it.host != nil && it.host.Source == "ssh_config" {
				mgr, ok := m.daemon.(ports.SSHHostManager)
				if ok {
					hc := *it.host
					m.agent.executionTarget = it.target
					m.agent.sshTarget = nil
					return func() tea.Msg {
						ctx, cancel := withTimeout()
						defer cancel()
						_, _ = mgr.SSHHostAdd(ctx, hc)
						return nil
					}
				}
			}
			m.agent.executionTarget = it.target
			m.status = "execution target: " + it.target
			m.agent.sshTarget = nil
		}
	case "t":
		if v.selected >= 0 && v.selected < len(v.items) {
			it := v.items[v.selected]
			if it.host != nil {
				mgr, ok := m.daemon.(ports.SSHHostManager)
				if ok {
					name := it.host.Name
					return func() tea.Msg {
						ctx, cancel := withTimeout()
						defer cancel()
						res, err := mgr.SSHHostTest(ctx, name)
						return sshHostTestedMsg{res: res, err: err}
					}
				}
			}
		}
	}
	return nil
}

func (m *Model) renderTargetSelectorLines(width, room int) []string {
	v := m.agent.sshTarget
	if v == nil {
		return nil
	}
	lines := []string{
		truncate("Execution Target  (enter select · t test · esc close)", width),
		truncate("Active: "+m.ExecutionTarget(), width),
		"",
	}
	if v.loading {
		lines = append(lines, "Loading SSH hosts…")
	} else {
		for i, it := range v.items {
			cursor := "  "
			if i == v.selected {
				cursor = "▸ "
			}
			activeMark := ""
			if it.target == m.ExecutionTarget() {
				activeMark = " ✓"
			}
			lines = append(lines, truncate(cursor+it.label+activeMark, width))
		}
	}
	if v.note != "" {
		lines = append(lines, "", truncate(v.note, width))
	}
	if room > 0 && len(lines) > room {
		lines = lines[:room]
	}
	return lines
}
