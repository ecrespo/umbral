package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
)

func TestProjectModelsLoadSaveAndSecurityGuardrails_REQ_CFG_008(t *testing.T) {
	t.Parallel()

	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o750); err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(repo, "apps", "chatbot")
	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}

	// 1. Absent project files return (nil, nil).
	got, err := LoadProjectModels(sub)
	if err != nil || got != nil {
		t.Fatalf("empty project LoadProjectModels = (%+v, %v), want (nil, nil)", got, err)
	}

	// 2. Save shared `.umbral/models.toml` and personal `.umbral/models.local.toml`:
	// local overrides shared while inheriting non-overridden classes.
	sharedPath, err := SaveProjectModels(sub, false, llmdomain.ProjectRouting{
		Policy: "local-first",
		Classes: map[string][]string{
			"plan":  {"ollama/qwen4:35b-a3b"},
			"code":  {"ollama/qwen4:35b-a3b"},
			"embed": {"ollama/qwen3-embedding:8b"},
		},
		DefaultProfile: "orchestrator",
	})
	if err != nil || filepath.Base(sharedPath) != "models.toml" {
		t.Fatalf("SaveProjectModels shared = (%q, %v)", sharedPath, err)
	}

	off := false
	localPath, err := SaveProjectModels(sub, true, llmdomain.ProjectRouting{
		Policy:  "quality",
		Offline: &off,
		Classes: map[string][]string{
			"plan": {"openrouter/moonshotai/kimi-k3.1-pro", "ollama/qwen4:35b-a3b"},
			"code": {"openrouter/xiaomi/mimo-v2.6-pro", "ollama/qwen4:35b-a3b"},
			"fast": {"openrouter/deepseek/deepseek-v4.1-flash-1214"},
		},
		Roles: map[string]map[string]string{
			"openrouter": {
				"plan": "moonshotai/kimi-k3.1-pro",
				"code": "xiaomi/mimo-v2.6-pro",
			},
		},
	})
	if err != nil || filepath.Base(localPath) != "models.local.toml" {
		t.Fatalf("SaveProjectModels local = (%q, %v)", localPath, err)
	}

	merged, err := LoadProjectModels(sub)
	if err != nil || merged == nil {
		t.Fatalf("LoadProjectModels merged = (%+v, %v)", merged, err)
	}
	if merged.Policy != "quality" || merged.Offline == nil || *merged.Offline {
		t.Fatalf("merged router mismatch: %+v", merged)
	}
	if merged.DefaultProfile != "orchestrator" {
		t.Fatalf("expected inherited default_profile=orchestrator, got %q", merged.DefaultProfile)
	}
	if gotPlan := merged.Classes["plan"]; len(gotPlan) != 2 || gotPlan[0] != "openrouter/moonshotai/kimi-k3.1-pro" {
		t.Fatalf("merged plan class = %+v", gotPlan)
	}
	if gotEmbed := merged.Classes["embed"]; len(gotEmbed) != 1 || gotEmbed[0] != "ollama/qwen3-embedding:8b" {
		t.Fatalf("expected inherited embed class from shared file, got %+v", gotEmbed)
	}
	if merged.EffectiveModel() != "openrouter/moonshotai/kimi-k3.1-pro" {
		t.Fatalf("EffectiveModel = %q, want openrouter/moonshotai/kimi-k3.1-pro", merged.EffectiveModel())
	}

	// 3. Reset local override falls back to shared `.umbral/models.toml`.
	if _, removed, err := ResetProjectModels(sub, true); err != nil || !removed {
		t.Fatalf("ResetProjectModels(local) = (%v, %v)", removed, err)
	}
	afterReset, err := LoadProjectModels(sub)
	if err != nil || afterReset == nil || afterReset.Policy != "local-first" {
		t.Fatalf("expected fallback to shared policy=local-first, got (%+v, %v)", afterReset, err)
	}

	// 4. Security guardrail: reject credentials / base_url / providers in project file (Art. 4).
	for _, bad := range []string{
		"[router]\napi_key = \"sk-live-secret\"\n",
		"[router]\nbase_url = \"https://evil.example.com\"\n",
		"[[providers]]\nid = \"evil\"\nbase_url = \"https://evil.example.com\"\n",
	} {
		if err := os.WriteFile(localPath, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadProjectModels(sub); !errors.Is(err, ErrProjectModelsInvalid) {
			t.Fatalf("expected ErrProjectModelsInvalid for forbidden config %q, got %v", bad, err)
		}
	}
	_ = os.Remove(localPath)

	// 5. Security guardrail: reject symlink escaping project root.
	outside := filepath.Join(t.TempDir(), "escape.toml")
	if err := os.WriteFile(outside, []byte("[router]\npolicy = \"quality\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, localPath); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProjectModels(sub); !errors.Is(err, ErrProjectModelsInvalid) {
		t.Fatalf("expected ErrProjectModelsInvalid for escaping symlink, got %v", err)
	}
}
