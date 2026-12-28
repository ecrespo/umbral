package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

type fakeAgentsHooksDaemon struct {
	*fakeDaemon
	profiles []ports.AgentProfile
	hooks    []ports.HookView
	ctxUsage ports.ContextUsage

	createdProfiles []ports.AgentProfileCreate
	toggledProfiles map[string]bool
	deletedProfiles []string
	importedDirs    []string
	activeThreadSet map[string]string

	createdHooks []ports.HookCreate
	trustedHooks map[string]string
	testedHooks  []string
	toggledHooks map[string]bool
	deletedHooks []string
}

func (f *fakeAgentsHooksDaemon) ListAgentProfiles(_ context.Context, _ string, _ bool) ([]ports.AgentProfile, error) {
	out := make([]ports.AgentProfile, len(f.profiles))
	copy(out, f.profiles)
	return out, nil
}

func (f *fakeAgentsHooksDaemon) CreateAgentProfile(_ context.Context, req ports.AgentProfileCreate) (ports.AgentProfile, error) {
	f.createdProfiles = append(f.createdProfiles, req)
	p := ports.AgentProfile{
		ID:             "agp_new",
		Name:           req.Name,
		Scope:          req.Scope,
		Mode:           req.Mode,
		Description:    req.Description,
		Model:          req.Model,
		FallbackModels: req.FallbackModels,
		LocalOnly:      req.LocalOnly,
		Isolation:      req.Isolation,
		SystemPrompt:   req.SystemPrompt,
		Enabled:        true,
	}
	f.profiles = append(f.profiles, p)
	return p, nil
}

func (f *fakeAgentsHooksDaemon) SetAgentProfileEnabled(_ context.Context, id string, enabled bool) (ports.AgentProfile, error) {
	if f.toggledProfiles == nil {
		f.toggledProfiles = map[string]bool{}
	}
	f.toggledProfiles[id] = enabled
	for i := range f.profiles {
		if f.profiles[i].ID == id {
			f.profiles[i].Enabled = enabled
			return f.profiles[i], nil
		}
	}
	return ports.AgentProfile{ID: id, Enabled: enabled}, nil
}

func (f *fakeAgentsHooksDaemon) DeleteAgentProfile(_ context.Context, id string) (bool, error) {
	f.deletedProfiles = append(f.deletedProfiles, id)
	for i := range f.profiles {
		if f.profiles[i].ID == id {
			f.profiles = append(f.profiles[:i], f.profiles[i+1:]...)
			return true, nil
		}
	}
	return true, nil
}

func (f *fakeAgentsHooksDaemon) ImportAgentProfiles(_ context.Context, srcDir, _, _ string) (ports.AgentProfileImportResult, error) {
	f.importedDirs = append(f.importedDirs, srcDir)
	p := ports.AgentProfile{ID: "agp_imp", Name: "imported-reviewer", Scope: "project", Mode: "subagent", Enabled: true}
	f.profiles = append(f.profiles, p)
	return ports.AgentProfileImportResult{Imported: []ports.AgentProfile{p}}, nil
}

func (f *fakeAgentsHooksDaemon) SetThreadAgentProfile(_ context.Context, threadID, profileName string) error {
	if f.activeThreadSet == nil {
		f.activeThreadSet = map[string]string{}
	}
	f.activeThreadSet[threadID] = profileName
	return nil
}

func (f *fakeAgentsHooksDaemon) ListHooks(_ context.Context, _ string, _ bool) ([]ports.HookView, error) {
	out := make([]ports.HookView, len(f.hooks))
	copy(out, f.hooks)
	return out, nil
}

func (f *fakeAgentsHooksDaemon) CreateHook(_ context.Context, req ports.HookCreate) (ports.HookView, error) {
	f.createdHooks = append(f.createdHooks, req)
	h := ports.HookView{
		ID:          "hok_new",
		Name:        req.Name,
		Scope:       req.Scope,
		Event:       req.Event,
		Matcher:     req.Matcher,
		HandlerType: req.HandlerType,
		Command:     req.Command,
		Enabled:     true,
		SHA256:      "deadbeef00112233",
		TrustState:  "trusted",
	}
	f.hooks = append(f.hooks, h)
	return h, nil
}

func (f *fakeAgentsHooksDaemon) SetHookEnabled(_ context.Context, id string, enabled bool) (ports.HookView, error) {
	if f.toggledHooks == nil {
		f.toggledHooks = map[string]bool{}
	}
	f.toggledHooks[id] = enabled
	for i := range f.hooks {
		if f.hooks[i].ID == id {
			f.hooks[i].Enabled = enabled
			return f.hooks[i], nil
		}
	}
	return ports.HookView{ID: id, Enabled: enabled}, nil
}

