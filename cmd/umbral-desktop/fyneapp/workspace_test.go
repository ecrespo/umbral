package fyneapp_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"unicode"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
	deskports "github.com/ecrespo/umbral/internal/desktop/ports"
)

type fakeBridge struct {
	mu                sync.Mutex
	handlers          map[string]func(json.RawMessage) (json.RawMessage, error)
	threadsFn         func(string) ([]desktop.ThreadRow, error)
	mcpToolsFn        func(string) (desktop.McpListing, error)
	trustMcpFn        func(string, string) (json.RawMessage, error)
	addMcpFn          func(desktop.McpAddParams) error
	removeMcpFn       func(string) error
	modelsFn          func(bool) ([]desktop.ModelView, error)
	defaultModelFn    func() (string, error)
	setThreadModelFn  func(string, string) error
	setThreadModeFn   func(string, string) error
	setThreadBudgetFn func(string, int64) error
	forkThreadFn      func(string) (string, error)
	compactThreadFn   func(string, string) (desktop.CompactResultView, error)
	threadContextFn   func(string) (desktop.ContextUsageView, error)
	skillsFn          func() ([]desktop.SkillView, error)
	inspectSkillFn    func(string) (desktop.SkillManifestView, error)
	installSkillFn    func(string, string, bool) error
	setSkillEnabledFn func(string, bool) error
	removeSkillFn     func(string) error
	authStatusFn      func() ([]desktop.ProviderAuthView, error)
	authSetKeyFn      func(string, string) error
	authDelKeyFn      func(string) error
	authStartFn       func(string) (desktop.OAuthFlowView, error)
	authPollFn        func(string) (desktop.OAuthFlowView, error)
	authCancelFn      func(string) error
	authLogoutFn      func(string) error
	providerTestFn    func(string) (desktop.ProviderTestResult, error)
	configReloadFn    func() error
	usageSummaryFn    func(string) (desktop.UsageSummaryView, error)
	cfgHistoryFn      func(int) ([]desktop.ConfigRevisionView, error)
	cfgSnapshotFn     func(string) (desktop.ConfigRevisionView, bool, error)
	cfgRollbackFn     func(string) error
	wsCtxItems        []desktop.WorkspaceContextItemView
	wsCtxSeq          int
	recItems          []desktop.RecordingView
	recSeq            int
	sshHosts          map[string]desktop.SSHHostView
	sshDiscovered     []desktop.SSHHostView
	sshForwards       []desktop.SSHForwardView
	agentProfiles     []desktop.AgentProfileView
	hooks             []desktop.HookView
	activeAgentSet    map[string]string
	trustedHooks      map[string]string
	testedHooks       []string
	importedAgentDirs []string
	onInput           func(string, string)
	calls             []string
	attached          []string
	detached          []string
	inputs            []string
	resizes           []string
	indexRoots        []desktop.IndexRootStatusView
	lastIndexQuery    string
	fullConfig        desktop.FullConfigView
	settingsUpdates   int
	lastModelsPatch   *desktop.ModelsPatchParams
	onboardingCommits []desktop.OnboardingCompleteParams
	paneResizes       []string
	boundPanes        map[string][]desktop.BoundPaneView
	renamedThreads    map[string]string
	pinnedThreads     map[string]bool
	deletedThreads    []string
	takenOverThreads  map[string]bool
	threadsFilteredFn func(workspaceID, tabID, paneID string) ([]desktop.ThreadRow, error)
	createThreadFn    func(workspaceID, cwd, mode, model, title string, paneIDs []string) (string, error)
}

func newFakeBridge() *fakeBridge {
	return &fakeBridge{
		handlers: make(map[string]func(json.RawMessage) (json.RawMessage, error)),
	}
}

func (f *fakeBridge) Call(method string, params json.RawMessage) (json.RawMessage, error) {
	f.mu.Lock()
	f.calls = append(f.calls, method)
	h := f.handlers[method]
	f.mu.Unlock()
	if h == nil {
		return json.RawMessage(`{}`), nil
	}
	return h(params)
}

func (f *fakeBridge) Attach(sessionID string, _, _ int) error {
	f.mu.Lock()
	f.attached = append(f.attached, sessionID)
	f.mu.Unlock()
	return nil
}

func (f *fakeBridge) Detach(sessionID string) error {
	f.mu.Lock()
	f.detached = append(f.detached, sessionID)
	f.mu.Unlock()
	return nil
}

func (f *fakeBridge) Input(sessionID, data string) error {
	f.mu.Lock()
	f.inputs = append(f.inputs, sessionID+":"+data)
	fn := f.onInput
	f.mu.Unlock()
	if fn != nil {
		fn(sessionID, data)
	}
	return nil
}

func (f *fakeBridge) Resize(sessionID string, _, _ int) error {
	f.mu.Lock()
	f.resizes = append(f.resizes, sessionID)
	f.mu.Unlock()
	return nil
}

func (f *fakeBridge) Threads(workspaceID string) ([]desktop.ThreadRow, error) {
	f.mu.Lock()
	fn := f.threadsFn
	f.mu.Unlock()
	if fn == nil {
		return nil, nil
	}
	return fn(workspaceID)
}

func (f *fakeBridge) McpTools(name string) (desktop.McpListing, error) {
	f.mu.Lock()
	fn := f.mcpToolsFn
	f.mu.Unlock()
	if fn == nil {
		return desktop.McpListing{}, nil
	}
	return fn(name)
}

func (f *fakeBridge) TrustMcp(name, digest string) (json.RawMessage, error) {
	f.mu.Lock()
	fn := f.trustMcpFn
	f.mu.Unlock()
	if fn == nil {
		return json.RawMessage(`{}`), nil
	}
	return fn(name, digest)
}

func (f *fakeBridge) AddMcpServer(p desktop.McpAddParams) error {
	f.mu.Lock()
	fn := f.addMcpFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(p)
}

func (f *fakeBridge) RemoveMcpServer(name string) error {
	f.mu.Lock()
	fn := f.removeMcpFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(name)
}

func (f *fakeBridge) Models(refresh bool) ([]desktop.ModelView, error) {
	f.mu.Lock()
	fn := f.modelsFn
	f.mu.Unlock()
	if fn == nil {
		return nil, nil
	}
	return fn(refresh)
}

func (f *fakeBridge) DefaultModel() (string, error) {
	f.mu.Lock()
	fn := f.defaultModelFn
	f.mu.Unlock()
	if fn == nil {
		return "", nil
	}
	return fn()
}

func (f *fakeBridge) SetThreadModel(threadID, model string) error {
	f.mu.Lock()
	fn := f.setThreadModelFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(threadID, model)
}

func (f *fakeBridge) SetThreadMode(threadID, mode string) error {
	f.mu.Lock()
	fn := f.setThreadModeFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(threadID, mode)
}

func (f *fakeBridge) SetThreadBudget(threadID string, budgetTokens int64) error {
	f.mu.Lock()
	fn := f.setThreadBudgetFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(threadID, budgetTokens)
}

