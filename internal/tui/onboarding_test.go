package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

type fakeSettingsDaemon struct {
	*fakeDaemon
	cfg               ports.FullConfigView
	updates           int
	lastSettingsPatch *ports.SettingsPatch
	lastModelsPatch   *ports.ModelsPatch
	commits           []ports.OnboardingCompleteRequest
}

func (f *fakeSettingsDaemon) SettingsGet(_ context.Context) (ports.FullConfigView, error) {
	return f.cfg, nil
}

func (f *fakeSettingsDaemon) SettingsUpdate(_ context.Context, sp *ports.SettingsPatch, mp *ports.ModelsPatch, _ string) (ports.SettingsUpdateResult, error) {
	f.updates++
	f.lastSettingsPatch = sp
	f.lastModelsPatch = mp
	var live, restart []string
	if sp != nil {
		if sp.DesktopLanguage != nil {
			f.cfg.Settings.DesktopLanguage = *sp.DesktopLanguage
			live = append(live, "desktop.language")
		}
		if sp.MaxMessageBytes != nil {
			f.cfg.Settings.MaxMessageBytes = *sp.MaxMessageBytes
			live = append(live, "api.max_message_bytes")
		}
		if sp.MaxConcurrentTurns != nil {
			f.cfg.Settings.MaxConcurrentTurns = *sp.MaxConcurrentTurns
			restart = append(restart, "agents.max_concurrent_turns")
		}
		if sp.DefaultBudgetTokens != nil {
			f.cfg.Settings.DefaultBudgetTokens = *sp.DefaultBudgetTokens
			live = append(live, "agents.default_budget_tokens")
		}
		if sp.CompactThresholdTokens != nil {
			f.cfg.Settings.CompactThresholdTokens = *sp.CompactThresholdTokens
			live = append(live, "agents.compact_threshold_tokens")
		}
		if sp.AutoContinue != nil {
			f.cfg.Settings.AutoContinue = *sp.AutoContinue
			live = append(live, "agents.auto_continue")
		}
		if sp.AutoContinueMaxHops != nil {
			f.cfg.Settings.AutoContinueMaxHops = *sp.AutoContinueMaxHops
			live = append(live, "agents.auto_continue_max_hops")
		}
		if sp.IndexEnabled != nil {
			f.cfg.Settings.IndexEnabled = *sp.IndexEnabled
			restart = append(restart, "index.enabled")
		}
		if sp.PaneHistory != nil {
			f.cfg.Settings.PaneHistory = *sp.PaneHistory
			restart = append(restart, "experimental.pane_history")
		}
	}
	if mp != nil {
		if mp.Policy != nil {
			f.cfg.Models.Policy = *mp.Policy
		}
		if mp.Offline != nil {
			f.cfg.Models.Offline = *mp.Offline
		}
		live = append(live, "models.toml")
	}
	return ports.SettingsUpdateResult{
		Settings:        f.cfg.Settings,
		Models:          f.cfg.Models,
		AppliedLive:     live,
		RestartRequired: restart,
		SnapshotRev:     "snap_tui_1",
	}, nil
}

func (f *fakeSettingsDaemon) OnboardingComplete(_ context.Context, req ports.OnboardingCompleteRequest) (ports.OnboardingCompleteResult, error) {
	f.commits = append(f.commits, req)
	f.cfg.Onboarding.Completed = true
	f.cfg.Onboarding.NeedsOnboarding = false
	f.cfg.Settings.OnboardingCompleted = true
	if req.Language != "" {
		f.cfg.Settings.DesktopLanguage = req.Language
	}
	if req.Theme != "" {
		f.cfg.Settings.DesktopTheme = req.Theme
	}
	if req.Offline != nil {
		f.cfg.Models.Offline = *req.Offline
	}
	return ports.OnboardingCompleteResult{
		Onboarding:      f.cfg.Onboarding,
		Settings:        f.cfg.Settings,
		Models:          f.cfg.Models,
		RestartRequired: []string{},
		SnapshotRev:     "onb_tui_1",
	}, nil
}

