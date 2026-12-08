package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// fakeConfig answers config.get and config.reload with what the test sets.
type fakeConfig struct {
	view      ConfigView
	reloadErr error
	reloads   int
}

func (f *fakeConfig) Get(context.Context) (ConfigView, error) { return f.view, nil }

func (f *fakeConfig) Reload(context.Context) (ConfigView, error) {
	f.reloads++
	if f.reloadErr != nil {
		return ConfigView{}, f.reloadErr
	}
	return f.view, nil
}

var sampleView = ConfigView{
	Settings: ConfigSettings{MaxMessageBytes: 4 << 20, AllowEnv: true},
	Providers: []ConfigProvider{
		{
			ID: "hf", Type: "openai-compat", BaseURL: "https://router.huggingface.co/v1",
			Credential: "keyring:umbral/hf_token", Health: "down", Reason: "keyring_unavailable",
		},
		{ID: "ollama", Type: "ollama", BaseURL: "http://127.0.0.1:11434", Health: "unknown"},
	},
	Rejected: []ConfigRejection{},
}

// TestConfigGetAndReloadReachTheWire: both methods answer with the view the daemon holds —
// credential references, never values — and a reload that refuses entries answers
// CONFIG_INVALID with one detail per entry (API Spec §5.28, REQ-SEC-004). `umb` is not
// given the namespace (API Spec §2).
func TestConfigGetAndReloadReachTheWire(t *testing.T) {
	t.Parallel()

	cfg := &fakeConfig{view: sampleView}
	s := testServerWithConfig(t, Config{Configuration: cfg})
	c := dial(t, s)
	if resp := c.hello(s.Token(), ClientTUI); resp.Error != nil {
		t.Fatalf("handshake: %+v", resp.Error)
	}

	var got ConfigView
	decodeResult(t, c.call(2, "config.get", nil), &got)
	if len(got.Providers) != 2 || got.Providers[0].Reason != "keyring_unavailable" ||
		got.Providers[0].Credential != "keyring:umbral/hf_token" || !got.Settings.AllowEnv {
		t.Errorf("config.get = %+v", got)
	}

	decodeResult(t, c.call(3, "config.reload", nil), &got)
	if cfg.reloads != 1 {
		t.Errorf("config.reload reached the service %d times, want 1", cfg.reloads)
	}

	cfg.reloadErr = ConfigInvalidError("provider entries were rejected",
		ErrorField{Field: "providers.leaky.api_key", Issue: `holds a key in plaintext; write api_key = "keyring:<path>"`})
	resp := c.call(4, "config.reload", nil)
	if resp.Error == nil || resp.Error.Code != codeConfigInvalid {
		t.Fatalf("a refused reload = %+v, want CONFIG_INVALID", resp.Error)
	}
	raw, _ := json.Marshal(resp.Error.Data)
	if !strings.Contains(string(raw), "providers.leaky.api_key") || !strings.Contains(string(raw), "keyring:") {
		t.Errorf("CONFIG_INVALID data = %s, want the rejected entry in details", raw)
	}

	cli := dial(t, s)
	if resp := cli.hello(s.Token(), ClientCLI); resp.Error != nil {
		t.Fatalf("handshake: %+v", resp.Error)
	}
	if resp := cli.call(2, "config.get", nil); resp.Error == nil || resp.Error.Code != codeMethodNotFound {
		t.Errorf("config.get from umb = %+v, want METHOD_NOT_FOUND: §2 gives cli no config.*", resp.Error)
	}
}