func (f *fakeAgentsHooksDaemon) TrustHook(_ context.Context, id, sha256 string) (ports.HookView, error) {
	if f.trustedHooks == nil {
		f.trustedHooks = map[string]string{}
	}
	f.trustedHooks[id] = sha256
	for i := range f.hooks {
		if f.hooks[i].ID == id {
			f.hooks[i].TrustState = "trusted"
			return f.hooks[i], nil
		}
	}
	return ports.HookView{ID: id, TrustState: "trusted"}, nil
}

func (f *fakeAgentsHooksDaemon) TestHook(_ context.Context, id, _, _, _ string) (ports.HookTestResult, error) {
	f.testedHooks = append(f.testedHooks, id)
	return ports.HookTestResult{
		Decision:       "allow",
		Reason:         "dry-run ok",
		StdoutRedacted: "lint clean",
		DurationMs:     12,
	}, nil
}

func (f *fakeAgentsHooksDaemon) DeleteHook(_ context.Context, id string) (bool, error) {
	f.deletedHooks = append(f.deletedHooks, id)
	for i := range f.hooks {
		if f.hooks[i].ID == id {
			f.hooks = append(f.hooks[:i], f.hooks[i+1:]...)
			return true, nil
		}
	}
	return true, nil
}

func (f *fakeAgentsHooksDaemon) InspectThreadContext(_ context.Context, threadID string) (ports.ContextUsage, error) {
	out := f.ctxUsage
	out.ThreadID = threadID
	return out, nil
}

