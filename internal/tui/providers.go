package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

// providerOAuthPollInterval controls how often the TUI polls auth.oauth.status while an
// OAuth login flow is in progress (REQ-TUI-005).
var providerOAuthPollInterval = 300 * time.Millisecond

const (
	tuiProviderKindKeyring = "keyring"
	tuiProviderKindOAuth   = "oauth"

	tuiOAuthCompleted = "completed"
	tuiOAuthFailed    = "failed"
	tuiOAuthCancelled = "cancelled"
)

// providersView is the Providers & Auth overlay inside the agent panel (alt+p, REQ-TUI-005).
type providersView struct {
	items      []ports.ProviderAuth
	selected   int
	loading    bool
	note       string
	keyMode    bool
	keyBuf     []rune
	activeFlow *ports.OAuthFlow
	tests      map[string]ports.ProviderTestResult
}

type (
	providersLoadedMsg struct {
		items []ports.ProviderAuth
		err   error
	}
	providerOpDoneMsg struct {
		label string
		err   error
	}
	providerOAuthStartedMsg struct {
		flow ports.OAuthFlow
		err  error
	}
	providerOAuthTickMsg struct {
		flowID string
	}
	providerOAuthPolledMsg struct {
		flow ports.OAuthFlow
		err  error
	}
	providerTestedMsg struct {
		result ports.ProviderTestResult
		err    error
	}
)

// ProvidersViewOpen reports whether the TUI Providers & Auth view is currently open.
func (m *Model) ProvidersViewOpen() bool { return m.agent.providers != nil }

func (m *Model) openProvidersView() tea.Cmd {
	m.agent.trust = nil
	m.agent.models = nil
	m.agent.usage = nil
	m.agent.about = nil
	m.agent.traces = nil
	m.agent.extensions = nil
	m.agent.providers = &providersView{
		loading: true,
		tests:   map[string]ports.ProviderTestResult{},
	}
	return m.loadProvidersCmd()
}

func (m *Model) closeProvidersView() {
	if p := m.agent.providers; p != nil {
		clear(p.keyBuf)
		p.keyBuf = nil
	}
	m.agent.providers = nil
}

func (m *Model) loadProvidersCmd() tea.Cmd {
	daemon := m.daemon
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		items, err := daemon.AuthStatus(ctx)
		return providersLoadedMsg{items: items, err: err}
	}
}

func (m *Model) providersLoaded(msg providersLoadedMsg) {
	p := m.agent.providers
	if p == nil {
		return
	}
	p.loading = false
	if msg.err != nil {
		p.note = "auth status failed: " + oneLine(msg.err.Error())
		return
	}
	p.items = msg.items
	if p.selected >= len(p.items) {
		p.selected = max(len(p.items)-1, 0)
	}
}

func (m *Model) currentProvider() (ports.ProviderAuth, bool) {
	p := m.agent.providers
	if p == nil || len(p.items) == 0 || p.selected < 0 || p.selected >= len(p.items) {
		return ports.ProviderAuth{}, false
	}
	return p.items[p.selected], true
}

func (m *Model) handleProvidersKey(msg tea.KeyPressMsg) tea.Cmd {
	p := m.agent.providers
	if p == nil {
		return nil
	}
	key := msg.String()

	if p.keyMode {
		return m.handleProviderKeyEntry(msg)
	}

	switch key {
	case keyEsc, keyAltP:
		m.closeProvidersView()
		return nil
	case keyUp:
		if p.selected > 0 {
			p.selected--
		}
		return nil
	case keyDown:
		if p.selected < len(p.items)-1 {
			p.selected++
		}
		return nil
	case "k":
		cur, ok := m.currentProvider()
		if !ok {
			return nil
		}
		if cur.Kind != tuiProviderKindKeyring {
			p.note = cur.ProviderID + " does not use a keyring API key"
			return nil
		}
		p.keyMode = true
		clear(p.keyBuf)
		p.keyBuf = nil
		p.note = "enter API key for " + oneLine(cur.ProviderID) + " (enter=save, esc=cancel)"
		return nil
	case "l":
		cur, ok := m.currentProvider()
		if !ok {
			return nil
		}
		if cur.Kind != tuiProviderKindOAuth {
			p.note = cur.ProviderID + " does not use OAuth (use k for API key)"
			return nil
		}
		p.note = "starting OAuth login for " + oneLine(cur.ProviderID) + "..."
		return m.startProviderOAuthCmd(cur.ProviderID)
	case "c":
		if p.activeFlow == nil {
			return nil
		}
		flowID := p.activeFlow.FlowID
		p.activeFlow = nil
		p.note = "cancelling OAuth login..."
		return m.cancelProviderOAuthCmd(flowID)
	case "m":
		if cur, ok := m.currentProvider(); ok {
			return m.openModelsView(cur.ProviderID)
		}
		return m.openModelsView("")
	case "t":
		cur, ok := m.currentProvider()
		if !ok {
			return nil
		}
		p.note = "testing " + oneLine(cur.ProviderID) + "..."
		return m.testProviderCmd(cur.ProviderID)
	case "d":
		cur, ok := m.currentProvider()
		if !ok {
			return nil
		}
		if cur.Kind == tuiProviderKindOAuth {
			p.note = "logging out " + oneLine(cur.ProviderID) + "..."
			return m.logoutProviderCmd(cur.ProviderID)
		}
		if cur.Kind == tuiProviderKindKeyring {
			p.note = "removing API key for " + oneLine(cur.ProviderID) + "..."
			return m.deleteProviderKeyCmd(cur.ProviderID)
		}
		p.note = cur.ProviderID + " has no stored credential to remove"
		return nil
	case "r":
		p.note = "reloading configuration..."
		return m.reloadConfigCmd()
	}
	return nil
}

