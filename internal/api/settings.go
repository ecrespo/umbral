package api

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/config"
)

// KindConfigUpdated is the bus event kind emitted when settings or onboarding change (§6).
const KindConfigUpdated bus.Kind = "config.updated"

type configUpdatedEvent struct {
	payload configUpdatedPayload
}

func (configUpdatedEvent) EventKind() bus.Kind { return KindConfigUpdated }

// SettingsService serves API Spec §5.64 (`config.settings.get`, `config.settings.update`,
// `config.onboarding.complete`; DD-041, REQ-CFG-005, REQ-ONB-001).
type SettingsService interface {
	GetFull(ctx context.Context) (FullConfigResult, error)
	Update(ctx context.Context, req SettingsUpdateParams) (SettingsUpdateResult, error)
	CompleteOnboarding(ctx context.Context, req OnboardingCompleteParams) (OnboardingCompleteResult, error)
}

func settingsWired(cfg Config) bool { return cfg.Settings != nil }

func settingsMethods() map[string]method {
	return map[string]method{
		"config.settings.get":        {handle: handleConfigSettingsGet, kinds: treeClients, params: emptyResult{}, result: FullConfigResult{}},
		"config.settings.update":     {handle: handleConfigSettingsUpdate, userOnly: true, kinds: treeClients, params: SettingsUpdateParams{}, result: SettingsUpdateResult{}},
		"config.onboarding.complete": {handle: handleConfigOnboardingComplete, userOnly: true, kinds: treeClients, params: OnboardingCompleteParams{}, result: OnboardingCompleteResult{}},
		"config.project.get":         {handle: handleConfigProjectGet, kinds: treeClients, params: ProjectModelsGetParams{}, result: ProjectModelsView{}},
		"config.project.update":      {handle: handleConfigProjectUpdate, userOnly: true, kinds: treeClients, params: ProjectModelsUpdateParams{}, result: ProjectModelsView{}},
	}
}

// FullSettingsView exposes every configurable `config.toml` section in structured form (DD-041).
type FullSettingsView struct {
	// [desktop]
	DesktopTheme            string `json:"desktop_theme"`
	DesktopAccent           string `json:"desktop_accent,omitempty"`
	DesktopLanguage         string `json:"desktop_language"`
	DesktopSidebarCollapsed bool   `json:"desktop_sidebar_collapsed"`

	// [onboarding]
	OnboardingCompleted   bool   `json:"onboarding_completed"`
	OnboardingVersion     int    `json:"onboarding_version"`
	OnboardingCompletedAt string `json:"onboarding_completed_at,omitempty"`

	// [agents]
	MaxConcurrentTurns     int    `json:"max_concurrent_turns"`
	DefaultBudgetTokens    int64  `json:"default_budget_tokens"`
	CompactThresholdTokens int64  `json:"compact_threshold_tokens"`
	DefaultAgentProfile    string `json:"default_profile,omitempty"`
	DefaultSubagentProfile string `json:"default_subagent_profile,omitempty"`
	AutoContinue           bool   `json:"auto_continue"`
	AutoContinueMaxHops    int    `json:"auto_continue_max_hops"`

	// [harness]
	HarnessProfile               string `json:"harness_profile"`
	HarnessDoomLoopThreshold     int    `json:"harness_doom_loop_threshold"`
	HarnessDoomLoopWindow        int    `json:"harness_doom_loop_window"`
	HarnessToolRepairConsecutive int    `json:"harness_tool_repair_consecutive"`
	HarnessToolRepairPerTurn     int    `json:"harness_tool_repair_per_turn"`
	HarnessReadOnlyParallelLimit int    `json:"harness_readonly_parallel_limit"`
	HarnessOffloadThresholdBytes int    `json:"harness_offload_threshold_bytes"`
	HarnessVerifyCommand         string `json:"harness_verify_command,omitempty"`
	HarnessVerifyTimeoutS        int    `json:"harness_verify_timeout_s"`
	HarnessMaxVerifyRetries      int    `json:"harness_max_verify_retries"`
	HarnessRubricModel           string `json:"harness_rubric_model,omitempty"`
	HarnessRubricPrompt          string `json:"harness_rubric_prompt,omitempty"`

	// [index]
	IndexEnabled               bool `json:"index_enabled"`
	IndexAllowRemoteEmbeddings bool `json:"index_allow_remote_embeddings"`
	IndexMaxFileBytes          int  `json:"index_max_file_bytes"`
	IndexMaxChunksPerRoot      int  `json:"index_max_chunks_per_root"`
	IndexChunkLines            int  `json:"index_chunk_lines"`
	IndexChunkOverlapLines     int  `json:"index_chunk_overlap_lines"`

	// [active_ai]
	ActiveAIEnabled   bool `json:"active_ai_enabled"`
	ActiveAIPerMinute int  `json:"active_ai_per_minute"`

	// [api]
	MaxMessageBytes int `json:"max_message_bytes"`

	// [notifications]
	NotificationsEnabled bool `json:"notifications_enabled"`

	// [experimental]
	PaneHistory bool `json:"pane_history"`

	// [secrets]
	AllowEnvSecrets bool `json:"allow_env_secrets"`

	// [update]
	RulesCheck bool   `json:"rules_check"`
	RulesURL   string `json:"rules_url"`

	// [retention]
	RetentionRawOutputDays       int `json:"retention_raw_output_days"`
	RetentionPlainOutputDays     int `json:"retention_plain_output_days"`
	RetentionClosedStructureDays int `json:"retention_closed_structure_days"`
	RetentionAuditDays           int `json:"retention_audit_days"`

	// [waits]
	StallLocalS  int `json:"stall_local_s"`
	StallRemoteS int `json:"stall_remote_s"`

	// [worktrees]
	WorktreeCommitTimeoutS int `json:"worktree_commit_timeout_s"`

	// [otel]
	OTelEndpoint string `json:"otel_endpoint,omitempty"`

	// [remote]
	RemoteSSH string `json:"remote_ssh,omitempty"`
	RemoteUmb string `json:"remote_umb,omitempty"`
}