func (f *fakeBridge) ForkThread(threadID string) (string, error) {
	f.mu.Lock()
	fn := f.forkThreadFn
	f.mu.Unlock()
	if fn == nil {
		return "", nil
	}
	return fn(threadID)
}

func (f *fakeBridge) CompactThread(threadID, focus string) (desktop.CompactResultView, error) {
	f.mu.Lock()
	fn := f.compactThreadFn
	f.mu.Unlock()
	if fn == nil {
		return desktop.CompactResultView{}, nil
	}
	return fn(threadID, focus)
}

func (f *fakeBridge) ThreadContext(threadID string) (desktop.ContextUsageView, error) {
	f.mu.Lock()
	fn := f.threadContextFn
	f.mu.Unlock()
	if fn == nil {
		return desktop.ContextUsageView{}, nil
	}
	return fn(threadID)
}

func (f *fakeBridge) SetThreadAgentProfile(threadID, profileName string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.activeAgentSet == nil {
		f.activeAgentSet = map[string]string{}
	}
	f.activeAgentSet[threadID] = profileName
	return nil
}

func (f *fakeBridge) AgentProfileList(_ string, _ bool) ([]desktop.AgentProfileView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]desktop.AgentProfileView, len(f.agentProfiles))
	copy(out, f.agentProfiles)
	return out, nil
}

func (f *fakeBridge) AgentProfileGet(id string) (desktop.AgentProfileView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range f.agentProfiles {
		if p.ID == id || p.Name == id {
			return p, nil
		}
	}
	return desktop.AgentProfileView{}, nil
}

func (f *fakeBridge) AgentProfileCreate(p desktop.AgentProfileCreateParams) (desktop.AgentProfileView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	created := desktop.AgentProfileView{
		ID:             "agp_created",
		Name:           p.Name,
		Scope:          p.Scope,
		RepoRoot:       p.RepoRoot,
		Mode:           p.Mode,
		Runtime:        p.Runtime,
		ACPAgent:       p.ACPAgent,
		Description:    p.Description,
		Model:          p.Model,
		FallbackModels: p.FallbackModels,
		LocalOnly:      p.LocalOnly,
		Isolation:      p.Isolation,
		Tools:          p.Tools,
		SystemPrompt:   p.SystemPrompt,
		Enabled:        true,
	}
	f.agentProfiles = append(f.agentProfiles, created)
	return created, nil
}

func (f *fakeBridge) AgentProfileUpdate(p desktop.AgentProfileUpdateParams) (desktop.AgentProfileView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.agentProfiles {
		if f.agentProfiles[i].ID == p.ID {
			f.agentProfiles[i].Description = p.Description
			f.agentProfiles[i].Model = p.Model
			f.agentProfiles[i].LocalOnly = p.LocalOnly
			f.agentProfiles[i].Isolation = p.Isolation
			return f.agentProfiles[i], nil
		}
	}
	return desktop.AgentProfileView{}, nil
}

func (f *fakeBridge) AgentProfileSetEnabled(id string, enabled bool) (desktop.AgentProfileView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.agentProfiles {
		if f.agentProfiles[i].ID == id {
			f.agentProfiles[i].Enabled = enabled
			return f.agentProfiles[i], nil
		}
	}
	return desktop.AgentProfileView{ID: id, Enabled: enabled}, nil
}

func (f *fakeBridge) AgentProfileDelete(id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.agentProfiles {
		if f.agentProfiles[i].ID == id {
			f.agentProfiles = append(f.agentProfiles[:i], f.agentProfiles[i+1:]...)
			return true, nil
		}
	}
	return true, nil
}

func (f *fakeBridge) AgentProfileImport(sourcePath, scope, _ string) (desktop.AgentProfileImportResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.importedAgentDirs = append(f.importedAgentDirs, sourcePath)
	p := desktop.AgentProfileView{ID: "agp_imp", Name: "imported-worker", Scope: scope, Mode: "subagent", Enabled: true}
	f.agentProfiles = append(f.agentProfiles, p)
	return desktop.AgentProfileImportResult{Imported: []desktop.AgentProfileView{p}}, nil
}

func (f *fakeBridge) HookList(_ string, _ bool) ([]desktop.HookView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]desktop.HookView, len(f.hooks))
	copy(out, f.hooks)
	return out, nil
}

func (f *fakeBridge) HookCreate(p desktop.HookCreateParams) (desktop.HookView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := desktop.HookView{
		ID:          "hok_created",
		Name:        p.Name,
		Scope:       p.Scope,
		Event:       p.Event,
		Matcher:     p.Matcher,
		HandlerType: p.HandlerType,
		Command:     p.Command,
		Model:       p.Model,
		LocalOnly:   p.LocalOnly,
		FailMode:    p.FailMode,
		SHA256:      "feedface00112233",
		TrustState:  "trusted",
		Enabled:     true,
	}
	f.hooks = append(f.hooks, h)
	return h, nil
}

func (f *fakeBridge) HookSetEnabled(id string, enabled bool) (desktop.HookView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.hooks {
		if f.hooks[i].ID == id {
			f.hooks[i].Enabled = enabled
			return f.hooks[i], nil
		}
	}
	return desktop.HookView{ID: id, Enabled: enabled}, nil
}

func (f *fakeBridge) HookTrust(id, expectedSHA256 string) (desktop.HookView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.trustedHooks == nil {
		f.trustedHooks = map[string]string{}
	}
	f.trustedHooks[id] = expectedSHA256
	for i := range f.hooks {
		if f.hooks[i].ID == id {
			f.hooks[i].TrustState = "trusted"
			f.hooks[i].TrustedSHA256 = expectedSHA256
			return f.hooks[i], nil
		}
	}
	return desktop.HookView{ID: id, TrustState: "trusted"}, nil
}

func (f *fakeBridge) HookTest(id, _, _, _ string) (desktop.HookTestResultView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.testedHooks = append(f.testedHooks, id)
	return desktop.HookTestResultView{
		Decision:       "allow",
		Reason:         "dry-run ok",
		StdoutRedacted: "gofmt clean",
		DurationMs:     11,
	}, nil
}

func (f *fakeBridge) HookDelete(id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.hooks {
		if f.hooks[i].ID == id {
			f.hooks = append(f.hooks[:i], f.hooks[i+1:]...)
			return true, nil
		}
	}
	return true, nil
}

func (f *fakeBridge) IndexStatus(_ string) ([]desktop.IndexRootStatusView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]desktop.IndexRootStatusView, len(f.indexRoots))
	copy(out, f.indexRoots)
	return out, nil
}

func (f *fakeBridge) IndexBuild(rootPath string, _ bool) (desktop.IndexBuildStatsView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	r := desktop.IndexRootStatusView{
		ID:         "idx_01",
		RootPath:   rootPath,
		State:      "ready",
		Mode:       "hybrid",
		EmbedModel: "ollama/nomic-embed-text",
		FileCount:  4,
		ChunkCount: 16,
	}
	f.indexRoots = []desktop.IndexRootStatusView{r}
	return desktop.IndexBuildStatsView{
		Root:          r,
		FilesAdded:    4,
		ChunksIndexed: 16,
		DurationMs:    32,
	}, nil
}