func typeText(h *harness, s string) {
	for _, r := range s {
		h.step(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestUmbralCodeAgentsAndHooksManagers_REQ_TUI_013(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.openSession()

	fd := &fakeAgentsHooksDaemon{
		fakeDaemon: h.daemon,
		profiles: []ports.AgentProfile{
			{
				ID:          "agp_builtin_build",
				Name:        "build",
				Scope:       "builtin",
				Mode:        "primary",
				Description: "Default implementation agent",
				Model:       "anthropic/claude-sonnet-4-5",
				Isolation:   "inherit",
				Enabled:     true,
			},
			{
				ID:             "agp_user_plan",
				Name:           "plan",
				Scope:          "user",
				Mode:           "primary",
				Description:    "Read-only planner",
				Model:          "google/gemini-2.5-pro",
				FallbackModels: []string{"openai/o3"},
				Isolation:      "inherit",
				Enabled:        true,
			},
			{
				ID:          "agp_proj_local",
				Name:        "local-explorer",
				Scope:       "project",
				Mode:        "subagent",
				Description: "Local-only fast explorer",
				Model:       "ollama/qwen2.5-coder:32b",
				LocalOnly:   true,
				Isolation:   "worktree",
				Enabled:     true,
			},
		},
		hooks: []ports.HookView{
			{
				ID:          "hok_proj_fmt",
				Name:        "go-fmt-check",
				Scope:       "project",
				Event:       "PostToolUse",
				Matcher:     "edit_file",
				HandlerType: "command",
				Command:     "gofmt -l .",
				SHA256:      "abcdef0123456789abcdef0123456789",
				TrustState:  "held",
				Enabled:     true,
			},
		},
		ctxUsage: ports.ContextUsage{
			AgentProfile: "build",
			Model:        "anthropic/claude-sonnet-4-5",
			WindowTokens: 200_000,
			UsedTokens:   24_000,
			FreeTokens:   176_000,
			UsedPercent:  12.0,
			Subagents: []ports.ContextSubagentEntry{
				{
					ThreadID:     "thr_sub_1",
					AgentProfile: "local-explorer",
					Model:        "ollama/qwen2.5-coder:32b",
					WorktreeID:   "wt_01",
					State:        "completed",
					TokensUsed:   4200,
				},
			},
		},
	}
	h.m.daemon = fd
	h.m.agent.threadID = "thr_main"
	h.m.agent.mode = true
	h.m.agent.open = true

	// 1. Open `/agents` via slash command and verify multi-provider badges.
	h.m.agent.setInput("/agents")
	if cmd := h.m.sendInput(); cmd != nil {
		h.step(cmd())
	}
	if !h.m.AgentsManagerOpen() {
		t.Fatal("/agents did not open Agents Manager")
	}
	rendered := strings.Join(h.m.renderAgentsManagerLines(110, 30), "\n")
	for _, want := range []string{"Agent & Subagent Profiles", "build", "plan", "local-explorer", "ollama/qwen2.5-coder:32b", "[local]", "[worktree]"} {
		if !strings.Contains(rendered, want) {
			t.Errorf("Agents Manager view missing %q:\n%s", want, rendered)
		}
	}

	// 2. Toggle enable/disable [e] on selected profile.
	cmd := h.m.handleAgentsManagerKey(tea.KeyPressMsg{Code: 'e', Text: "e"})
	if cmd == nil {
		t.Fatal("expected toggle cmd on [e]")
	}
	h.step(cmd())
	if got, ok := fd.toggledProfiles["agp_builtin_build"]; !ok || got {
		t.Fatalf("expected agp_builtin_build disabled, got ok=%v enabled=%v", ok, got)
	}

	// 3. Built-in delete is refused; user profile delete succeeds.
	_ = h.m.handleAgentsManagerKey(tea.KeyPressMsg{Code: 'd', Text: "d"})
	if h.m.agent.agentsMgr.err == nil {
		t.Fatal("expected error when attempting to delete built-in profile")
	}
	h.m.handleAgentsManagerKey(tea.KeyPressMsg{Code: tea.KeyDown})
	cmd = h.m.handleAgentsManagerKey(tea.KeyPressMsg{Code: 'd', Text: "d"})
	if cmd != nil {
		h.step(cmd())
	}
	if len(fd.deletedProfiles) != 1 || fd.deletedProfiles[0] != "agp_user_plan" {
		t.Fatalf("deletedProfiles = %v, want [agp_user_plan]", fd.deletedProfiles)
	}

	// 4. Create a new profile via [n] form with provider/model, local_only, and worktree isolation.
	h.m.handleAgentsManagerKey(tea.KeyPressMsg{Code: 'n', Text: "n"})
	typeText(h, "tdd-worker")
	h.step(tea.KeyPressMsg{Code: tea.KeyTab}) // description
	typeText(h, "Writes tests first")
	h.step(tea.KeyPressMsg{Code: tea.KeyTab}) // mode (keep default subagent)
	h.step(tea.KeyPressMsg{Code: tea.KeyTab}) // model
	typeText(h, "openai/o3")
	h.step(tea.KeyPressMsg{Code: tea.KeyTab}) // fallbacks
	typeText(h, "ollama/qwen2.5:32b")
	h.step(tea.KeyPressMsg{Code: tea.KeyTab}) // isolation
	// replace "inherit" with "worktree"
	h.m.agent.agentsMgr.formFields[afIsolation] = []rune("worktree")
	h.step(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl}) // toggle local_only
	h.step(tea.KeyPressMsg{Code: tea.KeyTab})            // system prompt
	typeText(h, "Always write failing tests first.")
	submitCmd := h.m.handleAgentsManagerKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if submitCmd == nil {
		t.Fatal("expected create submit cmd")
	}
	h.step(submitCmd())
	if len(fd.createdProfiles) != 1 {
		t.Fatalf("createdProfiles = %d, want 1", len(fd.createdProfiles))
	}
	cp := fd.createdProfiles[0]
	if cp.Name != "tdd-worker" || cp.Model != "openai/o3" || !cp.LocalOnly || cp.Isolation != "worktree" {
		t.Fatalf("unexpected created profile: %+v", cp)
	}

	// 5. Import foreign profile via [i].
	h.m.handleAgentsManagerKey(tea.KeyPressMsg{Code: 'i', Text: "i"})
	impCmd := h.m.handleAgentsManagerKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if impCmd != nil {
		h.step(impCmd())
	}
	if len(fd.importedDirs) != 1 || fd.importedDirs[0] != ".claude/agents" {
		t.Fatalf("importedDirs = %v, want [.claude/agents]", fd.importedDirs)
	}

	// 6. Close with Esc and re-open with Alt+G.
	h.step(tea.KeyPressMsg{Code: tea.KeyEscape})
	if h.m.AgentsManagerOpen() {
		t.Fatal("Esc did not close Agents Manager")
	}
	h.step(tea.KeyPressMsg{Code: 'g', Mod: tea.ModAlt})
	if !h.m.AgentsManagerOpen() {
		t.Fatal("Alt+G did not open Agents Manager")
	}
	h.step(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 7. `/agent local-explorer` sets thread profile; Tab cycles primary profiles; @agent:<name> expands.
	h.m.agent.setInput("/agent local-explorer")
	if cmd := h.m.sendInput(); cmd != nil {
		h.step(cmd())
	}
	if fd.activeThreadSet["thr_main"] != "local-explorer" {
		t.Fatalf("activeThreadSet[thr_main] = %q, want local-explorer", fd.activeThreadSet["thr_main"])
	}

	h.m.agent.profilesCache = []ports.AgentProfile{
		{Name: "build", Mode: "primary", Enabled: true},
		{Name: "plan", Mode: "primary", Enabled: true},
	}
	h.m.agent.activeProfile = "build"
	h.m.agent.clearInput()
	if cmd := h.m.handleAgentKey(tea.KeyPressMsg{Code: tea.KeyTab}); cmd != nil {
		h.step(cmd())
	}
	if h.m.agent.activeProfile != "plan" {
		t.Fatalf("Tab cycle activeProfile = %q, want plan", h.m.agent.activeProfile)
	}

	expanded := expandAgentMention("@agent:sec-reviewer audit internal/hooks")
	if !strings.Contains(expanded, "delegate_subagent") || !strings.Contains(expanded, "sec-reviewer") {
		t.Fatalf("unexpected @agent expansion: %q", expanded)
	}

	// 8. `/hooks` overlay: SHA-256 trust confirmation [t]->[y], dry-run test [x], create [n], toggle [e], delete [d].
	h.m.agent.setInput("/hooks")
	if cmd := h.m.sendInput(); cmd != nil {
		h.step(cmd())
	}
	if !h.m.HooksManagerOpen() {
		t.Fatal("/hooks did not open Hooks Manager")
	}
	hooksView := strings.Join(h.m.renderHooksManagerLines(110, 30), "\n")
	for _, want := range []string{"Declarative Lifecycle Hooks", "go-fmt-check", "[HELD]", "abcdef0123456789abcdef0123456789"} {
		if !strings.Contains(hooksView, want) {
			t.Errorf("Hooks Manager view missing %q:\n%s", want, hooksView)
		}
	}
	// Trust confirmation
	h.m.handleHooksManagerKey(tea.KeyPressMsg{Code: 't', Text: "t"})
	confirmView := strings.Join(h.m.renderHooksManagerLines(110, 30), "\n")
	if !strings.Contains(confirmView, "CONFIRM TRUST? Pin this exact SHA-256 digest?") {
		t.Fatalf("trust confirmation prompt missing:\n%s", confirmView)
	}
	if cmd := h.m.handleHooksManagerKey(tea.KeyPressMsg{Code: 'y', Text: "y"}); cmd != nil {
		h.step(cmd())
	}
	if fd.trustedHooks["hok_proj_fmt"] != "abcdef0123456789abcdef0123456789" {
		t.Fatalf("trustedHooks = %v", fd.trustedHooks)
	}
	// Dry-run test
	if cmd := h.m.handleHooksManagerKey(tea.KeyPressMsg{Code: 'x', Text: "x"}); cmd != nil {
		h.step(cmd())
	}
	if len(fd.testedHooks) != 1 || fd.testedHooks[0] != "hok_proj_fmt" {
		t.Fatalf("testedHooks = %v", fd.testedHooks)
	}
	testedView := strings.Join(h.m.renderHooksManagerLines(110, 30), "\n")
	if !strings.Contains(testedView, "Dry-Run: decision=allow") || !strings.Contains(testedView, "dry-run ok") {
		t.Fatalf("dry-run result missing from view:\n%s", testedView)
	}
	h.step(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 9. `/context` overlay renders active agent profile and delegated subagents (REQ-AGP-006).
	h.m.agent.setInput("/context")
	if cmd := h.m.sendInput(); cmd != nil {
		h.step(cmd())
	}
	ctxRendered := strings.Join(h.m.renderContextUsageLines(120, 35), "\n")
	for _, want := range []string{"Agent profile: build", "Subagents · delegated (REQ-AGP-006)", "local-explorer", "ollama/qwen2.5-coder:32b", "wt:wt_01"} {
		if !strings.Contains(ctxRendered, want) {
			t.Errorf("/context view missing %q:\n%s", want, ctxRendered)
		}
	}
}

type fakeAgentSettingsDaemon struct {
	*fakeAgentsHooksDaemon
	lastPatch *ports.SettingsPatch
}

func (f *fakeAgentSettingsDaemon) SettingsGet(_ context.Context) (ports.FullConfigView, error) {
	return ports.FullConfigView{}, nil
}

func (f *fakeAgentSettingsDaemon) SettingsUpdate(_ context.Context, sp *ports.SettingsPatch, _ *ports.ModelsPatch, _ string) (ports.SettingsUpdateResult, error) {
	f.lastPatch = sp
	return ports.SettingsUpdateResult{AppliedLive: []string{"agents.default_profile"}}, nil
}

func (f *fakeAgentSettingsDaemon) OnboardingComplete(_ context.Context, _ ports.OnboardingCompleteRequest) (ports.OnboardingCompleteResult, error) {
	return ports.OnboardingCompleteResult{}, nil
}

// TestDefaultAgentProfilesAndMarkdownMaterialization_REQ_AGP_007 verifies:
// 1. Agents Manager shows declarative `.md` FilePath for the selected profile.
// 2. Pressing [c] materializes a built-in profile into editable user-scope `.md`.
// 3. Pressing [s] sets `[agents] default_profile` (or `default_subagent_profile`) live.
// 4. `/agents init` materializes all built-in profiles into user-scope `.md` files.
func TestDefaultAgentProfilesAndMarkdownMaterialization_REQ_AGP_007(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	base := &fakeAgentsHooksDaemon{
		fakeDaemon: h.daemon,
		profiles: []ports.AgentProfile{
			{
				ID:          "agp_builtin_orchestrator",
				Name:        "orchestrator",
				Scope:       "builtin",
				FilePath:    "builtin:umbral/agents/orchestrator.md",
				Mode:        "orchestrator",
				Runtime:     "native",
				ModelClass:  "plan",
				Description: "Plans and delegates tasks",
				Enabled:     true,
			},
			{
				ID:          "agp_builtin_coder",
				Name:        "coder",
				Scope:       "builtin",
				FilePath:    "builtin:umbral/agents/coder.md",
				Mode:        "subagent",
				Runtime:     "native",
				ModelClass:  "code",
				Description: "Implements code and tests",
				Enabled:     true,
			},
		},
	}
	fd := &fakeAgentSettingsDaemon{fakeAgentsHooksDaemon: base}
	h.m.daemon = fd
	h.openSession()

	h.m.agent.setInput("/agents")
	if cmd := h.m.sendInput(); cmd != nil {
		h.step(cmd())
	}

	view := strings.Join(h.m.renderAgentsManagerLines(130, 30), "\n")
	if !strings.Contains(view, "File:") || !strings.Contains(view, "builtin:umbral/agents/orchestrator.md") {
		t.Fatalf("Agents Manager missing FilePath readout:\n%s", view)
	}

	// [c] copies selected built-in profile to user-scope .md.
	if cmd := h.m.handleAgentsManagerKey(tea.KeyPressMsg{Code: 'c', Text: "c"}); cmd != nil {
		h.step(cmd())
	}
	if len(base.createdProfiles) != 1 || base.createdProfiles[0].Scope != "user" || base.createdProfiles[0].Name != "orchestrator" {
		t.Fatalf("expected [c] to materialize user-scope orchestrator.md, got %+v", base.createdProfiles)
	}

	// [s] sets default_profile for orchestrator.
	if cmd := h.m.handleAgentsManagerKey(tea.KeyPressMsg{Code: 's', Text: "s"}); cmd != nil {
		h.step(cmd())
	}
	if fd.lastPatch == nil || fd.lastPatch.DefaultAgentProfile == nil || *fd.lastPatch.DefaultAgentProfile != "orchestrator" {
		t.Fatalf("[s] did not set default_profile=orchestrator: %+v", fd.lastPatch)
	}

	// Select coder (mode=subagent) and press [s] -> sets default_subagent_profile.
	h.m.handleAgentsManagerKey(tea.KeyPressMsg{Code: tea.KeyDown})
	if cmd := h.m.handleAgentsManagerKey(tea.KeyPressMsg{Code: 's', Text: "s"}); cmd != nil {
		h.step(cmd())
	}
	if fd.lastPatch == nil || fd.lastPatch.DefaultSubagentProfile == nil || *fd.lastPatch.DefaultSubagentProfile != "coder" {
		t.Fatalf("[s] on subagent did not set default_subagent_profile=coder: %+v", fd.lastPatch)
	}

	// Close manager and run `/agents init` to materialize all built-in profiles at once.
	h.step(tea.KeyPressMsg{Code: tea.KeyEscape})
	base.createdProfiles = nil
	h.m.agent.setInput("/agents init")
	if cmd := h.m.sendInput(); cmd != nil {
		h.step(cmd())
	}
	if len(base.createdProfiles) != 2 {
		t.Fatalf("/agents init created %d profiles, want 2: %+v", len(base.createdProfiles), base.createdProfiles)
	}
}
