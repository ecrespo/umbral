package api

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

// TestConfigProjectModelsWire_REQ_CFG_008 verifies config.project.get and
// config.project.update over the JSON-RPC wire: reading absent state, saving isolated
// local/project routing overrides, rejecting invalid policies and agent-terminal writes,
// and resetting back to global inheritance.
func TestConfigProjectModelsWire_REQ_CFG_008(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "pkg", "chat")
	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}

	var isAgent atomic.Bool
	s := testServerWithConfig(t, Config{
		Settings:  &fakeSettingsSvc{},
		AgentPeer: func(int) bool { return isAgent.Load() },
	})

	user := dial(t, s)
	user.hello(s.Token(), ClientCLI)

	// 1. No project override yet.
	resp := user.call(1, "config.project.get", ProjectModelsGetParams{CWD: sub})
	if resp.Error != nil {
		t.Fatalf("config.project.get empty: %+v", resp.Error)
	}
	var view ProjectModelsView
	decodeAgentHookResult(t, resp.Result, &view)
	if view.HasOverride {
		t.Fatalf("expected has_override=false, got %+v", view)
	}

	// 2. Save local override via config.project.update.
	policy := "quality"
	model := "openrouter/moonshotai/kimi-k3.1-pro"
	upResp := user.call(2, "config.project.update", ProjectModelsUpdateParams{
		CWD:    sub,
		Scope:  "local",
		Policy: &policy,
		Classes: map[string][]string{
			"plan": {"openrouter/moonshotai/kimi-k3.1-pro"},
			"code": {"openrouter/xiaomi/mimo-v2.6-pro"},
		},
		DefaultModel: &model,
	})
	if upResp.Error != nil {
		t.Fatalf("config.project.update: %+v", upResp.Error)
	}
	var updated ProjectModelsView
	decodeAgentHookResult(t, upResp.Result, &updated)
	if !updated.HasOverride || updated.Policy != "quality" || updated.EffectiveModel != model {
		t.Fatalf("unexpected updated view: %+v", updated)
	}
	if filepath.Base(updated.SourcePath) != "models.local.toml" {
		t.Fatalf("source_path = %q, want models.local.toml", updated.SourcePath)
	}

	// 3. Invalid policy rejected with VALIDATION_ERROR.
	badPolicy := "turbo-max"
	badResp := user.call(3, "config.project.update", ProjectModelsUpdateParams{
		CWD:    sub,
		Policy: &badPolicy,
	})
	if badResp.Error == nil || badResp.Error.Data == nil || badResp.Error.Data.DomainCode != domainValidationError {
		t.Fatalf("invalid policy: got %+v, want VALIDATION_ERROR", badResp.Error)
	}

	// 4. Agent-terminal peer is refused config.project.update (userOnly) but allowed get.
	isAgent.Store(true)
	agentConn := dial(t, s)
	agentConn.hello(s.Token(), ClientCLI)
	if r := agentConn.call(4, "config.project.update", ProjectModelsUpdateParams{CWD: sub, Reset: true}); r.Error == nil || r.Error.Data == nil || r.Error.Data.DomainCode != domainPermissionDenied {
		t.Fatalf("agent peer update: got %+v, want PERMISSION_DENIED", r.Error)
	}
	if r := agentConn.call(5, "config.project.get", ProjectModelsGetParams{CWD: sub}); r.Error != nil {
		t.Fatalf("agent peer get should succeed: %+v", r.Error)
	}

	// 5. Reset removes models.local.toml cleanly.
	isAgent.Store(false)
	resetResp := user.call(6, "config.project.update", ProjectModelsUpdateParams{
		CWD:   sub,
		Scope: "local",
		Reset: true,
	})
	if resetResp.Error != nil {
		t.Fatalf("reset: %+v", resetResp.Error)
	}
	var after ProjectModelsView
	decodeAgentHookResult(t, resetResp.Result, &after)
	if after.HasOverride {
		t.Fatalf("expected has_override=false after reset, got %+v", after)
	}
}