func (f *fakeBridge) IndexSearch(_, query string, _ int) (desktop.IndexSearchResultView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastIndexQuery = query
	return desktop.IndexSearchResultView{
		Mode:       "hybrid",
		EmbedModel: "ollama/nomic-embed-text",
		Hits: []desktop.IndexSearchHitView{
			{
				Path:      "internal/trust.go",
				Symbol:    "VerifyPin",
				Kind:      "func",
				StartLine: 10,
				EndLine:   20,
				Score:     0.0328,
				Snippet:   "func VerifyPin() {}",
			},
		},
	}, nil
}

func (f *fakeBridge) IndexClear(_ string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	had := len(f.indexRoots) > 0
	f.indexRoots = nil
	return had, nil
}

func (f *fakeBridge) SettingsGet() (desktop.FullConfigView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fullConfig.Settings.DesktopTheme == "" {
		f.fullConfig = desktop.FullConfigView{
			Settings: desktop.FullSettingsView{
				DesktopTheme:                 "Umbral Dark",
				DesktopLanguage:              "en",
				MaxConcurrentTurns:           3,
				DefaultBudgetTokens:          400000,
				IndexEnabled:                 true,
				IndexMaxFileBytes:            1 << 20,
				IndexMaxChunksPerRoot:        50000,
				IndexChunkLines:              80,
				IndexChunkOverlapLines:       12,
				ActiveAIPerMinute:            4,
				MaxMessageBytes:              4 << 20,
				NotificationsEnabled:         true,
				RetentionRawOutputDays:       30,
				RetentionPlainOutputDays:     180,
				RetentionClosedStructureDays: 30,
				RetentionAuditDays:           365,
				StallLocalS:                  120,
				StallRemoteS:                 30,
				WorktreeCommitTimeoutS:       60,
				HarnessProfile:               "default",
				HarnessDoomLoopThreshold:     3,
				HarnessDoomLoopWindow:        8,
				HarnessToolRepairConsecutive: 2,
				HarnessToolRepairPerTurn:     6,
				HarnessReadOnlyParallelLimit: 4,
				HarnessOffloadThresholdBytes: 16384,
				HarnessVerifyTimeoutS:        60,
				HarnessMaxVerifyRetries:      2,
			},
			Models: desktop.ModelsConfigView{
				Policy:           "local-first",
				BreakerFailures:  3,
				BreakerCooldownS: 60,
				Classes:          map[string][]string{},
			},
			Onboarding: desktop.OnboardingStatusView{
				Completed:       false,
				NeedsOnboarding: true,
				OllamaDetected:  true,
				OllamaModels:    []string{"qwen2.5-coder:14b", "nomic-embed-text"},
			},
			ConfigDir: "/tmp/umbral-config",
		}
	}
	return f.fullConfig, nil
}

func (f *fakeBridge) SettingsUpdate(sp *desktop.SettingsPatchParams, mp *desktop.ModelsPatchParams, _ string) (desktop.SettingsUpdateView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settingsUpdates++
	var live, restart []string
	if sp != nil {
		if sp.MaxMessageBytes != nil {
			f.fullConfig.Settings.MaxMessageBytes = *sp.MaxMessageBytes
			live = append(live, "api.max_message_bytes")
		}
		if sp.MaxConcurrentTurns != nil {
			f.fullConfig.Settings.MaxConcurrentTurns = *sp.MaxConcurrentTurns
			restart = append(restart, "agents.max_concurrent_turns")
		}
		if sp.DefaultBudgetTokens != nil {
			f.fullConfig.Settings.DefaultBudgetTokens = *sp.DefaultBudgetTokens
			restart = append(restart, "agents.default_budget_tokens")
		}
		if sp.IndexEnabled != nil {
			f.fullConfig.Settings.IndexEnabled = *sp.IndexEnabled
			restart = append(restart, "index.enabled")
		}
		if sp.IndexAllowRemoteEmbeddings != nil {
			f.fullConfig.Settings.IndexAllowRemoteEmbeddings = *sp.IndexAllowRemoteEmbeddings
			restart = append(restart, "index.allow_remote_embeddings")
		}
		if sp.ActiveAIEnabled != nil {
			f.fullConfig.Settings.ActiveAIEnabled = *sp.ActiveAIEnabled
			restart = append(restart, "active_ai.enabled")
		}
		if sp.NotificationsEnabled != nil {
			f.fullConfig.Settings.NotificationsEnabled = *sp.NotificationsEnabled
			restart = append(restart, "notifications.enabled")
		}
	}
	if mp != nil {
		cp := *mp
		f.lastModelsPatch = &cp
		if mp.Policy != nil {
			f.fullConfig.Models.Policy = *mp.Policy
		}
		if mp.Offline != nil {
			f.fullConfig.Models.Offline = *mp.Offline
		}
		if mp.MaxCostUSDPerThread != nil {
			f.fullConfig.Models.MaxCostUSDPerThread = *mp.MaxCostUSDPerThread
		}
		if len(mp.Classes) > 0 {
			if f.fullConfig.Models.Classes == nil {
				f.fullConfig.Models.Classes = map[string][]string{}
			}
			for k, v := range mp.Classes {
				f.fullConfig.Models.Classes[k] = v
			}
		}
		live = append(live, "models.toml")
	}
	return desktop.SettingsUpdateView{
		Settings:        f.fullConfig.Settings,
		Models:          f.fullConfig.Models,
		AppliedLive:     live,
		RestartRequired: restart,
		SnapshotRev:     "snap001",
	}, nil
}

func (f *fakeBridge) OnboardingComplete(req desktop.OnboardingCompleteParams) (desktop.OnboardingCompleteView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onboardingCommits = append(f.onboardingCommits, req)
	f.fullConfig.Onboarding.Completed = true
	f.fullConfig.Onboarding.NeedsOnboarding = false
	f.fullConfig.Settings.OnboardingCompleted = true
	if req.Language != "" {
		f.fullConfig.Settings.DesktopLanguage = req.Language
	}
	if req.Theme != "" {
		f.fullConfig.Settings.DesktopTheme = req.Theme
	}
	if req.Offline != nil {
		f.fullConfig.Models.Offline = *req.Offline
	}
	return desktop.OnboardingCompleteView{
		Onboarding:      f.fullConfig.Onboarding,
		Settings:        f.fullConfig.Settings,
		Models:          f.fullConfig.Models,
		RestartRequired: []string{},
		SnapshotRev:     "onb001",
	}, nil
}

func (f *fakeBridge) ResizePane(paneID string, ratio float64) error {
	f.mu.Lock()
	f.paneResizes = append(f.paneResizes, fmt.Sprintf("%s=%.2f", paneID, ratio))
	f.mu.Unlock()
	_, err := f.Call("pane.resize", json.RawMessage(fmt.Sprintf(`{"pane_id":%q,"ratio":%.4f}`, paneID, ratio)))
	return err
}

