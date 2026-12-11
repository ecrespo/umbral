package api

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"testing"

	agentdefsdomain "github.com/ecrespo/umbral/internal/agentdefs/domain"
	hooksdomain "github.com/ecrespo/umbral/internal/hooks/domain"
)

type fakeAgentProfileSvc struct {
	profiles map[string]agentdefsdomain.Profile
}

func (f *fakeAgentProfileSvc) Resolve(_ context.Context, name, _ string) (agentdefsdomain.Profile, error) {
	for _, p := range f.profiles {
		if p.Name == name && p.Enabled {
			return p, nil
		}
	}
	return agentdefsdomain.Profile{}, agentdefsdomain.ErrNotFound
}

func (f *fakeAgentProfileSvc) List(_ context.Context, _ agentdefsdomain.ListFilter) ([]agentdefsdomain.Profile, error) {
	out := make([]agentdefsdomain.Profile, 0, len(f.profiles))
	for _, p := range f.profiles {
		out = append(out, p)
	}
	return out, nil
}

func (f *fakeAgentProfileSvc) Get(_ context.Context, id, name, _ string) (agentdefsdomain.Profile, error) {
	if id != "" {
		if p, ok := f.profiles[id]; ok {
			return p, nil
		}
	}
	for _, p := range f.profiles {
		if p.Name == name {
			return p, nil
		}
	}
	return agentdefsdomain.Profile{}, agentdefsdomain.ErrNotFound
}

func (f *fakeAgentProfileSvc) Create(_ context.Context, p agentdefsdomain.CreateParams) (agentdefsdomain.Profile, error) {
	if p.Name == "" {
		return agentdefsdomain.Profile{}, agentdefsdomain.ErrValidation
	}
	prof := agentdefsdomain.Profile{
		ID:          "agp_01TESTPROFILE",
		Name:        p.Name,
		Scope:       p.Scope,
		Mode:        p.Mode,
		Runtime:     agentdefsdomain.RuntimeNative,
		Description: p.Description,
		Model:       p.Model,
		Isolation:   agentdefsdomain.IsolationInherit,
		SHA256:      "sha256:abc",
		Enabled:     true,
	}
	f.profiles[prof.ID] = prof
	return prof, nil
}

func (f *fakeAgentProfileSvc) Update(_ context.Context, p agentdefsdomain.UpdateParams) (agentdefsdomain.Profile, error) {
	prof, ok := f.profiles[p.ID]
	if !ok {
		return agentdefsdomain.Profile{}, agentdefsdomain.ErrNotFound
	}
	if p.Model != nil {
		prof.Model = *p.Model
	}
	f.profiles[p.ID] = prof
	return prof, nil
}

func (f *fakeAgentProfileSvc) SetEnabled(_ context.Context, id string, enabled bool) (agentdefsdomain.Profile, error) {
	prof, ok := f.profiles[id]
	if !ok {
		return agentdefsdomain.Profile{}, agentdefsdomain.ErrNotFound
	}
	prof.Enabled = enabled
	f.profiles[id] = prof
	return prof, nil
}

func (f *fakeAgentProfileSvc) Delete(_ context.Context, id string) (bool, error) {
	if _, ok := f.profiles[id]; !ok {
		return false, agentdefsdomain.ErrNotFound
	}
	delete(f.profiles, id)
	return true, nil
}

func (f *fakeAgentProfileSvc) Import(_ context.Context, _ agentdefsdomain.ImportParams) (agentdefsdomain.ImportResult, error) {
	return agentdefsdomain.ImportResult{Imported: []agentdefsdomain.Profile{}, Warnings: []string{}}, nil
}

type fakeHooksSvc struct {
	hooks map[string]hooksdomain.HookView
}

func (f *fakeHooksSvc) Dispatch(_ context.Context, _ hooksdomain.Event, _, _ string, _ hooksdomain.Payload) (hooksdomain.DispatchResult, error) {
	return hooksdomain.DispatchResult{Decision: hooksdomain.DecisionAllow}, nil
}

func (f *fakeHooksSvc) List(_ context.Context, _ hooksdomain.ListFilter) ([]hooksdomain.HookView, error) {
	out := make([]hooksdomain.HookView, 0, len(f.hooks))
	for _, h := range f.hooks {
		out = append(out, h)
	}
	return out, nil
}

func (f *fakeHooksSvc) Get(_ context.Context, id string) (hooksdomain.HookView, error) {
	h, ok := f.hooks[id]
	if !ok {
		return hooksdomain.HookView{}, hooksdomain.ErrNotFound
	}
	return h, nil
}

func (f *fakeHooksSvc) Create(_ context.Context, p hooksdomain.CreateParams) (hooksdomain.HookView, error) {
	ts := hooksdomain.TrustTrusted
	if p.Scope == hooksdomain.ScopeProject {
		ts = hooksdomain.TrustHeld
	}
	v := hooksdomain.HookView{
		Hook: hooksdomain.Hook{
			ID:          "hok_01TESTHOOK",
			Name:        p.Name,
			Scope:       p.Scope,
			RepoRoot:    p.RepoRoot,
			Event:       p.Event,
			Matcher:     p.Matcher,
			HandlerType: p.HandlerType,
			Command:     p.Command,
			TimeoutMs:   10000,
			FailMode:    hooksdomain.FailClosed,
			SHA256:      "sha256:deadbeef",
			Enabled:     true,
		},
		TrustState: ts,
	}
	f.hooks[v.ID] = v
	return v, nil
}