// TestStatusCarriesEachProvidersReason_REQ_SEC_008: `umb status` can only show why a
// provider is down if system.status says so.
func TestStatusCarriesEachProvidersReason_REQ_SEC_008(t *testing.T) {
	t.Parallel()

	s := testServer(t, func(context.Context) (StatusResult, error) {
		return StatusResult{Providers: []ProviderStatus{
			{ID: "hf", Health: "down", Reason: "keyring_unavailable"},
			{ID: "openrouter", Health: "degraded", Reason: "env_secret"},
			{ID: "ollama", Health: "unknown"},
		}}, nil
	})
	c := dial(t, s)
	if resp := c.hello(s.Token(), ClientCLI); resp.Error != nil {
		t.Fatalf("handshake: %+v", resp.Error)
	}
	resp := c.call(2, "system.status", nil)
	raw, _ := json.Marshal(resp.Result)
	for _, want := range []string{`"reason":"keyring_unavailable"`, `"reason":"env_secret"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("system.status = %s, want %s", raw, want)
		}
	}
	if strings.Contains(string(raw), `"id":"ollama","health":"unknown","reason"`) {
		t.Errorf("a provider with nothing wrong carries an empty reason: %s", raw)
	}
}

type fakeConfigVer struct {
	revs        []ConfigRevision
	diff        ConfigDiffResult
	snapshotMsg string
	rolledTo    string
}

func (f *fakeConfigVer) History(_ context.Context, limit int) ([]ConfigRevision, error) {
	if limit > 0 && limit < len(f.revs) {
		return f.revs[:limit], nil
	}
	return f.revs, nil
}

func (f *fakeConfigVer) Diff(_ context.Context, from, to string) (ConfigDiffResult, error) {
	return ConfigDiffResult{From: from, To: to, Diff: f.diff.Diff}, nil
}

func (f *fakeConfigVer) Snapshot(_ context.Context, message string) (ConfigSnapshotResult, error) {
	f.snapshotMsg = message
	return ConfigSnapshotResult{
		Revision: ConfigRevision{Hash: "abcdef1234567890", ShortHash: "abcdef12", Message: message, Author: "user", Files: []string{"config.toml"}},
		Created:  true,
	}, nil
}

func (f *fakeConfigVer) Rollback(_ context.Context, revision string) (ConfigRollbackResult, error) {
	f.rolledTo = revision
	return ConfigRollbackResult{
		Revision:     ConfigRevision{Hash: "9999999999999999", ShortHash: "99999999", Message: "rollback: restore " + revision, Author: "user", Files: []string{"config.toml"}},
		RolledBackTo: revision,
		Config:       sampleView,
	}, nil
}

// TestConfigVersioningRPCAndUserOnlyRollback_REQ_CFG_002 verifies config.history, config.diff,
// config.snapshot, and config.rollback reach the wire for CLI/interactive clients while
// config.rollback is refused with PERMISSION_DENIED from agent terminals.
func TestConfigVersioningRPCAndUserOnlyRollback_REQ_CFG_002(t *testing.T) {
	t.Parallel()
	fv := &fakeConfigVer{
		revs: []ConfigRevision{
			{Hash: "2222222222222222", ShortHash: "22222222", Message: "second", Author: "umbrald", TimestampMs: 2000, Files: []string{"config.toml"}},
			{Hash: "1111111111111111", ShortHash: "11111111", Message: "first", Author: "umbrald", TimestampMs: 1000, Files: []string{"config.toml"}},
		},
		diff: ConfigDiffResult{Diff: "--- a/config.toml\n+++ b/config.toml\n-a\n+b\n"},
	}
	s := testServerWithConfig(t, Config{ConfigVersioning: fv})

	// CLI client can call all four methods.
	cli := dial(t, s)
	if resp := cli.hello(s.Token(), ClientCLI); resp.Error != nil {
		t.Fatalf("cli handshake: %+v", resp.Error)
	}
	var hist ConfigHistoryResult
	decodeResult(t, cli.call(2, "config.history", map[string]any{"limit": 10}), &hist)
	if len(hist.Revisions) != 2 || hist.Revisions[0].ShortHash != "22222222" {
		t.Fatalf("history = %+v", hist)
	}
	var diff ConfigDiffResult
	decodeResult(t, cli.call(3, "config.diff", map[string]any{"from": "11111111", "to": "22222222"}), &diff)
	if !strings.Contains(diff.Diff, "+b") {
		t.Fatalf("diff = %+v", diff)
	}
	var snap ConfigSnapshotResult
	decodeResult(t, cli.call(4, "config.snapshot", map[string]any{"message": "before tweak"}), &snap)
	if !snap.Created || fv.snapshotMsg != "before tweak" {
		t.Fatalf("snapshot = %+v", snap)
	}
	var rb ConfigRollbackResult
	decodeResult(t, cli.call(5, "config.rollback", map[string]any{"revision": "11111111"}), &rb)
	if rb.RolledBackTo != "11111111" || fv.rolledTo != "11111111" {
		t.Fatalf("rollback = %+v", rb)
	}

	// Agent-terminal peer is refused config.rollback with PERMISSION_DENIED.
	sAgent := testServerWithConfig(t, Config{
		ConfigVersioning: fv,
		AgentPeer:        func(int) bool { return true },
	})
	ag := dial(t, sAgent)
	if resp := ag.hello(sAgent.Token(), ClientCLI); resp.Error != nil {
		t.Fatalf("agent handshake: %+v", resp.Error)
	}
	if resp := ag.call(10, "config.rollback", map[string]any{"revision": "11111111"}); resp.Error == nil || resp.Error.Code != codePermissionDenied {
		t.Fatalf("agent config.rollback = %+v, want PERMISSION_DENIED", resp.Error)
	}
}