func (f *fakeBridge) CreateTab(workspaceID, label string) (string, error) {
	raw, err := f.Call("tab.create", json.RawMessage(fmt.Sprintf(`{"workspace_id":%q,"label":%q}`, workspaceID, label)))
	if err != nil {
		return "", err
	}
	var out struct {
		Tab struct {
			ID string `json:"id"`
		} `json:"tab"`
	}
	_ = json.Unmarshal(raw, &out)
	return out.Tab.ID, nil
}

func (f *fakeBridge) RenameTab(tabID, label string) error {
	_, err := f.Call("tab.rename", json.RawMessage(fmt.Sprintf(`{"tab_id":%q,"label":%q}`, tabID, label)))
	return err
}

func (f *fakeBridge) CloseTab(tabID string) error {
	_, err := f.Call("tab.close", json.RawMessage(fmt.Sprintf(`{"tab_id":%q}`, tabID)))
	return err
}

func (f *fakeBridge) RenameWorkspace(workspaceID, label string) error {
	_, err := f.Call("workspace.rename", json.RawMessage(fmt.Sprintf(`{"workspace_id":%q,"label":%q}`, workspaceID, label)))
	return err
}

func (f *fakeBridge) CloseWorkspace(workspaceID string) error {
	_, err := f.Call("workspace.close", json.RawMessage(fmt.Sprintf(`{"workspace_id":%q}`, workspaceID)))
	return err
}

func (f *fakeBridge) ThreadPanesList(threadID string) ([]desktop.BoundPaneView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]desktop.BoundPaneView(nil), f.boundPanes[threadID]...), nil
}