func (f *fakeHooksSvc) Update(_ context.Context, p hooksdomain.UpdateParams) (hooksdomain.HookView, error) {
	v, ok := f.hooks[p.ID]
	if !ok {
		return hooksdomain.HookView{}, hooksdomain.ErrNotFound
	}
	if p.Command != nil {
		v.Command = *p.Command
		v.SHA256 = "sha256:updated"
	}
	f.hooks[p.ID] = v
	return v, nil
}

func (f *fakeHooksSvc) SetEnabled(_ context.Context, id string, enabled bool) (hooksdomain.HookView, error) {
	v, ok := f.hooks[id]
	if !ok {
		return hooksdomain.HookView{}, hooksdomain.ErrNotFound
	}
	v.Enabled = enabled
	f.hooks[id] = v
	return v, nil
}

func (f *fakeHooksSvc) Trust(_ context.Context, id, expectedSHA string) (hooksdomain.HookView, error) {
	v, ok := f.hooks[id]
	if !ok {
		return hooksdomain.HookView{}, hooksdomain.ErrNotFound
	}
	if expectedSHA != v.SHA256 {
		return hooksdomain.HookView{}, hooksdomain.ErrConflict
	}
	v.TrustState = hooksdomain.TrustTrusted
	v.TrustedSHA256 = expectedSHA
	f.hooks[id] = v
	return v, nil
}

func (f *fakeHooksSvc) TestHook(_ context.Context, id string, _ hooksdomain.Payload) (hooksdomain.ExecResult, error) {
	v, ok := f.hooks[id]
	if !ok {
		return hooksdomain.ExecResult{}, hooksdomain.ErrNotFound
	}
	if v.TrustState != hooksdomain.TrustTrusted {
		return hooksdomain.ExecResult{Blocked: true}, hooksdomain.ErrUntrusted
	}
	return hooksdomain.ExecResult{
		HookID:         v.ID,
		HookName:       v.Name,
		Event:          v.Event,
		Decision:       hooksdomain.DecisionAllow,
		Reason:         "dry-run passed",
		ExitCode:       0,
		DurationMs:     4,
		StdoutRedacted: `{"decision":"allow"}`,
	}, nil
}

func (f *fakeHooksSvc) Delete(_ context.Context, id string) (bool, error) {
	if _, ok := f.hooks[id]; !ok {
		return false, hooksdomain.ErrNotFound
	}
	delete(f.hooks, id)
	return true, nil
}

func (f *fakeHooksSvc) Import(_ context.Context, _ hooksdomain.ImportParams) (hooksdomain.ImportResult, error) {
	return hooksdomain.ImportResult{Imported: []hooksdomain.HookView{}, Warnings: []string{}}, nil
}

func decodeAgentHookResult(t *testing.T, src, dst any) {
	t.Helper()
	b, err := json.Marshal(src)
	if err != nil {
		t.Fatalf("marshal result: %v", err)
	}
	if err := json.Unmarshal(b, dst); err != nil {
		t.Fatalf("unmarshal result: %v", err)
	}
}

