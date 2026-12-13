package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

func TestUmbralCodeSettingsOverlayEditAndValidation_REQ_CFG_007(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	fd := &fakeSettingsDaemon{
		fakeDaemon: h.daemon,
		cfg: ports.FullConfigView{
			ConfigDir: "/tmp/umbral-cfg",
			Settings: ports.FullSettingsView{
				DesktopTheme:                 "Umbral Dark",
				DesktopLanguage:              "en",
				DefaultBudgetTokens:          200000,
				MaxConcurrentTurns:           4,
				HarnessProfile:               "balanced",
				HarnessDoomLoopThreshold:     5,
				HarnessReadOnlyParallelLimit: 4,
				IndexEnabled:                 false,
				IndexMaxFileBytes:            262144,
				IndexChunkLines:              80,
				ActiveAIPerMinute:            6,
				MaxMessageBytes:              4194304,
				RetentionRawOutputDays:       7,
				RetentionAuditDays:           90,
			},
			Models: ports.ModelsConfigView{
				Policy:           "local-first",
				Offline:          false,
				BreakerFailures:  3,
				BreakerCooldownS: 60,
				Classes:          map[string][]string{"default": {"ollama/qwen2.5-coder:7b"}},
			},
		},
	}
	h.m.daemon = fd
	h.m.agent.open = true
	h.m.agent.mode = true

	// 1. Open `/settings` via slash command.
	h.m.agent.setInput("/settings")
	if cmd := h.m.sendInput(); cmd != nil {
		h.step(cmd())
	}
	if !h.m.SettingsOverlayOpen() {
		t.Fatal("/settings did not open Settings overlay")
	}

	// 2. Switch to Models & Routing (cat 1), toggle Offline, and save live.
	_ = h.m.handleSettingsViewKey(tea.KeyPressMsg{Code: tea.KeyRight})
	_ = h.m.handleSettingsViewKey(tea.KeyPressMsg{Code: tea.KeyDown}) // router.offline
	_ = h.m.handleSettingsViewKey(tea.KeyPressMsg{Code: ' ', Text: " "})
	saveCmd := h.m.handleSettingsViewKey(tea.KeyPressMsg{Code: 's', Text: "s"})
	if saveCmd == nil {
		t.Fatal("expected save cmd on [s]")
	}
	h.step(saveCmd())
	if fd.updates != 1 || fd.lastModelsPatch == nil || fd.lastModelsPatch.Offline == nil || !*fd.lastModelsPatch.Offline {
		t.Fatalf("expected live models.toml offline=true update, got updates=%d patch=%+v", fd.updates, fd.lastModelsPatch)
	}
	rendered := strings.Join(h.m.renderSettingsViewLines(100, 30), "\n")
	if !strings.Contains(rendered, "applied live") {
		t.Fatalf("expected live apply confirmation, got:\n%s", rendered)
	}

	// 3. Switch to Agents & Harness (cat 2), test invalid budget validation, then save valid budget (restart required).
	_ = h.m.handleSettingsViewKey(tea.KeyPressMsg{Code: tea.KeyRight})
	_ = h.m.handleSettingsViewKey(tea.KeyPressMsg{Code: 'e', Text: "e"})
	// Clear existing "200000" and type "0" (invalid).
	for range 10 {
		_ = h.m.handleSettingsViewKey(tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	_ = h.m.handleSettingsViewKey(tea.KeyPressMsg{Code: '0', Text: "0"})
	_ = h.m.handleSettingsViewKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if h.m.agent.settingsView.err == nil {
		t.Fatal("expected validation error for budget=0")
	}
	// Now type valid "350000" and press Enter.
	_ = h.m.handleSettingsViewKey(tea.KeyPressMsg{Code: tea.KeyBackspace})
	for _, r := range "350000" {
		_ = h.m.handleSettingsViewKey(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	_ = h.m.handleSettingsViewKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if h.m.agent.settingsView.err != nil {
		t.Fatalf("unexpected error after valid budget: %v", h.m.agent.settingsView.err)
	}
	saveCmd = h.m.handleSettingsViewKey(tea.KeyPressMsg{Code: 's', Text: "s"})
	if saveCmd == nil {
		t.Fatal("expected save cmd on [s] for Agents & Harness")
	}
	h.step(saveCmd())
	if fd.updates != 2 || fd.lastSettingsPatch == nil || fd.lastSettingsPatch.DefaultBudgetTokens == nil || *fd.lastSettingsPatch.DefaultBudgetTokens != 350000 {
		t.Fatalf("expected budget=350000 patch, got %+v", fd.lastSettingsPatch)
	}
	rendered = strings.Join(h.m.renderSettingsViewLines(100, 30), "\n")
	if !strings.Contains(rendered, "restart umbrald") {
		t.Fatalf("expected restart disclosure in rendered settings, got:\n%s", rendered)
	}

	// 4. Press [o] to jump from `/settings` straight into `/onboarding`, then Esc.
	if cmd := h.m.handleSettingsViewKey(tea.KeyPressMsg{Code: 'o', Text: "o"}); cmd != nil {
		h.step(cmd())
	}
	if !h.m.OnboardingOverlayOpen() || h.m.SettingsOverlayOpen() {
		t.Fatal("expected [o] in /settings to open /onboarding overlay")
	}
	if cmd := h.m.handleOnboardingKey(tea.KeyPressMsg{Code: tea.KeyEscape}); cmd != nil {
		h.step(cmd())
	}
	if h.m.OnboardingOverlayOpen() {
		t.Fatal("expected Esc to close /onboarding")
	}
}