func (f *fakeBridge) ThreadArtifactsList(threadID string) ([]desktop.ThreadArtifactView, error) {
	raw, err := f.Call("thread.artifacts.list", json.RawMessage(fmt.Sprintf(`{"thread_id":%q}`, threadID)))
	if err != nil {
		return nil, err
	}
	var out struct {
		Artifacts []desktop.ThreadArtifactView `json:"artifacts"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out.Artifacts, nil
}

func (f *fakeBridge) ThreadPanesAttach(threadID string, paneIDs []string, primaryPaneID string) ([]desktop.BoundPaneView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.boundPanes == nil {
		f.boundPanes = map[string][]desktop.BoundPaneView{}
	}
	existing := f.boundPanes[threadID]
	seen := map[string]bool{}
	for _, bp := range existing {
		seen[bp.PaneID] = true
	}
	for _, pid := range paneIDs {
		if !seen[pid] {
			role := "attached"
			if len(existing) == 0 || pid == primaryPaneID {
				role = "primary"
			}
			existing = append(existing, desktop.BoundPaneView{PaneID: pid, Role: role})
			seen[pid] = true
		}
	}
	if primaryPaneID != "" {
		for i := range existing {
			if existing[i].PaneID == primaryPaneID {
				existing[i].Role = "primary"
			} else {
				existing[i].Role = "attached"
			}
		}
	}
	f.boundPanes[threadID] = existing
	return append([]desktop.BoundPaneView(nil), existing...), nil
}

func (f *fakeBridge) ThreadPanesDetach(threadID string, paneIDs []string) ([]desktop.BoundPaneView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	drop := map[string]bool{}
	for _, pid := range paneIDs {
		drop[pid] = true
	}
	var kept []desktop.BoundPaneView
	for _, bp := range f.boundPanes[threadID] {
		if !drop[bp.PaneID] {
			kept = append(kept, bp)
		}
	}
	f.boundPanes[threadID] = kept
	return append([]desktop.BoundPaneView(nil), kept...), nil
}

func (f *fakeBridge) ThreadsFiltered(workspaceID, tabID, paneID string) ([]desktop.ThreadRow, error) {
	f.mu.Lock()
	fn := f.threadsFilteredFn
	fallback := f.threadsFn
	f.mu.Unlock()
	if fn != nil {
		return fn(workspaceID, tabID, paneID)
	}
	if fallback != nil {
		return fallback(workspaceID)
	}
	return nil, nil
}

func (f *fakeBridge) CreateThreadWithPanes(workspaceID, cwd, mode, model, title string, paneIDs []string) (string, error) {
	f.mu.Lock()
	fn := f.createThreadFn
	f.mu.Unlock()
	if fn != nil {
		return fn(workspaceID, cwd, mode, model, title, paneIDs)
	}
	p, _ := json.Marshal(map[string]any{
		"workspace": workspaceID, "cwd": cwd, "mode": mode, "model": model, "title": title, "pane_ids": paneIDs,
	})
	raw, err := f.Call("thread.create", p)
	if err != nil {
		return "", err
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(raw, &out)
	if out.ID != "" && len(paneIDs) > 0 {
		_, _ = f.ThreadPanesAttach(out.ID, paneIDs, paneIDs[0])
	}
	return out.ID, nil
}

func (f *fakeBridge) RenameThread(threadID, title string) error {
	f.mu.Lock()
	if f.renamedThreads == nil {
		f.renamedThreads = map[string]string{}
	}
	f.renamedThreads[threadID] = title
	f.mu.Unlock()
	_, err := f.Call("thread.update", json.RawMessage(fmt.Sprintf(`{"thread_id":%q,"title":%q}`, threadID, title)))
	return err
}

func (f *fakeBridge) SetThreadPinned(threadID string, pinned bool) error {
	f.mu.Lock()
	if f.pinnedThreads == nil {
		f.pinnedThreads = map[string]bool{}
	}
	f.pinnedThreads[threadID] = pinned
	f.mu.Unlock()
	_, err := f.Call("thread.update", json.RawMessage(fmt.Sprintf(`{"thread_id":%q,"pinned":%v}`, threadID, pinned)))
	return err
}

func (f *fakeBridge) DeleteThread(threadID string) error {
	f.mu.Lock()
	f.deletedThreads = append(f.deletedThreads, threadID)
	f.mu.Unlock()
	_, err := f.Call("thread.delete", json.RawMessage(fmt.Sprintf(`{"thread_id":%q}`, threadID)))
	return err
}

func (f *fakeBridge) TakeOverThread(threadID string) error {
	f.mu.Lock()
	if f.takenOverThreads == nil {
		f.takenOverThreads = map[string]bool{}
	}
	f.takenOverThreads[threadID] = true
	f.mu.Unlock()
	_, err := f.Call("thread.take_over", json.RawMessage(fmt.Sprintf(`{"thread_id":%q}`, threadID)))
	return err
}

func (f *fakeBridge) HandBackThread(threadID string) error {
	f.mu.Lock()
	if f.takenOverThreads == nil {
		f.takenOverThreads = map[string]bool{}
	}
	f.takenOverThreads[threadID] = false
	f.mu.Unlock()
	_, err := f.Call("thread.hand_back", json.RawMessage(fmt.Sprintf(`{"thread_id":%q}`, threadID)))
	return err
}

func (f *fakeBridge) Skills() ([]desktop.SkillView, error) {
	f.mu.Lock()
	fn := f.skillsFn
	f.mu.Unlock()
	if fn == nil {
		return nil, nil
	}
	return fn()
}

func (f *fakeBridge) InspectSkill(path string) (desktop.SkillManifestView, error) {
	f.mu.Lock()
	fn := f.inspectSkillFn
	f.mu.Unlock()
	if fn == nil {
		return desktop.SkillManifestView{}, nil
	}
	return fn(path)
}

func (f *fakeBridge) InstallSkill(path, expectedSHA256 string, replace bool) error {
	f.mu.Lock()
	fn := f.installSkillFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(path, expectedSHA256, replace)
}

func (f *fakeBridge) SetSkillEnabled(name string, enabled bool) error {
	f.mu.Lock()
	fn := f.setSkillEnabledFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(name, enabled)
}

func (f *fakeBridge) RemoveSkill(name string) error {
	f.mu.Lock()
	fn := f.removeSkillFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(name)
}

func (f *fakeBridge) AuthStatus() ([]desktop.ProviderAuthView, error) {
	f.mu.Lock()
	fn := f.authStatusFn
	f.mu.Unlock()
	if fn == nil {
		return nil, nil
	}
	return fn()
}

func (f *fakeBridge) AuthSetKey(providerID, secret string) error {
	f.mu.Lock()
	fn := f.authSetKeyFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(providerID, secret)
}

func (f *fakeBridge) AuthDeleteKey(providerID string) error {
	f.mu.Lock()
	fn := f.authDelKeyFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(providerID)
}

func (f *fakeBridge) AuthStartOAuth(providerID string) (desktop.OAuthFlowView, error) {
	f.mu.Lock()
	fn := f.authStartFn
	f.mu.Unlock()
	if fn == nil {
		return desktop.OAuthFlowView{}, nil
	}
	return fn(providerID)
}

func (f *fakeBridge) AuthOAuthStatus(flowID string) (desktop.OAuthFlowView, error) {
	f.mu.Lock()
	fn := f.authPollFn
	f.mu.Unlock()
	if fn == nil {
		return desktop.OAuthFlowView{}, nil
	}
	return fn(flowID)
}

func (f *fakeBridge) AuthCancelOAuth(flowID string) error {
	f.mu.Lock()
	fn := f.authCancelFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(flowID)
}

func (f *fakeBridge) AuthLogout(providerID string) error {
	f.mu.Lock()
	fn := f.authLogoutFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(providerID)
}

func (f *fakeBridge) ProviderTest(providerID string) (desktop.ProviderTestResult, error) {
	f.mu.Lock()
	fn := f.providerTestFn
	f.mu.Unlock()
	if fn == nil {
		return desktop.ProviderTestResult{ProviderID: providerID, OK: true}, nil
	}
	return fn(providerID)
}

func (f *fakeBridge) ConfigReload() error {
	f.mu.Lock()
	fn := f.configReloadFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn()
}

func (f *fakeBridge) TraceList(int) ([]desktop.TraceTurnView, error) { return nil, nil }
func (f *fakeBridge) TraceGet(string) (desktop.TraceDetailView, error) {
	return desktop.TraceDetailView{}, nil
}

func (f *fakeBridge) TraceAnnotate(string, string, *float64, string) (desktop.TraceAnnotationView, error) {
	return desktop.TraceAnnotationView{}, nil
}
func (f *fakeBridge) EvalCaseFromTrace(string, string, string) (string, error) { return "", nil }
func (f *fakeBridge) EvalListRuns(string, int) ([]desktop.EvalRunView, error)  { return nil, nil }
func (f *fakeBridge) EvalCompare(string, string) (desktop.EvalComparisonView, error) {
	return desktop.EvalComparisonView{}, nil
}

func (f *fakeBridge) UsageSummary(period string) (desktop.UsageSummaryView, error) {
	f.mu.Lock()
	fn := f.usageSummaryFn
	f.mu.Unlock()
	if fn == nil {
		return desktop.UsageSummaryView{Period: period}, nil
	}
	return fn(period)
}

func (f *fakeBridge) ConfigHistory(limit int) ([]desktop.ConfigRevisionView, error) {
	f.mu.Lock()
	fn := f.cfgHistoryFn
	f.mu.Unlock()
	if fn == nil {
		return nil, nil
	}
	return fn(limit)
}

func (f *fakeBridge) ConfigSnapshot(message string) (desktop.ConfigRevisionView, bool, error) {
	f.mu.Lock()
	fn := f.cfgSnapshotFn
	f.mu.Unlock()
	if fn == nil {
		return desktop.ConfigRevisionView{}, false, nil
	}
	return fn(message)
}

func (f *fakeBridge) ConfigRollback(revision string) error {
	f.mu.Lock()
	fn := f.cfgRollbackFn
	f.mu.Unlock()
	if fn == nil {
		return nil
	}
	return fn(revision)
}

func (f *fakeBridge) WorkspaceContextList(workspaceID string) ([]desktop.WorkspaceContextItemView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]desktop.WorkspaceContextItemView, 0, len(f.wsCtxItems))
	for _, it := range f.wsCtxItems {
		if it.WorkspaceID == workspaceID {
			out = append(out, it)
		}
	}
	return out, nil
}

func (f *fakeBridge) WorkspaceContextAdd(workspaceID, kind, path, label string, writeApproved bool) (desktop.WorkspaceContextItemView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.wsCtxSeq++
	it := desktop.WorkspaceContextItemView{
		ID:            fmt.Sprintf("wctx_%02d", f.wsCtxSeq),
		WorkspaceID:   workspaceID,
		Kind:          kind,
		Path:          path,
		Label:         label,
		WriteApproved: kind == "folder" && writeApproved,
	}
	f.wsCtxItems = append(f.wsCtxItems, it)
	return it, nil
}

func (f *fakeBridge) WorkspaceContextRemove(workspaceID, id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, it := range f.wsCtxItems {
		if it.WorkspaceID == workspaceID && it.ID == id {
			f.wsCtxItems = append(f.wsCtxItems[:i], f.wsCtxItems[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeBridge) WorkspaceContextClear(workspaceID, kind string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	kept := make([]desktop.WorkspaceContextItemView, 0, len(f.wsCtxItems))
	removed := 0
	for _, it := range f.wsCtxItems {
		if it.WorkspaceID == workspaceID && (kind == "" || it.Kind == kind) {
			removed++
			continue
		}
		kept = append(kept, it)
	}
	f.wsCtxItems = kept
	return removed, nil
}

func (f *fakeBridge) WorkspaceContextSetWriteApproved(workspaceID, id string, approved bool) (desktop.WorkspaceContextItemView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, it := range f.wsCtxItems {
		if it.WorkspaceID == workspaceID && it.ID == id {
			f.wsCtxItems[i].WriteApproved = approved
			return f.wsCtxItems[i], nil
		}
	}
	return desktop.WorkspaceContextItemView{}, fmt.Errorf("not found: %s", id)
}

func (f *fakeBridge) RecordingStart(sessionID, threadID, workspaceID, title string) (desktop.RecordingView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recSeq++
	r := desktop.RecordingView{
		ID:          fmt.Sprintf("rec_fake_%d", f.recSeq),
		Kind:        "combined",
		SessionID:   sessionID,
		ThreadID:    threadID,
		WorkspaceID: workspaceID,
		Title:       title,
		State:       "recording",
		DurationMS:  1200,
	}
	f.recItems = append(f.recItems, r)
	return r, nil
}

func (f *fakeBridge) RecordingStop(recordingID string) (desktop.RecordingView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, r := range f.recItems {
		if r.ID == recordingID {
			f.recItems[i].State = "stopped"
			return f.recItems[i], nil
		}
	}
	return desktop.RecordingView{}, fmt.Errorf("not found: %s", recordingID)
}

func (f *fakeBridge) RecordingPause(recordingID string) (desktop.RecordingView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, r := range f.recItems {
		if r.ID == recordingID {
			f.recItems[i].State = "paused"
			return f.recItems[i], nil
		}
	}
	return desktop.RecordingView{}, fmt.Errorf("not found: %s", recordingID)
}

func (f *fakeBridge) RecordingResume(recordingID string) (desktop.RecordingView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, r := range f.recItems {
		if r.ID == recordingID {
			f.recItems[i].State = "recording"
			return f.recItems[i], nil
		}
	}
	return desktop.RecordingView{}, fmt.Errorf("not found: %s", recordingID)
}

func (f *fakeBridge) RecordingList() ([]desktop.RecordingView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]desktop.RecordingView, len(f.recItems))
	copy(out, f.recItems)
	return out, nil
}

func (f *fakeBridge) RecordingExport(recordingID, format, outputPath string) (desktop.RecordingExportView, error) {
	return desktop.RecordingExportView{
		RecordingID: recordingID,
		Format:      format,
		OutputPath:  outputPath,
		Content:     "# recording\n",
		Bytes:       12,
		SHA256:      "abc",
	}, nil
}

func (f *fakeBridge) RecordingDelete(recordingID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, r := range f.recItems {
		if r.ID == recordingID {
			f.recItems = append(f.recItems[:i], f.recItems[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("not found: %s", recordingID)
}

func (f *fakeBridge) SSHHostList() ([]desktop.SSHHostView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]desktop.SSHHostView, 0, len(f.sshHosts))
	for _, h := range f.sshHosts {
		out = append(out, h)
	}
	return out, nil
}

func (f *fakeBridge) SSHHostDiscover() ([]desktop.SSHHostView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]desktop.SSHHostView(nil), f.sshDiscovered...), nil
}

func (f *fakeBridge) SSHHostAdd(p desktop.SSHHostAddParams) (desktop.SSHHostView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sshHosts == nil {
		f.sshHosts = map[string]desktop.SSHHostView{}
	}
	port := p.Port
	if port == 0 {
		port = 22
	}
	h := desktop.SSHHostView{
		ID:        "ssh_fake_" + p.Name,
		Name:      p.Name,
		Hostname:  p.Hostname,
		Port:      port,
		Username:  p.Username,
		RemoteCWD: p.RemoteCWD,
		Mode:      "direct",
		Source:    "saved",
		State:     "disconnected",
	}
	f.sshHosts[h.Name] = h
	return h, nil
}

func (f *fakeBridge) SSHHostRemove(name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.sshHosts[name]
	delete(f.sshHosts, name)
	return ok, nil
}

func (f *fakeBridge) SSHHostTest(name string) (desktop.SSHHostTestView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	h, ok := f.sshHosts[name]
	if !ok {
		return desktop.SSHHostTestView{Name: name, OK: false, Message: "not found"}, nil
	}
	if h.KnownHostFingerprint == "" {
		return desktop.SSHHostTestView{
			Name:           name,
			OK:             false,
			Fingerprint:    "SHA256:0123456789abcdef0123456789abcdef0123456789a",
			UnknownHostKey: true,
			Message:        "unknown host key",
		}, nil
	}
	return desktop.SSHHostTestView{Name: name, OK: true, Fingerprint: h.KnownHostFingerprint, Message: "connected"}, nil
}

func (f *fakeBridge) SSHHostTrustFingerprint(name, fingerprint string) (desktop.SSHHostView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := f.sshHosts[name]
	h.KnownHostFingerprint = fingerprint
	f.sshHosts[name] = h
	return h, nil
}

func (f *fakeBridge) SSHForwardList(host string) ([]desktop.SSHForwardView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]desktop.SSHForwardView, 0, len(f.sshForwards))
	for _, fwd := range f.sshForwards {
		if host != "" && fwd.Host != host {
			continue
		}
		out = append(out, fwd)
	}
	return out, nil
}

func (f *fakeBridge) SSHForwardAdd(host string, remotePort int, remoteHost string, localPort int) (desktop.SSHForwardView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if remoteHost == "" {
		remoteHost = "127.0.0.1"
	}
	if localPort == 0 {
		localPort = 43210 + len(f.sshForwards)
	}
	fwd := desktop.SSHForwardView{
		ID:         fmt.Sprintf("fwd_%d", len(f.sshForwards)+1),
		Host:       host,
		LocalAddr:  fmt.Sprintf("127.0.0.1:%d", localPort),
		RemoteHost: remoteHost,
		RemotePort: remotePort,
		State:      "active",
		CreatedAt:  1,
	}
	f.sshForwards = append(f.sshForwards, fwd)
	return fwd, nil
}

func (f *fakeBridge) SSHForwardRemove(id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, fwd := range f.sshForwards {
		if fwd.ID == id {
			f.sshForwards = append(f.sshForwards[:i], f.sshForwards[i+1:]...)
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeBridge) callCount(method string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if c == method {
			n++
		}
	}
	return n
}

func (f *fakeBridge) detachedList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.detached))
	copy(out, f.detached)
	return out
}

func (f *fakeBridge) attachedList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.attached))
	copy(out, f.attached)
	return out
}

func TestWorkspaceSplitsAndReconnect_REQ_DSK_001(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	closedAt := int64(1700000000000)
	snap := fyneapp.Snapshot{
		Focused: fyneapp.FocusState{WorkspaceID: "w1", TabID: "w1:t1", PaneID: "w1:p1"},
		Workspaces: []fyneapp.WorkspaceInfo{
			{ID: "w1", Label: "api", AttentionState: "blocked"},
			{ID: "w2", Label: "ops", AttentionState: "idle"},
			{ID: "w3", Label: "closed-ws", ClosedAt: &closedAt},
		},
		Tabs: []fyneapp.TabInfo{
			{ID: "w1:t1", WorkspaceID: "w1", Label: "dev"},
			{ID: "w1:t2", WorkspaceID: "w1", Label: "logs"},
			{ID: "w2:t1", WorkspaceID: "w2", Label: "main"},
		},
		Panes: []fyneapp.PaneInfo{
			{ID: "w1:p1", TabID: "w1:t1", SessionID: "ses_1", Label: "shell", CWD: "/srv/api"},
			{ID: "w1:p2", TabID: "w1:t1", SessionID: "ses_2", Label: "tests", CWD: "/srv/api"},
			{ID: "w1:p3", TabID: "w1:t1", SessionID: "ses_3", Label: "server", CWD: "/srv/api"},
			{ID: "w1:p4", TabID: "w1:t2", SessionID: "ses_4", Label: "journal", CWD: "/var/log"},
		},
		Layouts: []fyneapp.LayoutInfo{
			{
				TabID:         "w1:t1",
				FocusedPaneID: "w1:p1",
				Root: &fyneapp.LayoutNode{
					Type:      "split",
					Direction: "right",
					Ratio:     0.6,
					First:     &fyneapp.LayoutNode{Type: "pane", PaneID: "w1:p1"},
					Second: &fyneapp.LayoutNode{
						Type:      "split",
						Direction: "down",
						Ratio:     0.35,
						First:     &fyneapp.LayoutNode{Type: "pane", PaneID: "w1:p2"},
						Second:    &fyneapp.LayoutNode{Type: "pane", PaneID: "w1:p3"},
					},
				},
			},
			{
				TabID:         "w1:t2",
				FocusedPaneID: "w1:p4",
				Root:          &fyneapp.LayoutNode{Type: "pane", PaneID: "w1:p4"},
			},
		},
	}

	fb := newFakeBridge()
	fb.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
		raw, err := json.Marshal(snap)
		return raw, err
	}

	statusBar := fyneapp.NewStatusBar("0.1.0-test")
	ws := fyneapp.NewWorkspaceView(fb, statusBar, "/home/tester")

	if err := ws.Refresh(); err != nil {
		t.Fatalf("Refresh() error: %v", err)
	}

	// Closed workspace excluded; active workspace shows attention badge.
	summaries := ws.WorkspaceSummaries()
	if len(summaries) != 2 {
		t.Fatalf("WorkspaceSummaries() len = %d (%v), want 2", len(summaries), summaries)
	}
	if !strings.Contains(summaries[0], "api") || !strings.Contains(summaries[0], "blocked") {
		t.Fatalf("first workspace summary = %q, want api + blocked", summaries[0])
	}

	// Verify recursive split tree: outer horizontal (0.6), inner vertical (0.35).
	outer, ok := ws.PanesRoot().(*container.Split)
	if !ok {
		t.Fatalf("PanesRoot() = %T, want *container.Split", ws.PanesRoot())
	}
	if !outer.Horizontal || outer.Offset != 0.6 {
		t.Fatalf("outer split Horizontal=%v Offset=%v, want true, 0.6", outer.Horizontal, outer.Offset)
	}
	inner, ok := outer.Trailing.(*container.Split)
	if !ok {
		t.Fatalf("outer.Trailing = %T, want nested *container.Split", outer.Trailing)
	}
	if inner.Horizontal || inner.Offset != 0.35 {
		t.Fatalf("inner split Horizontal=%v Offset=%v, want false, 0.35", inner.Horizontal, inner.Offset)
	}

	// Deliver a live frame event to ses_2 and verify Terminal updates.
	ws.HandleEvent(fyneapp.Event{
		Name: desktop.EventFrame,
		Data: desktop.Frame{
			SessionID: "ses_2",
			Frame: deskports.Frame{
				Cols: 80,
				Rows: [][]deskports.Run{{{Text: "PASS ok"}}},
			},
		},
	})
	term2 := ws.Terminal("ses_2")
	if term2 == nil {
		t.Fatal("Terminal(ses_2) is nil")
	}
	if got := term2.PlainText(); got != "PASS ok" {
		t.Fatalf("Terminal(ses_2).PlainText() = %q, want %q", got, "PASS ok")
	}

	// Foreground notification sanitized into status bar (REQ-NTF-001).
	ws.HandleEvent(fyneapp.Event{
		Name: desktop.EventDaemon,
		Data: desktop.Notification{
			Method: "notification.posted",
			Params: json.RawMessage(`{"title":"Build\u001b[31m","body":"done\nspoof\u202e"}`),
		},
	})
	notice := statusBar.StatusText()
	if !strings.Contains(notice, "Build") || !strings.Contains(notice, "done") {
		t.Fatalf("status bar notice = %q, want title and body", notice)
	}
	assertNoUnsafeRunes(t, notice)

	// Switching tabs detaches old sessions and focuses the new tab.
	ws.FocusTab("w1:t2")
	if ws.FocusedTabID() != "w1:t2" {
		t.Fatalf("FocusedTabID() = %q, want w1:t2", ws.FocusedTabID())
	}
	if fb.callCount("tab.focus") != 1 {
		t.Fatalf("tab.focus calls = %d, want 1", fb.callCount("tab.focus"))
	}
	detached := fb.detachedList()
	if len(detached) != 3 {
		t.Fatalf("detached sessions = %v, want 3 (ses_1, ses_2, ses_3)", detached)
	}

	// Live handoff reconnect sequence (REQ-HND-001).
	snapBefore := fb.callCount("session.snapshot")
	ws.HandleEvent(fyneapp.Event{Name: desktop.EventReconnecting})
	if !strings.Contains(strings.ToLower(statusBar.StatusText()), "reconnect") {
		t.Fatalf("status during reconnecting = %q, want reconnecting text", statusBar.StatusText())
	}
	ws.HandleEvent(fyneapp.Event{Name: desktop.EventReconnected, Data: map[string]any{"lost": []string{}}})
	if fb.callCount("session.snapshot") <= snapBefore {
		t.Fatal("expected session.snapshot refresh on EventReconnected")
	}
	if got := statusBar.StatusText(); got != "connected" {
		t.Fatalf("status after clean reconnect = %q, want connected", got)
	}
	if len(fb.attachedList()) == 0 {
		t.Fatal("expected active terminal sessions to be attached")
	}

	// Disconnected event updates status bar cleanly.
	ws.HandleEvent(fyneapp.Event{Name: desktop.EventDisconnected})
	if !strings.Contains(strings.ToLower(statusBar.StatusText()), "disconnect") {
		t.Fatalf("status after disconnect = %q, want disconnected text", statusBar.StatusText())
	}
}

func TestBlocksViewSanitizesForgedCommandsAndLoadsPlainOutput_REQ_TUI_001(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	fb := newFakeBridge()
	fb.handlers["block.list"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"items":[
			{"id":"blk_1","command":"echo hi\u001b[31m\nFAKE\u202e\u200b","state":"finished","exit_code":0,"cwd":"/srv/\u001b[2Japp"},
			{"id":"blk_2","command":"","state":"running","cwd":"/srv/app"}
		]}`), nil
	}
	fb.handlers["block.get"] = func(params json.RawMessage) (json.RawMessage, error) {
		var req struct {
			BlockID string `json:"block_id"`
			Include string `json:"include"`
		}
		_ = json.Unmarshal(params, &req)
		if req.BlockID != "blk_1" || req.Include != "plain" {
			t.Errorf("block.get params = %+v, want block_id=blk_1 include=plain", req)
		}
		return json.RawMessage(`{"output_plain":"hello\nworld\t42\u001b[31m"}`), nil
	}

	bv := fyneapp.NewBlocksView(fb, nil)
	if err := bv.Refresh("ses_1"); err != nil {
		t.Fatalf("BlocksView.Refresh() error: %v", err)
	}

	rows := bv.Items()
	if len(rows) != 2 {
		t.Fatalf("BlocksView.Items() len = %d, want 2", len(rows))
	}
	assertNoUnsafeRunes(t, rows[0].Command)
	assertNoUnsafeRunes(t, rows[0].Meta)
	if !strings.Contains(rows[0].Command, "echo hi") {
		t.Fatalf("sanitized command = %q, want echo hi", rows[0].Command)
	}
	if rows[1].Command != "(no command)" {
		t.Fatalf("empty command fallback = %q, want (no command)", rows[1].Command)
	}

	out, err := bv.SelectBlock("blk_1")
	if err != nil {
		t.Fatalf("SelectBlock(blk_1) error: %v", err)
	}
	if !strings.Contains(out, "hello\nworld\t42") || strings.Contains(out, "\x1b") {
		t.Fatalf("block plain output = %q, want newlines/tabs kept and ESC stripped", out)
	}
	_ = fyne.NewSize(100, 100)
}