// ModelsConfigView is the secret-free summary of `models.toml` (`[router]`, `[classes]`, `[[providers]]`).
type ModelsConfigView struct {
	Policy              string              `json:"policy"`
	Offline             bool                `json:"offline"`
	MaxCostUSDPerThread float64             `json:"max_cost_usd_per_thread"`
	BreakerFailures     int                 `json:"breaker_failures"`
	BreakerCooldownS    int                 `json:"breaker_cooldown"`
	Classes             map[string][]string `json:"classes"`
	Providers           []ConfigProvider    `json:"providers"`
}

// OnboardingStatusView tells thin clients whether to display the first-run Onboarding Wizard (REQ-ONB-001).
type OnboardingStatusView struct {
	Completed           bool     `json:"completed"`
	NeedsOnboarding     bool     `json:"needs_onboarding"`
	Version             int      `json:"version"`
	CompletedAt         string   `json:"completed_at,omitempty"`
	OllamaDetected      bool     `json:"ollama_detected"`
	OllamaModels        []string `json:"ollama_models"`
	ConfiguredProviders int      `json:"configured_providers"`
}

// FullConfigResult is `config.settings.get`'s answer (§5.64).
type FullConfigResult struct {
	Settings   FullSettingsView     `json:"settings"`
	Models     ModelsConfigView     `json:"models"`
	Onboarding OnboardingStatusView `json:"onboarding"`
	ConfigDir  string               `json:"config_dir"`
}

// SettingsUpdateParams are `config.settings.update`'s parameters (§5.64).
type SettingsUpdateParams struct {
	Settings *config.SettingsPatch `json:"settings,omitempty" api:"optional"`
	Models   *config.ModelsPatch   `json:"models,omitempty" api:"optional"`
	Message  string                `json:"message,omitempty" api:"optional"`
}

// SettingsUpdateResult is `config.settings.update`'s answer (§5.64).
type SettingsUpdateResult struct {
	Settings        FullSettingsView `json:"settings"`
	Models          ModelsConfigView `json:"models"`
	AppliedLive     []string         `json:"applied_live"`
	RestartRequired []string         `json:"restart_required"`
	SnapshotRev     string           `json:"snapshot_rev,omitempty"`
}

// OnboardingCompleteParams are `config.onboarding.complete`'s parameters (§5.64).
type OnboardingCompleteParams struct {
	Skip         bool                  `json:"skip,omitempty" api:"optional"`
	Language     string                `json:"language,omitempty" api:"optional"`
	Theme        string                `json:"theme,omitempty" api:"optional"`
	Offline      *bool                 `json:"offline,omitempty" api:"optional"`
	RouterPolicy string                `json:"router_policy,omitempty" api:"optional"`
	Provider     *config.ProviderPatch `json:"provider,omitempty" api:"optional"`
	// APIKey is stored exclusively in the OS keyring (`keyring:umbral/<id>`), never written to TOML (Art. 4).
	APIKey   string                `json:"api_key,omitempty" api:"optional"`
	Classes  map[string][]string   `json:"classes,omitempty" api:"optional"`
	Settings *config.SettingsPatch `json:"settings,omitempty" api:"optional"`
}