func (m *Model) handleProviderKeyEntry(msg tea.KeyPressMsg) tea.Cmd {
	p := m.agent.providers
	if p == nil {
		return nil
	}
	switch msg.String() {
	case keyEsc:
		clear(p.keyBuf)
		p.keyBuf = nil
		p.keyMode = false
		p.note = "cancelled API key entry"
		return nil
	case keyBackspace:
		if n := len(p.keyBuf); n > 0 {
			p.keyBuf[n-1] = 0
			p.keyBuf = p.keyBuf[:n-1]
		}
		return nil
	case keyEnter:
		secret := strings.TrimSpace(string(p.keyBuf))
		clear(p.keyBuf)
		p.keyBuf = nil
		p.keyMode = false
		if secret == "" {
			p.note = "API key must not be empty"
			return nil
		}
		cur, ok := m.currentProvider()
		if !ok {
			return nil
		}
		p.note = "saving API key for " + oneLine(cur.ProviderID) + "..."
		return m.setProviderKeyCmd(cur.ProviderID, secret)
	default:
		if text := tea.Key(msg).Text; text != "" {
			for _, r := range text {
				if r >= ' ' && r != 0x7f {
					p.keyBuf = append(p.keyBuf, r)
				}
			}
		}
		return nil
	}
}

func (m *Model) setProviderKeyCmd(providerID, secret string) tea.Cmd {
	daemon := m.daemon
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := daemon.SetProviderKey(ctx, providerID, secret)
		return providerOpDoneMsg{label: "stored API key for " + oneLine(providerID), err: err}
	}
}

func (m *Model) deleteProviderKeyCmd(providerID string) tea.Cmd {
	daemon := m.daemon
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := daemon.DeleteProviderKey(ctx, providerID)
		return providerOpDoneMsg{label: "removed API key for " + oneLine(providerID), err: err}
	}
}

func (m *Model) logoutProviderCmd(providerID string) tea.Cmd {
	daemon := m.daemon
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := daemon.LogoutProvider(ctx, providerID)
		return providerOpDoneMsg{label: "logged out " + oneLine(providerID), err: err}
	}
}

func (m *Model) cancelProviderOAuthCmd(flowID string) tea.Cmd {
	daemon := m.daemon
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := daemon.CancelOAuth(ctx, flowID)
		return providerOpDoneMsg{label: "cancelled OAuth login", err: err}
	}
}

func (m *Model) reloadConfigCmd() tea.Cmd {
	daemon := m.daemon
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		err := daemon.ReloadConfig(ctx)
		return providerOpDoneMsg{label: "configuration reloaded", err: err}
	}
}

func (m *Model) testProviderCmd(providerID string) tea.Cmd {
	daemon := m.daemon
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		res, err := daemon.TestProvider(ctx, providerID)
		return providerTestedMsg{result: res, err: err}
	}
}

func (m *Model) startProviderOAuthCmd(providerID string) tea.Cmd {
	daemon := m.daemon
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		flow, err := daemon.StartOAuth(ctx, providerID)
		return providerOAuthStartedMsg{flow: flow, err: err}
	}
}

func (m *Model) pollProviderOAuthCmd(flowID string) tea.Cmd {
	p := m.agent.providers
	if p == nil || p.activeFlow == nil || p.activeFlow.FlowID != flowID {
		return nil
	}
	daemon := m.daemon
	return func() tea.Msg {
		ctx, cancel := withTimeout()
		defer cancel()
		flow, err := daemon.OAuthStatus(ctx, flowID)
		return providerOAuthPolledMsg{flow: flow, err: err}
	}
}

func scheduleProviderOAuthPoll(flowID string) tea.Cmd {
	d := providerOAuthPollInterval
	if d <= 0 {
		d = 300 * time.Millisecond
	}
	return tea.Tick(d, func(time.Time) tea.Msg {
		return providerOAuthTickMsg{flowID: flowID}
	})
}

func (m *Model) providerOpDone(msg providerOpDoneMsg) tea.Cmd {
	p := m.agent.providers
	if p == nil {
		return nil
	}
	if msg.err != nil {
		p.note = "failed: " + oneLine(msg.err.Error())
		return nil
	}
	p.note = msg.label
	return m.loadProvidersCmd()
}