func TestUmbralCodeOnboardingWizardCompleteAndSkip_REQ_ONB_001(t *testing.T) {
	t.Parallel()

	// 1. Suppression helper respects --no-onboarding and UMBRAL_NO_ONBOARDING (REQ-ONB-003).
	if !ShouldSuppressOnboarding(true, func(string) string { return "" }) {
		t.Fatal("expected --no-onboarding flag to suppress auto-open")
	}
	if !ShouldSuppressOnboarding(false, func(k string) string {
		if k == "UMBRAL_NO_ONBOARDING" {
			return "1"
		}
		return ""
	}) {
		t.Fatal("expected UMBRAL_NO_ONBOARDING=1 to suppress auto-open")
	}
	if ShouldSuppressOnboarding(false, func(string) string { return "" }) {
		t.Fatal("expected normal launch not to suppress onboarding")
	}

	// 2. Auto-open when NeedsOnboarding is true, suppressed when SetNoOnboarding(true).
	h := newHarness(t)
	fd := &fakeSettingsDaemon{
		fakeDaemon: h.daemon,
		cfg: ports.FullConfigView{
			Settings: ports.FullSettingsView{
				DesktopTheme:        "Umbral Dark",
				DesktopLanguage:     "en",
				DefaultBudgetTokens: 200000,
				MaxConcurrentTurns:  4,
			},
			Onboarding: ports.OnboardingStatusView{
				Completed:       false,
				NeedsOnboarding: true,
				OllamaDetected:  true,
				OllamaModels:    []string{"qwen2.5-coder:7b", "nomic-embed-text"},
			},
		},
	}
	h.m.daemon = fd
	h.m.SetNoOnboarding(true)
	if cmd := h.m.checkOnboardingCmd(); cmd != nil {
		t.Fatal("expected checkOnboardingCmd to be nil when SetNoOnboarding(true)")
	}
	h.m.SetNoOnboarding(false)
	chkCmd := h.m.checkOnboardingCmd()
	if chkCmd == nil {
		t.Fatal("expected checkOnboardingCmd when NeedsOnboarding is possible")
	}
	h.step(chkCmd())
	if !h.m.OnboardingOverlayOpen() {
		t.Fatal("expected auto-open of Onboarding overlay when NeedsOnboarding=true")
	}

	// 3. Walk all 5 steps, enter masked API key, confirm secret never leaks to review (REQ-ONB-002).
	// Step 1: toggle language en -> es
	_ = h.m.handleOnboardingKey(tea.KeyPressMsg{Code: ' ', Text: " "})
	// Advance to Step 2 (Provider)
	_ = h.m.handleOnboardingKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	// Move to Provider Type (idx 0) -> cycle to anthropic
	_ = h.m.handleOnboardingKey(tea.KeyPressMsg{Code: tea.KeyRight})
	// Move to API Key (idx 3) and enter masked secret
	for range 3 {
		_ = h.m.handleOnboardingKey(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	const secret = "sk-ant-tui-masked-secret-98765"
	_ = h.m.handleOnboardingKey(tea.KeyPressMsg{Code: 'e', Text: "e"})
	for _, r := range secret {
		_ = h.m.handleOnboardingKey(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	editRendered := strings.Join(h.m.renderOnboardingLines(100, 30), "\n")
	if strings.Contains(editRendered, secret) {
		t.Fatalf("masked API key input leaked raw secret:\n%s", editRendered)
	}
	_ = h.m.handleOnboardingKey(tea.KeyPressMsg{Code: tea.KeyEnter})

	// Advance through Step 3 -> Step 4 -> Step 5 (Review)
	_ = h.m.handleOnboardingKey(tea.KeyPressMsg{Code: tea.KeyEnter}) // -> Step 3
	_ = h.m.handleOnboardingKey(tea.KeyPressMsg{Code: tea.KeyEnter}) // -> Step 4
	_ = h.m.handleOnboardingKey(tea.KeyPressMsg{Code: tea.KeyEnter}) // -> Step 5 (Review)

	review := strings.Join(h.m.renderOnboardingLines(100, 30), "\n")
	if strings.Contains(review, secret) {
		t.Fatalf("Review step leaked raw API key:\n%s", review)
	}
	if !strings.Contains(review, "OS keyring") {
		t.Fatalf("Review step missing OS keyring disclosure:\n%s", review)
	}

	// Press Enter on Step 5 -> Save & Start.
	saveCmd := h.m.handleOnboardingKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if saveCmd == nil {
		t.Fatal("expected OnboardingComplete cmd on Step 5 Enter")
	}
	h.step(saveCmd())
	if h.m.OnboardingOverlayOpen() {
		t.Fatal("Onboarding overlay should close after completion")
	}
	if len(fd.commits) != 1 || fd.commits[0].Skip || fd.commits[0].APIKey != secret {
		t.Fatalf("unexpected OnboardingComplete commit: %+v", fd.commits)
	}
	if _, bad := fd.commits[0].Classes["default"]; bad {
		t.Fatalf("TUI onboarding emitted forbidden [classes] key 'default': %+v", fd.commits[0].Classes)
	}
	if got := fd.commits[0].Classes["code"]; len(got) == 0 {
		t.Fatalf("TUI onboarding missing valid [classes].code: %+v", fd.commits[0].Classes)
	}
	if p := fd.commits[0].RouterPolicy; p != "" && p != "local-first" && p != "cost" && p != "quality" {
		t.Fatalf("TUI onboarding emitted invalid router_policy %q", p)
	}

	// 4. Re-open via `/onboarding` slash command and dismiss safely with Esc (Skip).
	h.m.agent.setInput("/onboarding")
	if cmd := h.m.sendInput(); cmd != nil {
		h.step(cmd())
	}
	if !h.m.OnboardingOverlayOpen() {
		t.Fatal("/onboarding did not re-open Onboarding overlay")
	}
	skipCmd := h.m.handleOnboardingKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if skipCmd == nil {
		t.Fatal("expected Skip cmd on Esc")
	}
	h.step(skipCmd())
	if h.m.OnboardingOverlayOpen() {
		t.Fatal("Esc did not close Onboarding overlay")
	}
	if len(fd.commits) != 2 || !fd.commits[1].Skip {
		t.Fatalf("expected second commit with Skip=true, got %+v", fd.commits)
	}
}