func assertNoUnsafeRunes(t *testing.T, s string) {
	t.Helper()
	for _, r := range s {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) || unicode.Is(unicode.Cf, r) {
			t.Fatalf("string %q contains unsafe control/format rune %U", s, r)
		}
	}
}

func TestDesktopSafeClosePromptsWhenRunning_REQ_DSK_014(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	fb := newFakeBridge()
	fb.handlers["session.snapshot"] = func(_ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{
			"seq": 1,
			"focused": {"workspace_id":"w1","tab_id":"w1:t1","pane_id":"w1:p1"},
			"workspaces": [{"id":"w1","label":"main","attention_state":"working"}],
			"tabs": [{"id":"w1:t1","workspace_id":"w1","label":"dev"}],
			"panes": [
				{"id":"w1:p1","tab_id":"w1:t1","session_id":"ses_run","label":"build","cwd":"/tmp","attention_state":"idle"},
				{"id":"w1:p2","tab_id":"w1:t1","session_id":"ses_idle","label":"shell","cwd":"/tmp","attention_state":"idle"}
			],
			"layouts": [{"tab_id":"w1:t1","focused_pane_id":"w1:p1","root":{"type":"pane","pane_id":"w1:p1"}}]
		}`), nil
	}
	fb.handlers["block.list"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			SessionID string `json:"session_id"`
		}
		_ = json.Unmarshal(raw, &p)
		if p.SessionID == "ses_run" {
			return json.RawMessage(`{"items":[{"id":"blk_run","command":"make build","state":"running"}]}`), nil
		}
		return json.RawMessage(`{"items":[{"id":"blk_done","command":"ls","state":"finished","exit_code":0}]}`), nil
	}

	var closedPanes []string
	fb.handlers["pane.close"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			PaneID string `json:"pane_id"`
		}
		_ = json.Unmarshal(raw, &p)
		closedPanes = append(closedPanes, p.PaneID)
		return json.RawMessage(`{}`), nil
	}

	ws := fyneapp.NewWorkspaceView(fb, fyneapp.NewStatusBar("test"), "/tmp")
	if err := ws.Refresh(); err != nil {
		t.Fatal(err)
	}

	var prompted []string
	var pendingConfirm func()
	ws.SetConfirmClose(func(title, _ string, onConfirm func()) {
		prompted = append(prompted, title)
		pendingConfirm = onConfirm
	})

	// 1. Closing a pane with a running OSC 133 block MUST prompt and NOT close until confirmed.
	ws.ClosePane("w1:p1")
	if len(prompted) != 1 {
		t.Fatalf("expected 1 safe-close prompt for running pane, got %d", len(prompted))
	}
	if len(closedPanes) != 0 {
		t.Fatalf("pane closed without confirmation: %v", closedPanes)
	}

	// Confirming proceeds with pane.close.
	pendingConfirm()
	if len(closedPanes) != 1 || closedPanes[0] != "w1:p1" {
		t.Fatalf("closedPanes after confirm = %v, want [w1:p1]", closedPanes)
	}

	// 2. Closing an idle pane does NOT prompt and closes immediately.
	ws.ClosePane("w1:p2")
	if len(prompted) != 1 {
		t.Fatalf("idle pane should not prompt, prompts=%d", len(prompted))
	}
	if len(closedPanes) != 2 || closedPanes[1] != "w1:p2" {
		t.Fatalf("closedPanes = %v, want [w1:p1 w1:p2]", closedPanes)
	}
}

func TestDesktopPortBadgesAndForwardTrigger_REQ_RMT_011(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()

	fb := newFakeBridge()
	fb.handlers["session.snapshot"] = func(_ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{
			"seq": 1,
			"focused": {"workspace_id":"w1","tab_id":"w1:t1","pane_id":"w1:p1"},
			"workspaces": [{"id":"w1","label":"dev","attention_state":"idle"}],
			"tabs": [{"id":"w1:t1","workspace_id":"w1","label":"web"}],
			"panes": [
				{"id":"w1:p1","tab_id":"w1:t1","session_id":"ses_1","label":"vite","cwd":"/repo","attention_state":"idle","listening_ports":[3000,8080]}
			],
			"layouts": [{"tab_id":"w1:t1","focused_pane_id":"w1:p1","root":{"type":"pane","pane_id":"w1:p1"}}]
		}`), nil
	}

	ws := fyneapp.NewWorkspaceView(fb, fyneapp.NewStatusBar("test"), "/tmp")
	if err := ws.Refresh(); err != nil {
		t.Fatal(err)
	}

	var opened []string
	ws.SetOnOpenURL(func(rawURL string) { opened = append(opened, rawURL) })

	// 1. Local pane click opens http://127.0.0.1:3000 directly without creating an SSH forward.
	gotURL, err := ws.HandlePortBadgeClick("w1:p1", 3000)
	if err != nil || gotURL != "http://127.0.0.1:3000" {
		t.Fatalf("local port click = (%q, %v), want http://127.0.0.1:3000", gotURL, err)
	}
	if len(opened) != 1 || opened[0] != "http://127.0.0.1:3000" {
		t.Fatalf("opened URLs = %v", opened)
	}

	// 2. When targeting an SSH host, clicking :8080 triggers SSHForwardAdd and opens the forwarded loopback URL.
	ws.SetSSHHostProvider(func() string { return "prod-api" })
	gotURL, err = ws.HandlePortBadgeClick("w1:p1", 8080)
	if err != nil || !strings.HasPrefix(gotURL, "http://127.0.0.1:") {
		t.Fatalf("ssh port click = (%q, %v)", gotURL, err)
	}
	fwds, err := fb.SSHForwardList("prod-api")
	if err != nil || len(fwds) != 1 || fwds[0].RemotePort != 8080 {
		t.Fatalf("forwards = %+v (err=%v), want 1 forward to 8080", fwds, err)
	}
}
