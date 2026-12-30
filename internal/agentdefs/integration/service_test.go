package agentdefs_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/ecrespo/umbral/internal/agentdefs"
	"github.com/ecrespo/umbral/internal/agentdefs/adapters/filestore"
	"github.com/ecrespo/umbral/internal/agentdefs/adapters/sqlstore"
	"github.com/ecrespo/umbral/internal/agentdefs/domain"
	"github.com/ecrespo/umbral/internal/agentdefs/ports"
	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/store"
)

func newTestService(t *testing.T) (*agentdefs.Service, string, *bus.Bus) {
	t.Helper()
	tmp := t.TempDir()
	db, err := store.Open(t.Context(), store.Options{Path: filepath.Join(tmp, "umbral.db")})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	cfgDir := filepath.Join(tmp, "config")
	b := bus.New()
	svc, err := agentdefs.NewService(agentdefs.Config{
		Store:     sqlstore.New(db.DB()),
		Files:     filestore.New(),
		Bus:       b,
		ConfigDir: cfgDir,
		NewID:     store.NewID,
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	return svc, cfgDir, b
}

func TestAgentProfileFrontmatterPrecedenceAndImport_REQ_AGP_001(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, cfgDir, _ := newTestService(t)
	repo := filepath.Join(t.TempDir(), "repo")

	// 1. User scope overrides built-in `explorer`, and project scope overrides user scope.
	userDir := filepath.Join(cfgDir, "agents")
	if err := os.MkdirAll(userDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(userDir, "explorer.md"), []byte(`---
name: explorer
description: User custom explorer on Ollama
mode: subagent
model: ollama/qwen3:14b
local_only: true
tools: [read_file, grep, glob]
---
User explorer instructions.
`), 0o600); err != nil {
		t.Fatal(err)
	}

	gotUser, err := svc.Resolve(ctx, "explorer", repo)
	if err != nil {
		t.Fatalf("Resolve user override: %v", err)
	}
	if gotUser.Scope != domain.ScopeUser || gotUser.Model != "ollama/qwen3:14b" || !gotUser.LocalOnly {
		t.Fatalf("unexpected user override: %+v", gotUser)
	}

	projDir := filepath.Join(repo, ".umbral", "agents")
	if err := os.MkdirAll(projDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "explorer.md"), []byte(`---
name: explorer
description: Project custom explorer on Gemini Flash
mode: subagent
model: google/gemini-3.1-flash-lite
fallback_models:
  - ollama/qwen3:14b
isolation: inherit
---
Project explorer instructions.
`), 0o600); err != nil {
		t.Fatal(err)
	}

	gotProj, err := svc.Resolve(ctx, "explorer", repo)
	if err != nil {
		t.Fatalf("Resolve project override: %v", err)
	}
	if gotProj.Scope != domain.ScopeProject || gotProj.Model != "google/gemini-3.1-flash-lite" || len(gotProj.FallbackModels) != 1 {
		t.Fatalf("unexpected project override: %+v", gotProj)
	}

	// 2. Read-only import from Claude Code `.claude/agents/*.md` translates aliases safely without mutating source.
	claudeDir := filepath.Join(repo, ".claude", "agents")
	if err := os.MkdirAll(claudeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	claudeFile := filepath.Join(claudeDir, "go-worker.md")
	origClaude := `---
name: go-worker
description: Claude worktree Go worker
tools: Read, Edit, Write, Bash
disallowedTools: WebFetch
model: anthropic/claude-sonnet-4-6
permissionMode: acceptEdits
maxTurns: 18
isolation: worktree
---
Implement tests first.
`
	if err := os.WriteFile(claudeFile, []byte(origClaude), 0o600); err != nil {
		t.Fatal(err)
	}

	imp, err := svc.Import(ctx, domain.ImportParams{
		SourcePath: claudeDir,
		Scope:      domain.ScopeProject,
		RepoRoot:   repo,
	})
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if len(imp.Imported) != 1 {
		t.Fatalf("imported = %d, want 1 (warnings: %v)", len(imp.Imported), imp.Warnings)
	}
	w := imp.Imported[0]
	if w.Name != "go-worker" || w.PermissionMode != "auto-edit" || w.MaxSteps != 18 || w.Isolation != domain.IsolationWorktree {
		t.Fatalf("unexpected imported profile: %+v", w)
	}
	// Verify foreign file remained completely untouched.
	afterRaw, err := os.ReadFile(claudeFile)
	if err != nil || string(afterRaw) != origClaude {
		t.Fatalf("foreign file was modified during import")
	}
}

func TestAgentProfileCRUDAndValidation_REQ_AGP_003(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, _, b := newTestService(t)
	sub := b.Subscribe(ports.KindProfileChanged)
	defer sub.Close()

	// Validation: full-auto without worktree isolation is rejected (Art. 5).
	if _, err := svc.Create(ctx, domain.CreateParams{
		Scope:          domain.ScopeUser,
		Name:           "unsafe-agent",
		Mode:           domain.ModeSubagent,
		Description:    "Must fail without worktree",
		PermissionMode: "full-auto",
		Isolation:      domain.IsolationInherit,
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("full-auto without worktree err = %v, want ErrValidation", err)
	}

	// Create heterogeneous multi-provider subagent.
	created, err := svc.Create(ctx, domain.CreateParams{
		Scope:           domain.ScopeUser,
		Name:            "sec-grok",
		Mode:            domain.ModeSubagent,
		Runtime:         domain.RuntimeNative,
		Description:     "Security auditor on xAI Grok with Anthropic fallback",
		Model:           "xai/grok-4",
		FallbackModels:  []string{"anthropic/claude-opus-4-6"},
		ReasoningEffort: "high",
		PermissionMode:  "ask",
		Isolation:       domain.IsolationInherit,
		Tools:           []string{"read_file", "grep", "glob"},
		MaxSteps:        10,
		BudgetTokens:    90000,
		SystemPrompt:    "Audit carefully.",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.ID == "" || created.FilePath == "" || created.SHA256 == "" {
		t.Fatalf("incomplete created profile: %+v", created)
	}
	if _, err := os.Stat(created.FilePath); err != nil {
		t.Fatalf("canonical file not written on disk: %v", err)
	}

	// Duplicate create returns ErrConflict.
	if _, err := svc.Create(ctx, domain.CreateParams{
		Scope:       domain.ScopeUser,
		Name:        "sec-grok",
		Mode:        domain.ModeSubagent,
		Description: "dup",
	}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate create err = %v, want ErrConflict", err)
	}

	// Update model and toggle enabled.
	newModel := "openai/gpt-5.3-codex"
	updated, err := svc.Update(ctx, domain.UpdateParams{ID: created.ID, Model: &newModel})
	if err != nil || updated.Model != newModel {
		t.Fatalf("Update = %+v, %v", updated, err)
	}
	disabled, err := svc.SetEnabled(ctx, created.ID, false)
	if err != nil || disabled.Enabled {
		t.Fatalf("SetEnabled(false) = %+v, %v", disabled, err)
	}
	if _, err := svc.Resolve(ctx, "sec-grok", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled profile should not resolve, got err = %v", err)
	}

	// Delete removes SQLite row and disk file.
	deleted, err := svc.Delete(ctx, created.ID)
	if err != nil || !deleted {
		t.Fatalf("Delete = %v, %v", deleted, err)
	}
	if _, err := os.Stat(created.FilePath); !os.IsNotExist(err) {
		t.Fatalf("expected disk file deleted, stat err = %v", err)
	}

	// Verify bus events were emitted.
	seen := map[string]bool{}
	for len(sub.C()) > 0 {
		if ev, ok := (<-sub.C()).(ports.ProfileChanged); ok {
			seen[ev.Action] = true
		}
	}
	for _, act := range []string{domain.ActionCreated, domain.ActionUpdated, domain.ActionDisabled, domain.ActionDeleted} {
		if !seen[act] {
			t.Errorf("missing agent.profile_changed event for action %q", act)
		}
	}
}

func TestBuiltinAgentProfilesEmbeddedAndOverridable_REQ_AGP_005(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	svc, _, _ := newTestService(t)

	list, err := svc.List(ctx, domain.ListFilter{})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	byName := map[string]domain.Profile{}
	for _, p := range list {
		byName[p.Name] = p
	}
	for _, name := range []string{"orchestrator", "coder", "explorer", "reviewer", "security-auditor", "web-qa"} {
		p, ok := byName[name]
		if !ok || p.Scope != domain.ScopeBuiltin || !p.Enabled {
			t.Fatalf("missing or invalid builtin profile %q: %+v", name, p)
		}
	}
	webQA := byName["web-qa"]
	if webQA.Mode != domain.ModeSubagent || len(webQA.MCPServers) != 1 || webQA.MCPServers[0] != "playwright" {
		t.Fatalf("web-qa profile = %+v, want subagent with mcp_servers=[playwright]", webQA)
	}

	// Built-in profiles cannot be deleted or edited directly, but CAN be disabled.
	orch := byName["orchestrator"]
	if _, err := svc.Delete(ctx, orch.ID); !errors.Is(err, domain.ErrBuiltinImmutable) {
		t.Fatalf("Delete builtin err = %v, want ErrBuiltinImmutable", err)
	}
	if _, err := svc.SetEnabled(ctx, orch.ID, false); err != nil {
		t.Fatalf("SetEnabled(false) on builtin: %v", err)
	}
	if _, err := svc.Resolve(ctx, "orchestrator", ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("disabled builtin still resolved: %v", err)
	}
}
