package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestUmbConfigShowSetAndOnboardingStatus_REQ_CFG_007(t *testing.T) {
	t.Parallel()
	fullResp := map[string]any{
		"config_dir": "/home/user/.config/umbral",
		"settings": map[string]any{
			"desktop_theme":                 "Umbral Dark\x1b[31m",
			"desktop_language":              "es",
			"max_concurrent_turns":          4,
			"default_budget_tokens":         600000,
			"index_enabled":                 true,
			"index_allow_remote_embeddings": false,
			"max_message_bytes":             4194304,
			"notifications_enabled":         true,
		},
		"models": map[string]any{
			"policy":                  "local-first",
			"offline":                 false,
			"max_cost_usd_per_thread": 2.5,
			"classes":                 map[string]any{},
		},
		"onboarding": map[string]any{
			"completed":            false,
			"needs_onboarding":     true,
			"ollama_detected":      true,
			"ollama_models":        []string{"qwen2.5-coder:14b", "nomic-embed-text"},
			"configured_providers": 0,
		},
	}

	socket := serveFakeDaemon(t, map[string]any{
		"config.settings.get": fullResp,
		"config.settings.update": map[string]any{
			"applied_live":     []string{"api.max_message_bytes"},
			"restart_required": []string{"agents.max_concurrent_turns"},
			"snapshot_rev":     "abc1234",
		},
		"config.onboarding.complete": map[string]any{
			"onboarding": map[string]any{"completed": true, "needs_onboarding": false},
		},
	})

	runCLI := func(args ...string) string {
		t.Helper()
		var out, errBuf bytes.Buffer
		full := append(args, "--socket", socket, "--no-autostart")
		if code := run(full, &out, &errBuf); code != exitOK {
			t.Fatalf("umb %v exit=%d stderr=%q", args, code, errBuf.String())
		}
		return out.String()
	}

	// 1. umb config show sanitizes ANSI escapes (REQ-SEC-035).
	gotShow := runCLI("config", "show")
	if !strings.Contains(gotShow, "Umbral Dark") || strings.Contains(gotShow, "\x1b") || !strings.Contains(gotShow, "max_concurrent_turns=4") {
		t.Fatalf("config show unexpected output: %q", gotShow)
	}

	// 2. umb config set reports snapshot, applied_live, and restart_required.
	gotSet := runCLI("config", "set", "agents.max_concurrent_turns", "6")
	if !strings.Contains(gotSet, "snapshot abc1234") || !strings.Contains(gotSet, "restart required") {
		t.Fatalf("config set unexpected output: %q", gotSet)
	}

	// 3. umb onboarding status and skip work cleanly.
	gotOnb := runCLI("onboarding", "status")
	if !strings.Contains(gotOnb, "needs_onboarding=true") || !strings.Contains(gotOnb, "nomic-embed-text") {
		t.Fatalf("onboarding status unexpected output: %q", gotOnb)
	}
	gotSkip := runCLI("onboarding", "skip")
	if !strings.Contains(gotSkip, "onboarding marked completed") {
		t.Fatalf("onboarding skip unexpected output: %q", gotSkip)
	}
}
