package api

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/ecrespo/umbral/internal/config"
)

type fakeSettingsSvc struct {
	cur             FullConfigResult
	updates         []SettingsUpdateParams
	onboardCalls    []OnboardingCompleteParams
	lastSnapshotRev string
}

func (f *fakeSettingsSvc) GetFull(_ context.Context) (FullConfigResult, error) {
	return f.cur, nil
}

func (f *fakeSettingsSvc) Update(_ context.Context, req SettingsUpdateParams) (SettingsUpdateResult, error) {
	f.updates = append(f.updates, req)
	applied := []string{}
	restart := []string{}
	if req.Settings != nil && req.Settings.MaxMessageBytes != nil {
		f.cur.Settings.MaxMessageBytes = *req.Settings.MaxMessageBytes
		applied = append(applied, "api.max_message_bytes")
	}
	if req.Settings != nil && req.Settings.MaxConcurrentTurns != nil {
		f.cur.Settings.MaxConcurrentTurns = *req.Settings.MaxConcurrentTurns
		restart = append(restart, "agents.max_concurrent_turns")
	}
	f.lastSnapshotRev = "abc1234"
	return SettingsUpdateResult{
		Settings:        f.cur.Settings,
		Models:          f.cur.Models,
		AppliedLive:     applied,
		RestartRequired: restart,
		SnapshotRev:     f.lastSnapshotRev,
	}, nil
}

func (f *fakeSettingsSvc) CompleteOnboarding(_ context.Context, req OnboardingCompleteParams) (OnboardingCompleteResult, error) {
	f.onboardCalls = append(f.onboardCalls, req)
	f.cur.Onboarding.Completed = true
	f.cur.Onboarding.NeedsOnboarding = false
	f.cur.Settings.OnboardingCompleted = true
	f.lastSnapshotRev = "onb5678"
	return OnboardingCompleteResult{
		Onboarding:      f.cur.Onboarding,
		Settings:        f.cur.Settings,
		Models:          f.cur.Models,
		RestartRequired: []string{},
		SnapshotRev:     f.lastSnapshotRev,
	}, nil
}

// TestConfigSettingsAndOnboardingRPCUserOnlyAndSnapshots_REQ_CFG_005 verifies API §5.64:
// 1. `config.settings.get` returns full settings, models summary, and onboarding state.
// 2. `config.settings.update` and `config.onboarding.complete` apply live/restart semantics and snapshots.
// 3. Both mutating methods are strictly refused (`PERMISSION_DENIED`) to an `AgentPeer` terminal.
func TestConfigSettingsAndOnboardingRPCUserOnlyAndSnapshots_REQ_CFG_005(t *testing.T) {
	t.Parallel()
	var insideAgent atomic.Bool
	svc := &fakeSettingsSvc{
		cur: FullConfigResult{
			Settings: FullSettingsView{
				DesktopTheme:       "Umbral Dark",
				DesktopLanguage:    "en",
				MaxConcurrentTurns: 3,
				MaxMessageBytes:    4 << 20,
				IndexEnabled:       true,
			},
			Models: ModelsConfigView{
				Policy:  "local-first",
				Classes: map[string][]string{"code": {"ollama/qwen2.5-coder:14b"}},
			},
			Onboarding: OnboardingStatusView{
				Completed:       false,
				NeedsOnboarding: true,
				OllamaDetected:  true,
				OllamaModels:    []string{"qwen2.5-coder:14b"},
			},
			ConfigDir: "/tmp/umbral-test",
		},
	}
	s := testServerWithConfig(t, Config{
		Settings:  svc,
		AgentPeer: func(int) bool { return insideAgent.Load() },
	})

	user := dial(t, s)
	user.hello(s.Token(), ClientCLI)

	// 1. config.settings.get works.
	getResp := user.call(1, "config.settings.get", map[string]any{})
	if getResp.Error != nil {
		t.Fatalf("config.settings.get: %+v", getResp.Error)
	}
	var full FullConfigResult
	decodeAgentHookResult(t, getResp.Result, &full)
	if !full.Onboarding.NeedsOnboarding || !full.Onboarding.OllamaDetected || full.Settings.MaxConcurrentTurns != 3 {
		t.Fatalf("unexpected get result: %+v", full)
	}

	// 2. config.settings.update returns applied_live, restart_required, and snapshot_rev.
	newLimit := 8 << 20
	newTurns := 6
	upResp := user.call(2, "config.settings.update", SettingsUpdateParams{
		Settings: &config.SettingsPatch{
			MaxMessageBytes:    &newLimit,
			MaxConcurrentTurns: &newTurns,
		},
		Message: "test update",
	})
	if upResp.Error != nil {
		t.Fatalf("config.settings.update: %+v", upResp.Error)
	}
	var upRes SettingsUpdateResult
	decodeAgentHookResult(t, upResp.Result, &upRes)
	if len(upRes.AppliedLive) != 1 || len(upRes.RestartRequired) != 1 || upRes.SnapshotRev != "abc1234" {
		t.Fatalf("unexpected update result: %+v", upRes)
	}
	if got := s.maxMessageBytes.Load(); got != int64(newLimit) {
		t.Fatalf("live maxMessageBytes = %d, want %d", got, newLimit)
	}

	// 3. Agent-terminal peer is refused config.settings.update and config.onboarding.complete.
	insideAgent.Store(true)
	agentConn := dial(t, s)
	agentConn.hello(s.Token(), ClientCLI)
	for i, m := range []string{"config.settings.update", "config.onboarding.complete"} {
		if r := agentConn.call(10+i, m, map[string]any{}); r.Error == nil || r.Error.Code != codePermissionDenied {
			t.Fatalf("%s from agent peer: got %+v, want PERMISSION_DENIED", m, r.Error)
		}
	}
	if r := agentConn.call(12, "config.settings.get", map[string]any{}); r.Error != nil {
		t.Fatalf("config.settings.get from agent peer should succeed: %+v", r.Error)
	}

	// 4. User completes onboarding.
	insideAgent.Store(false)
	onbResp := user.call(3, "config.onboarding.complete", map[string]any{
		"language": "es",
		"theme":    "Umbral Dark",
	})
	if onbResp.Error != nil {
		t.Fatalf("config.onboarding.complete: %+v", onbResp.Error)
	}
	var onbRes OnboardingCompleteResult
	decodeAgentHookResult(t, onbResp.Result, &onbRes)
	if !onbRes.Onboarding.Completed || onbRes.Onboarding.NeedsOnboarding || onbRes.SnapshotRev != "onb5678" {
		t.Fatalf("unexpected onboarding result: %+v", onbRes)
	}
}