func (m *Model) providerOAuthStarted(msg providerOAuthStartedMsg) tea.Cmd {
	p := m.agent.providers
	if p == nil {
		return nil
	}
	if msg.err != nil {
		p.note = "OAuth failed: " + oneLine(msg.err.Error())
		return nil
	}
	flow := msg.flow
	p.activeFlow = &flow
	p.note = "OAuth login pending (press c to cancel)"
	if flow.State == tuiOAuthCompleted {
		p.activeFlow = nil
		p.note = "signed in to " + oneLine(flow.ProviderID)
		return m.loadProvidersCmd()
	}
	return scheduleProviderOAuthPoll(flow.FlowID)
}

func (m *Model) providerOAuthPolled(msg providerOAuthPolledMsg) tea.Cmd {
	p := m.agent.providers
	if p == nil || p.activeFlow == nil {
		return nil
	}
	if msg.err != nil {
		p.activeFlow = nil
		p.note = "OAuth poll failed: " + oneLine(msg.err.Error())
		return nil
	}
	flow := msg.flow
	switch flow.State {
	case tuiOAuthCompleted:
		p.activeFlow = nil
		p.note = "signed in to " + oneLine(flow.ProviderID)
		return m.loadProvidersCmd()
	case tuiOAuthFailed:
		p.activeFlow = nil
		p.note = "OAuth failed: " + oneLine(flow.Error)
		return nil
	case tuiOAuthCancelled:
		p.activeFlow = nil
		p.note = "OAuth login cancelled"
		return nil
	default:
		p.activeFlow = &flow
		return scheduleProviderOAuthPoll(flow.FlowID)
	}
}

func (m *Model) providerTested(msg providerTestedMsg) {
	p := m.agent.providers
	if p == nil {
		return
	}
	if msg.err != nil {
		p.note = "test failed: " + oneLine(msg.err.Error())
		return
	}
	p.tests[msg.result.ProviderID] = msg.result
	if msg.result.OK {
		p.note = fmt.Sprintf("%s OK (%d models, %d ms)", oneLine(msg.result.ProviderID), msg.result.ModelsCount, msg.result.LatencyMs)
	} else {
		p.note = fmt.Sprintf("%s failed: %s", oneLine(msg.result.ProviderID), oneLine(msg.result.Error))
	}
}

func (m *Model) renderProvidersLines(width, room int) []string {
	p := m.agent.providers
	if p == nil || room <= 0 {
		return nil
	}
	lines := []string{
		truncate("Providers & Auth  [k:key l:oauth m:models t:test d:logout r:reload esc:close]", width),
	}
	if p.loading {
		lines = append(lines, truncate("loading providers...", width))
	} else if len(p.items) == 0 {
		lines = append(lines, truncate("no providers configured in models.toml", width))
	} else {
		for i, item := range p.items {
			cursor := "  "
			if i == p.selected {
				cursor = "> "
			}
			state := "unauth"
			if item.Authenticated {
				state = "auth"
			}
			row := fmt.Sprintf("%s%s (%s/%s) [%s]", cursor, oneLine(item.ProviderID), oneLine(item.Type), oneLine(item.Kind), state)
			if item.Reason != "" {
				row += " " + oneLine(item.Reason)
			} else if item.ExpiresAtMs > 0 {
				row += " exp " + time.UnixMilli(item.ExpiresAtMs).UTC().Format("15:04Z")
			}
			lines = append(lines, truncate(row, width))
			if res, ok := p.tests[item.ProviderID]; ok {
				if res.OK {
					lines = append(lines, truncate(fmt.Sprintf("   test: OK (%d models, %d ms)", res.ModelsCount, res.LatencyMs), width))
				} else {
					lines = append(lines, truncate("   test: FAIL "+oneLine(res.Error), width))
				}
			}
		}
	}

	if p.keyMode {
		masked := strings.Repeat("*", len(p.keyBuf))
		lines = append(lines, truncate("API key: "+masked+"_", width))
	}

	if p.activeFlow != nil {
		f := p.activeFlow
		lines = append(lines, truncate(fmt.Sprintf("OAuth (%s): %s  [c:cancel]", oneLine(f.Flow), oneLine(f.State)), width))
		if f.UserCode != "" {
			lines = append(lines, truncate("Code: "+oneLine(f.UserCode), width))
		}
		if f.VerificationURI != "" {
			lines = append(lines, wrap("Open: "+sanitize(f.VerificationURI), width)...)
		} else if f.AuthURL != "" {
			lines = append(lines, wrap("Open: "+sanitize(f.AuthURL), width)...)
		}
	}

	if p.note != "" {
		lines = append(lines, wrap("— "+sanitize(p.note), width)...)
	}

	if len(lines) > room {
		lines = lines[:room]
	}
	return lines
}
