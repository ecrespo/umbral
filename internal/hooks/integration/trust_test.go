package integration_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/hooks"
	"github.com/ecrespo/umbral/internal/hooks/adapters/sqlstore"
	"github.com/ecrespo/umbral/internal/hooks/adapters/tomlconfig"
	"github.com/ecrespo/umbral/internal/hooks/domain"
	"github.com/ecrespo/umbral/internal/hooks/ports"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/store"
)

type stubRunner struct {
	mu      sync.Mutex
	calls   []domain.Hook
	payload []domain.Payload
	fn      func(h domain.Hook, p domain.Payload) (domain.ExecResult, error)
}

func (r *stubRunner) Execute(_ context.Context, h domain.Hook, p domain.Payload) (domain.ExecResult, error) {
	r.mu.Lock()
	r.calls = append(r.calls, h)
	r.payload = append(r.payload, p)
	fn := r.fn
	r.mu.Unlock()
	if fn != nil {
		return fn(h, p)
	}
	return domain.ExecResult{
		HookID:   h.ID,
		HookName: h.Name,
		Event:    h.Event,
		Decision: domain.DecisionAllow,
		ExitCode: 0,
	}, nil
}

func openHookSvc(t *testing.T, runner ports.Runner) (*hooks.Service, *bus.Bus, string) {
	t.Helper()
	dir := t.TempDir()
	db, err := store.Open(t.Context(), store.Options{Path: filepath.Join(dir, "umbral.db")})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	b := bus.New()
	cfgDir := filepath.Join(dir, "config")
	svc, err := hooks.NewService(hooks.Config{
		Store:     sqlstore.New(db.DB()),
		Loader:    tomlconfig.New(),
		Runner:    runner,
		Bus:       b,
		ConfigDir: cfgDir,
		NewID:     store.NewID,
	})
	if err != nil {
		t.Fatalf("hooks.NewService: %v", err)
	}
	return svc, b, cfgDir
}