// OnboardingCompleteResult is `config.onboarding.complete`'s answer (§5.64).
type OnboardingCompleteResult struct {
	Onboarding      OnboardingStatusView `json:"onboarding"`
	Settings        FullSettingsView     `json:"settings"`
	Models          ModelsConfigView     `json:"models"`
	RestartRequired []string             `json:"restart_required"`
	SnapshotRev     string               `json:"snapshot_rev,omitempty"`
}

type configUpdatedPayload struct {
	Source              string   `json:"source"`
	AppliedLive         []string `json:"applied_live"`
	RestartRequired     []string `json:"restart_required"`
	OnboardingCompleted bool     `json:"onboarding_completed"`
}

func settingsSvc(c *conn) (SettingsService, error) {
	if c.server.cfg.Settings == nil {
		return nil, fmt.Errorf("%w: config.settings.*", ErrNotImplemented)
	}
	return c.server.cfg.Settings, nil
}

func normalizeModelsConfigView(m *ModelsConfigView) {
	if m.Classes == nil {
		m.Classes = map[string][]string{}
	}
	if m.Providers == nil {
		m.Providers = []ConfigProvider{}
	}
}

func normalizeOnboardingStatus(o *OnboardingStatusView) {
	if o.OllamaModels == nil {
		o.OllamaModels = []string{}
	}
}

func handleConfigSettingsGet(ctx context.Context, c *conn, _ json.RawMessage) (any, error) {
	svc, err := settingsSvc(c)
	if err != nil {
		return nil, err
	}
	res, err := svc.GetFull(ctx)
	if err != nil {
		return nil, err
	}
	normalizeModelsConfigView(&res.Models)
	normalizeOnboardingStatus(&res.Onboarding)
	return res, nil
}

func handleConfigSettingsUpdate(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := settingsSvc(c)
	if err != nil {
		return nil, err
	}
	var params SettingsUpdateParams
	if len(raw) > 0 && string(raw) != jsonNull {
		if err := decode(raw, &params, "config.settings.update"); err != nil {
			return nil, err
		}
	}
	res, err := svc.Update(ctx, params)
	if err != nil {
		return nil, err
	}
	if params.Settings != nil && params.Settings.MaxMessageBytes != nil && *params.Settings.MaxMessageBytes > 0 {
		c.server.maxMessageBytes.Store(int64(*params.Settings.MaxMessageBytes))
	}
	normalizeModelsConfigView(&res.Models)
	if res.AppliedLive == nil {
		res.AppliedLive = []string{}
	}
	if res.RestartRequired == nil {
		res.RestartRequired = []string{}
	}
	if c.server.cfg.Bus != nil {
		c.server.cfg.Bus.Publish(configUpdatedEvent{
			payload: configUpdatedPayload{
				Source:              "settings.update",
				AppliedLive:         res.AppliedLive,
				RestartRequired:     res.RestartRequired,
				OnboardingCompleted: res.Settings.OnboardingCompleted,
			},
		})
	}
	return res, nil
}

func handleConfigOnboardingComplete(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := settingsSvc(c)
	if err != nil {
		return nil, err
	}
	var params OnboardingCompleteParams
	if len(raw) > 0 && string(raw) != jsonNull {
		if err := decode(raw, &params, "config.onboarding.complete"); err != nil {
			return nil, err
		}
	}
	res, err := svc.CompleteOnboarding(ctx, params)
	if err != nil {
		return nil, err
	}
	normalizeModelsConfigView(&res.Models)
	normalizeOnboardingStatus(&res.Onboarding)
	if res.RestartRequired == nil {
		res.RestartRequired = []string{}
	}
	if c.server.cfg.Bus != nil {
		c.server.cfg.Bus.Publish(configUpdatedEvent{
			payload: configUpdatedPayload{
				Source:              "onboarding.complete",
				AppliedLive:         []string{"onboarding.completed"},
				RestartRequired:     res.RestartRequired,
				OnboardingCompleted: res.Onboarding.Completed,
			},
		})
	}
	return res, nil
}
