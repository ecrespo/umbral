package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveSettingsAndModelsPatchPreservesCommentsAndRejectsSecrets_REQ_CFG_004(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	modelsPath := filepath.Join(dir, "models.toml")

	initial := `# User custom header comment
[agents]
# Keep my concurrency note
max_concurrent_turns = 4

[sandbox]
mode = "auto"

[[acp.agents]]
name = "opencode"
manifest = "opencode"
command = "opencode"
`
	if err := os.WriteFile(cfgPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}

	budget := int64(800_000)
	onbDone := true
	onbVer := 1
	onbAt := "2026-12-12T15:00:00Z"
	idxRemote := false
	updated, changed, err := SaveSettingsPatch(cfgPath, SettingsPatch{
		DefaultBudgetTokens:        &budget,
		OnboardingCompleted:        &onbDone,
		OnboardingVersion:          &onbVer,
		OnboardingCompletedAt:      &onbAt,
		IndexAllowRemoteEmbeddings: &idxRemote,
	})
	if err != nil {
		t.Fatalf("SaveSettingsPatch: %v", err)
	}
	if len(changed) != 5 || updated.DefaultBudgetTokens != 800_000 || !updated.Onboarding.Completed || updated.Onboarding.Version != 1 {
		t.Fatalf("unexpected updated settings: changed=%v settings=%+v", changed, updated)
	}

	// Comments, untouched keys, and [sandbox] / [[acp.agents]] MUST remain intact.
	rawAfter, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(rawAfter)
	for _, keep := range []string{"# User custom header comment", "# Keep my concurrency note", "max_concurrent_turns = 4", "[sandbox]", "[[acp.agents]]", `name = "opencode"`} {
		if !strings.Contains(text, keep) {
			t.Fatalf("lost preserved fragment %q in:\n%s", keep, text)
		}
	}

	// Out-of-range value MUST fail closed without modifying disk.
	badTurns := 999
	if _, _, err := SaveSettingsPatch(cfgPath, SettingsPatch{MaxConcurrentTurns: &badTurns}); err == nil {
		t.Fatal("expected validation error for max_concurrent_turns=999")
	}
	rawAfterErr, _ := os.ReadFile(cfgPath)
	if string(rawAfterErr) != text {
		t.Fatal("config.toml was mutated despite validation error")
	}

	// SaveModelsPatch: valid keyring reference + router + classes succeeds.
	offline := false
	policy := "local-first"
	cost := 2.5
	m, err := SaveModelsPatch(modelsPath, ModelsPatch{
		Policy:              &policy,
		Offline:             &offline,
		MaxCostUSDPerThread: &cost,
		Classes: map[string][]string{
			"code":  {"ollama/qwen2.5-coder:14b"},
			"embed": {"ollama/nomic-embed-text"},
		},
		UpsertProvider: &ProviderPatch{
			ID:      "ollama",
			Type:    "ollama",
			BaseURL: "http://127.0.0.1:11434",
		},
	})
	if err != nil {
		t.Fatalf("SaveModelsPatch(ollama): %v", err)
	}
	if len(m.Providers) != 1 || m.Providers[0].ID != "ollama" || len(m.Classes["embed"]) != 1 {
		t.Fatalf("unexpected saved models: %+v", m)
	}

	// Plaintext API key MUST be rejected without mutating models.toml (Art. 4).
	beforeModels, _ := os.ReadFile(modelsPath)
	if _, err := SaveModelsPatch(modelsPath, ModelsPatch{
		UpsertProvider: &ProviderPatch{
			ID:        "openai",
			Type:      "openai",
			APIKeyRef: "sk-proj-plaintextsecretvalue1234567890",
		},
	}); err == nil {
		t.Fatal("expected error when passing plaintext api_key to SaveModelsPatch")
	}
	afterModels, _ := os.ReadFile(modelsPath)
	if string(afterModels) != string(beforeModels) {
		t.Fatal("models.toml was mutated on plaintext credential rejection")
	}
}