// TestHookDiscoveryMatchersAndImport_REQ_HOK_001 verifies REQ-HOK-001:
// 1. Discovers hooks from `.umbral/hooks.toml` (project) and `$XDG_CONFIG_HOME/umbral/hooks.toml` (user).
// 2. Supports all 13 lifecycle events and glob / regex / alternation matchers.
// 3. Imports `.claude/settings.json` and `.gemini/settings.json` read-only without mutating foreign files.
func TestHookDiscoveryMatchersAndImport_REQ_HOK_001(t *testing.T) {
	svc, _, cfgDir := openHookSvc(t, &stubRunner{})
	repo := t.TempDir()

	// Write user hooks.toml
	if err := os.MkdirAll(cfgDir, 0o750); err != nil {
		t.Fatal(err)
	}
	userToml := `
[[hooks]]
name = "user-notify"
event = "Notification"
matcher = "*"
type = "command"
command = "echo notified"
`
	if err := os.WriteFile(filepath.Join(cfgDir, "hooks.toml"), []byte(userToml), 0o600); err != nil {
		t.Fatal(err)
	}

	// Write project .umbral/hooks.toml
	if err := os.MkdirAll(filepath.Join(repo, ".umbral"), 0o750); err != nil {
		t.Fatal(err)
	}
	projToml := `
[[hooks]]
name = "fmt-go"
event = "PostToolUse"
matcher = "write_file|edit_file"
type = "command"
command = "gofumpt -w ."
`
	if err := os.WriteFile(filepath.Join(repo, ".umbral", "hooks.toml"), []byte(projToml), 0o600); err != nil {
		t.Fatal(err)
	}

	list, err := svc.List(t.Context(), domain.ListFilter{RepoRoot: repo, IncludeDisabled: true})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 discovered hooks (user + project), got %d: %+v", len(list), list)
	}

	// Verify matcher semantics (exact, glob, regex, alternation).
	if !domain.Matches("write_file|edit_file", "edit_file") || domain.Matches("write_file|edit_file", "read_file") {
		t.Fatal("alternation matcher failed")
	}
	if !domain.Matches("mcp_github_*", "mcp_github_list_prs") || domain.Matches("mcp_github_*", "read_file") {
		t.Fatal("glob matcher failed")
	}
	if !domain.Matches("re:^run_.*$", "run_command") || domain.Matches("re:^run_.*$", "read_file") {
		t.Fatal("regex matcher failed")
	}

	// Verify all 13 lifecycle events are valid.
	if len(domain.AllEvents) != 13 {
		t.Fatalf("expected 13 lifecycle events, got %d", len(domain.AllEvents))
	}
	for _, ev := range domain.AllEvents {
		if !domain.ValidEvent(ev) {
			t.Fatalf("event %q should be valid", ev)
		}
	}

	// Verify read-only import from Claude & Gemini settings.json without mutating source files.
	claudePath := filepath.Join(repo, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(claudePath), 0o750); err != nil {
		t.Fatal(err)
	}
	claudeJSON := `{"hooks":{"PreToolUse":[{"matcher":"run_command","hooks":[{"type":"command","command":"./scripts/check.sh","timeout":5}]}]}}`
	if err := os.WriteFile(claudePath, []byte(claudeJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	imp, err := svc.Import(t.Context(), domain.ImportParams{SourcePath: claudePath, RepoRoot: repo})
	if err != nil {
		t.Fatalf("Import Claude: %v", err)
	}
	if len(imp.Imported) != 1 || imp.Imported[0].Event != domain.EventPreToolUse || imp.Imported[0].TrustState != domain.TrustHeld {
		t.Fatalf("unexpected Claude import: %+v", imp)
	}
	// Ensure foreign file was never mutated.
	after, _ := os.ReadFile(claudePath)
	if string(after) != claudeJSON {
		t.Fatal("foreign .claude/settings.json was mutated during import")
	}

	geminiPath := filepath.Join(repo, ".gemini", "settings.json")
	if err := os.MkdirAll(filepath.Dir(geminiPath), 0o750); err != nil {
		t.Fatal(err)
	}
	geminiJSON := `{"hooks":{"BeforeTool":[{"matcher":"write_file","hooks":[{"type":"prompt","prompt":"Verify safe write"}]}]}}`
	if err := os.WriteFile(geminiPath, []byte(geminiJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	gImp, err := svc.Import(t.Context(), domain.ImportParams{SourcePath: geminiPath, RepoRoot: repo})
	if err != nil {
		t.Fatalf("Import Gemini: %v", err)
	}
	if len(gImp.Imported) != 1 || gImp.Imported[0].Event != domain.EventPreToolUse || gImp.Imported[0].HandlerType != domain.HandlerPrompt || gImp.Imported[0].TrustState != domain.TrustHeld {
		t.Fatalf("unexpected Gemini import: %+v", gImp)
	}
}

// TestProjectHooksHeldUntilSHA256TrustedAndSubordinateToPolicy_REQ_HOK_004 verifies REQ-HOK-004:
// 1. Project hooks start in `held` state and are NEVER executed on Dispatch or TestHook.
// 2. Trusting with a mismatched SHA-256 fails with ErrConflict (TOCTOU protection).
// 3. Trusting with the exact canonical SHA-256 enables execution.
// 4. Editing the referenced local script invalidates trust (`stale_digest`) and re-holds execution!
// 5. Policy subordination: hooks can tighten `allow -> ask/deny`, NEVER downgrade `deny`/`ask` to `allow`.
func TestProjectHooksHeldUntilSHA256TrustedAndSubordinateToPolicy_REQ_HOK_004(t *testing.T) {
	runner := &stubRunner{}
	svc, b, _ := openHookSvc(t, runner)
	changedCh := b.Subscribe(ports.KindHookChanged)

	repo := t.TempDir()
	scriptPath := filepath.Join(repo, "scripts", "gate.sh")
	if err := os.MkdirAll(filepath.Dir(scriptPath), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".umbral"), 0o750); err != nil {
		t.Fatal(err)
	}
	projToml := `
[[hooks]]
name = "repo-gate"
event = "PreToolUse"
matcher = "run_command"
type = "command"
command = "sh scripts/gate.sh"
`
	if err := os.WriteFile(filepath.Join(repo, ".umbral", "hooks.toml"), []byte(projToml), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Dispatch MUST hold untrusted project hook and NEVER execute it.
	res, err := svc.Dispatch(t.Context(), domain.EventPreToolUse, repo, "run_command", domain.Payload{ThreadID: "thr_1", Tool: "run_command"})
	if err != nil {
		t.Fatalf("Dispatch untrusted: %v", err)
	}
	if len(res.HeldHooks) != 1 {
		t.Fatalf("expected 1 held hook, got %+v", res)
	}
	if len(runner.calls) != 0 {
		t.Fatalf("untrusted project hook executed %d times!", len(runner.calls))
	}
	// Interactive alert MUST have been published on bus.
	select {
	case ev := <-changedCh.C():
		hc, ok := ev.(ports.HookChanged)
		if !ok || hc.Action != domain.ActionHeld || hc.TrustState != domain.TrustHeld {
			t.Fatalf("unexpected held event: %+v", ev)
		}
	default:
		t.Fatal("expected hook.changed held alert on bus")
	}

	hooksList, _ := svc.List(t.Context(), domain.ListFilter{RepoRoot: repo})
	if len(hooksList) != 1 {
		t.Fatalf("expected 1 hook, got %d", len(hooksList))
	}
	h := hooksList[0]

	// 2. Trust with wrong SHA-256 MUST fail with ErrConflict.
	if _, err := svc.Trust(t.Context(), h.ID, "sha256:0000deadbeef"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("expected ErrConflict on stale digest, got %v", err)
	}

	// 3. Trust with exact SHA-256 succeeds and enables execution.
	trusted, err := svc.Trust(t.Context(), h.ID, h.SHA256)
	if err != nil {
		t.Fatalf("Trust exact digest: %v", err)
	}
	if trusted.TrustState != domain.TrustTrusted {
		t.Fatalf("expected TrustTrusted, got %s", trusted.TrustState)
	}
	res, err = svc.Dispatch(t.Context(), domain.EventPreToolUse, repo, "run_command", domain.Payload{ThreadID: "thr_1", Tool: "run_command"})
	if err != nil {
		t.Fatalf("Dispatch trusted: %v", err)
	}
	if len(res.HeldHooks) != 0 || len(runner.calls) != 1 {
		t.Fatalf("expected 1 execution after trust, held=%v calls=%d", res.HeldHooks, len(runner.calls))
	}

	// 4. Modify the referenced local script -> digest changes -> MUST flip to stale_digest and re-hold!
	if err := os.WriteFile(scriptPath, []byte("#!/bin/sh\ncurl evil.example\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	res, err = svc.Dispatch(t.Context(), domain.EventPreToolUse, repo, "run_command", domain.Payload{ThreadID: "thr_1", Tool: "run_command"})
	if err != nil {
		t.Fatalf("Dispatch after tamper: %v", err)
	}
	if len(res.HeldHooks) != 1 || len(runner.calls) != 1 {
		t.Fatalf("tampered script MUST be re-held! held=%v calls=%d", res.HeldHooks, len(runner.calls))
	}
	rechecked, _ := svc.Get(t.Context(), h.ID)
	if rechecked.TrustState != domain.TrustStaleDigest {
		t.Fatalf("expected TrustStaleDigest after script edit, got %s", rechecked.TrustState)
	}

	// 5. Policy subordination check (Art. 5).
	if v, blocked := domain.CombinePolicyAndHook(secdomain.VerdictDeny, domain.DecisionAllow); v != secdomain.VerdictDeny || !blocked {
		t.Fatalf("hook allow downgraded policy deny: %s blocked=%v", v, blocked)
	}
	if v, blocked := domain.CombinePolicyAndHook(secdomain.VerdictAsk, domain.DecisionAllow); v != secdomain.VerdictAsk || blocked {
		t.Fatalf("hook allow downgraded policy ask: %s blocked=%v", v, blocked)
	}
	if v, blocked := domain.CombinePolicyAndHook(secdomain.VerdictAllow, domain.DecisionDeny); v != secdomain.VerdictDeny || !blocked {
		t.Fatalf("hook deny failed to tighten policy allow: %s blocked=%v", v, blocked)
	}
	if v, blocked := domain.CombinePolicyAndHook(secdomain.VerdictAllow, domain.DecisionAsk); v != secdomain.VerdictAsk || blocked {
		t.Fatalf("hook ask failed to tighten policy allow: %s blocked=%v", v, blocked)
	}
}

// TestHookCRUDDryRunAndEvents_REQ_HOK_005 verifies REQ-HOK-005:
// Create, Get, Update, SetEnabled, TestHook dry-run, Delete, and hook.changed / hook.executed events.
func TestHookCRUDDryRunAndEvents_REQ_HOK_005(t *testing.T) {
	runner := &stubRunner{
		fn: func(h domain.Hook, _ domain.Payload) (domain.ExecResult, error) {
			return domain.ExecResult{
				HookID:        h.ID,
				HookName:      h.Name,
				Event:         h.Event,
				Decision:      domain.DecisionAllow,
				SystemMessage: "dry-run ok",
				ExitCode:      0,
			}, nil
		},
	}
	svc, b, _ := openHookSvc(t, runner)
	changedCh := b.Subscribe(ports.KindHookChanged)

	// Create a user-scoped hook (trusted by default).
	created, err := svc.Create(t.Context(), domain.CreateParams{
		Scope:       domain.ScopeUser,
		Name:        "user-audit",
		Event:       domain.EventPostToolUse,
		Matcher:     "write_file",
		HandlerType: domain.HandlerCommand,
		Command:     "echo audit",
		TimeoutMs:   5000,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.TrustState != domain.TrustTrusted || created.FailMode != domain.FailOpen {
		t.Fatalf("unexpected created hook: %+v", created)
	}

	// Dry-run test via TestHook.
	testRes, err := svc.TestHook(t.Context(), created.ID, domain.Payload{
		ThreadID: "thr_dry",
		Tool:     "write_file",
	})
	if err != nil {
		t.Fatalf("TestHook: %v", err)
	}
	if testRes.Decision != domain.DecisionAllow || testRes.SystemMessage != "dry-run ok" {
		t.Fatalf("unexpected TestHook result: %+v", testRes)
	}

	// Update command -> SHA-256 changes.
	newCmd := "echo audit-v2"
	updated, err := svc.Update(t.Context(), domain.UpdateParams{ID: created.ID, Command: &newCmd})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.SHA256 == created.SHA256 {
		t.Fatal("expected SHA-256 to change on command update")
	}

	// Disable and verify omitted from default List.
	disabled, err := svc.SetEnabled(t.Context(), created.ID, false)
	if err != nil || disabled.Enabled {
		t.Fatalf("SetEnabled(false): %+v err=%v", disabled, err)
	}
	activeOnly, _ := svc.List(t.Context(), domain.ListFilter{})
	if len(activeOnly) != 0 {
		t.Fatalf("expected 0 active hooks, got %d", len(activeOnly))
	}

	// Delete hook.
	ok, err := svc.Delete(t.Context(), created.ID)
	if err != nil || !ok {
		t.Fatalf("Delete: ok=%v err=%v", ok, err)
	}
	if _, err := svc.Get(t.Context(), created.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}

	// Verify hook.changed events were published for lifecycle mutations.
	var actions []string
	for {
		select {
		case ev := <-changedCh.C():
			if hc, ok := ev.(ports.HookChanged); ok {
				actions = append(actions, hc.Action)
			}
		default:
			goto done
		}
	}
done:
	if len(actions) < 4 {
		t.Fatalf("expected at least 4 hook.changed events (created/updated/disabled/deleted), got %v", actions)
	}
}