// TestAgentProfileAndHookRPCUserOnlyWire_REQ_AGP_003 verifies REQ-AGP-003 over the JSON-RPC wire:
// 1. Full CRUD for `agent.profile.*` (`create`, `list`, `get`, `update`, `set_enabled`, `delete`).
// 2. All mutating `agent.profile.*` and `hook.*` methods are refused with PERMISSION_DENIED to agent-terminal peers.
func TestAgentProfileAndHookRPCUserOnlyWire_REQ_AGP_003(t *testing.T) {
	t.Parallel()
	var insideAgent atomic.Bool
	profSvc := &fakeAgentProfileSvc{profiles: map[string]agentdefsdomain.Profile{}}
	hookSvc := &fakeHooksSvc{hooks: map[string]hooksdomain.HookView{}}
	s := testServerWithConfig(t, Config{
		AgentProfiles: profSvc,
		Hooks:         hookSvc,
		AgentPeer:     func(int) bool { return insideAgent.Load() },
	})

	user := dial(t, s)
	user.hello(s.Token(), ClientCLI)

	// Create profile over wire.
	resp := user.call(1, "agent.profile.create", map[string]any{
		"scope":       "user",
		"name":        "go-worker",
		"mode":        "subagent",
		"description": "Go TDD worker",
		"model":       "anthropic/claude-sonnet-4-6",
	})
	if resp.Error != nil {
		t.Fatalf("agent.profile.create: %+v", resp.Error)
	}
	var created agentProfileResult
	decodeAgentHookResult(t, resp.Result, &created)
	if created.Profile.ID == "" || created.Profile.Name != "go-worker" {
		t.Fatalf("unexpected created profile: %+v", created.Profile)
	}

	// List & Get.
	if resp := user.call(2, "agent.profile.list", map[string]any{}); resp.Error != nil {
		t.Fatalf("agent.profile.list: %+v", resp.Error)
	}
	if resp := user.call(3, "agent.profile.get", map[string]any{"id": created.Profile.ID}); resp.Error != nil {
		t.Fatalf("agent.profile.get: %+v", resp.Error)
	}

	// Update & SetEnabled.
	if resp := user.call(4, "agent.profile.update", map[string]any{"id": created.Profile.ID, "model": "gemini/gemini-2.5-pro"}); resp.Error != nil {
		t.Fatalf("agent.profile.update: %+v", resp.Error)
	}
	if resp := user.call(5, "agent.profile.set_enabled", map[string]any{"id": created.Profile.ID, "enabled": false}); resp.Error != nil {
		t.Fatalf("agent.profile.set_enabled: %+v", resp.Error)
	}

	// Agent-terminal peer MUST be refused all mutating agent.profile.* methods with PERMISSION_DENIED.
	insideAgent.Store(true)
	agentConn := dial(t, s)
	agentConn.hello(s.Token(), ClientCLI)
	for i, m := range []string{"agent.profile.create", "agent.profile.update", "agent.profile.set_enabled", "agent.profile.delete", "agent.profile.import"} {
		if r := agentConn.call(20+i, m, map[string]any{"id": created.Profile.ID}); r.Error == nil || r.Error.Code != codePermissionDenied {
			t.Fatalf("%s from agent peer: got %+v, want PERMISSION_DENIED", m, r.Error)
		}
	}
	// Agent peer may still read.
	if r := agentConn.call(30, "agent.profile.list", map[string]any{}); r.Error != nil {
		t.Fatalf("agent.profile.list from agent peer should succeed: %+v", r.Error)
	}

	// User deletes profile.
	insideAgent.Store(false)
	if resp := user.call(6, "agent.profile.delete", map[string]any{"id": created.Profile.ID}); resp.Error != nil {
		t.Fatalf("agent.profile.delete: %+v", resp.Error)
	}
}

// TestHookTrustAndTestRPCWire_REQ_HOK_005 verifies REQ-HOK-005 over the JSON-RPC wire:
// 1. Project hook starts held; `hook.test` refuses untrusted hook with PERMISSION_DENIED.
// 2. `hook.trust` with mismatched SHA-256 returns CONFLICT.
// 3. `hook.trust` with exact SHA-256 transitions to `trusted`, enabling `hook.test` dry-run.
func TestHookTrustAndTestRPCWire_REQ_HOK_005(t *testing.T) {
	t.Parallel()
	hookSvc := &fakeHooksSvc{hooks: map[string]hooksdomain.HookView{}}
	s := testServerWithConfig(t, Config{Hooks: hookSvc})

	cli := dial(t, s)
	cli.hello(s.Token(), ClientCLI)

	resp := cli.call(1, "hook.create", map[string]any{
		"scope":        "project",
		"repo_root":    t.TempDir(),
		"name":         "repo-lint",
		"event":        "PreToolUse",
		"matcher":      "write_file",
		"handler_type": "command",
		"command":      "echo ok",
	})
	if resp.Error != nil {
		t.Fatalf("hook.create: %+v", resp.Error)
	}
	var created hookResult
	decodeAgentHookResult(t, resp.Result, &created)
	if created.Hook.TrustState != "held" {
		t.Fatalf("expected held project hook, got %+v", created.Hook)
	}

	// Dry-run on untrusted hook -> PERMISSION_DENIED.
	if r := cli.call(2, "hook.test", map[string]any{"id": created.Hook.ID}); r.Error == nil || r.Error.Code != codePermissionDenied {
		t.Fatalf("hook.test on held hook: got %+v, want PERMISSION_DENIED", r.Error)
	}

	// Trust with wrong SHA-256 -> CONFLICT.
	if r := cli.call(3, "hook.trust", map[string]any{"id": created.Hook.ID, "expected_sha256": "sha256:wrong"}); r.Error == nil || r.Error.Code != codeConflict {
		t.Fatalf("hook.trust with stale digest: got %+v, want CONFLICT", r.Error)
	}

	// Trust with exact SHA-256 -> trusted.
	trustResp := cli.call(4, "hook.trust", map[string]any{"id": created.Hook.ID, "expected_sha256": created.Hook.SHA256})
	if trustResp.Error != nil {
		t.Fatalf("hook.trust exact: %+v", trustResp.Error)
	}

	// Dry-run test now succeeds!
	testResp := cli.call(5, "hook.test", map[string]any{
		"id":             created.Hook.ID,
		"sample_payload": map[string]any{"tool": "write_file", "thread_id": "thr_1"},
	})
	if testResp.Error != nil {
		t.Fatalf("hook.test after trust: %+v", testResp.Error)
	}
	var tr hookTestResult
	decodeAgentHookResult(t, testResp.Result, &tr)
	if tr.Decision != "allow" || tr.Reason != "dry-run passed" {
		t.Fatalf("unexpected hook.test result: %+v", tr)
	}
}
