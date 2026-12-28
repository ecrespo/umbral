package desktop

import (
	"context"
)

// FullSettingsView mirrors API §5.64's structured `config.toml` view (DD-041, REQ-CFG-006).
type FullSettingsView struct {
	DesktopTheme                 string `json:"desktop_theme"`
	DesktopAccent                string `json:"desktop_accent,omitempty"`
	DesktopLanguage              string `json:"desktop_language"`
	DesktopSidebarCollapsed      bool   `json:"desktop_sidebar_collapsed"`
	OnboardingCompleted          bool   `json:"onboarding_completed"`
	OnboardingVersion            int    `json:"onboarding_version"`
	OnboardingCompletedAt        string `json:"onboarding_completed_at,omitempty"`
	MaxConcurrentTurns           int    `json:"max_concurrent_turns"`
	DefaultBudgetTokens          int64  `json:"default_budget_tokens"`
	CompactThresholdTokens       int64  `json:"compact_threshold_tokens"`
	AutoContinue                 bool   `json:"auto_continue"`
	AutoContinueMaxHops          int    `json:"auto_continue_max_hops"`
	DefaultAgentProfile          string `json:"default_profile,omitempty"`
	DefaultSubagentProfile       string `json:"default_subagent_profile,omitempty"`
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
	IndexEnabled                 bool   `json:"index_enabled"`
	IndexAllowRemoteEmbeddings   bool   `json:"index_allow_remote_embeddings"`
	IndexMaxFileBytes            int    `json:"index_max_file_bytes"`
	IndexMaxChunksPerRoot        int    `json:"index_max_chunks_per_root"`
	IndexChunkLines              int    `json:"index_chunk_lines"`
	IndexChunkOverlapLines       int    `json:"index_chunk_overlap_lines"`
	ActiveAIEnabled              bool   `json:"active_ai_enabled"`
	ActiveAIPerMinute            int    `json:"active_ai_per_minute"`
	MaxMessageBytes              int    `json:"max_message_bytes"`
	NotificationsEnabled         bool   `json:"notifications_enabled"`
	PaneHistory                  bool   `json:"pane_history"`
	AllowEnvSecrets              bool   `json:"allow_env_secrets"`
	RulesCheck                   bool   `json:"rules_check"`
	RulesURL                     string `json:"rules_url"`
	RetentionRawOutputDays       int    `json:"retention_raw_output_days"`
	RetentionPlainOutputDays     int    `json:"retention_plain_output_days"`
	RetentionClosedStructureDays int    `json:"retention_closed_structure_days"`
	RetentionAuditDays           int    `json:"retention_audit_days"`
	StallLocalS                  int    `json:"stall_local_s"`
	StallRemoteS                 int    `json:"stall_remote_s"`
	WorktreeCommitTimeoutS       int    `json:"worktree_commit_timeout_s"`
	OTelEndpoint                 string `json:"otel_endpoint,omitempty"`
	RemoteSSH                    string `json:"remote_ssh,omitempty"`
	RemoteUmb                    string `json:"remote_umb,omitempty"`
}

// ConfigProviderView describes one provider configured in `models.toml` without secrets.
type ConfigProviderView struct {
	ID         string            `json:"id"`
	Type       string            `json:"type"`
	BaseURL    string            `json:"base_url,omitempty"`
	Credential string            `json:"credential,omitempty"`
	Health     string            `json:"health"`
	Reason     string            `json:"reason,omitempty"`
	Roles      map[string]string `json:"roles,omitempty"`
}

// ModelsConfigView is the secret-free summary of `models.toml`.
type ModelsConfigView struct {
	Policy              string               `json:"policy"`
	Offline             bool                 `json:"offline"`
	MaxCostUSDPerThread float64              `json:"max_cost_usd_per_thread"`
	BreakerFailures     int                  `json:"breaker_failures"`
	BreakerCooldownS    int                  `json:"breaker_cooldown"`
	Classes             map[string][]string  `json:"classes"`
	Providers           []ConfigProviderView `json:"providers"`
}

// OnboardingStatusView reports onboarding completion and local Ollama discovery.
type OnboardingStatusView struct {
	Completed           bool     `json:"completed"`
	NeedsOnboarding     bool     `json:"needs_onboarding"`
	Version             int      `json:"version"`
	CompletedAt         string   `json:"completed_at,omitempty"`
	OllamaDetected      bool     `json:"ollama_detected"`
	OllamaModels        []string `json:"ollama_models"`
	ConfiguredProviders int      `json:"configured_providers"`
}

// FullConfigView is `config.settings.get`'s answer (§5.64).
type FullConfigView struct {
	Settings   FullSettingsView     `json:"settings"`
	Models     ModelsConfigView     `json:"models"`
	Onboarding OnboardingStatusView `json:"onboarding"`
	ConfigDir  string               `json:"config_dir"`
}

// SettingsPatchParams carries optional `config.toml` overrides for `config.settings.update`.
type SettingsPatchParams struct {
	DesktopTheme                 *string `json:"desktop_theme,omitempty"`
	DesktopAccent                *string `json:"desktop_accent,omitempty"`
	DesktopLanguage              *string `json:"desktop_language,omitempty"`
	DesktopSidebarCollapsed      *bool   `json:"desktop_sidebar_collapsed,omitempty"`
	OnboardingCompleted          *bool   `json:"onboarding_completed,omitempty"`
	MaxConcurrentTurns           *int    `json:"max_concurrent_turns,omitempty"`
	DefaultBudgetTokens          *int64  `json:"default_budget_tokens,omitempty"`
	CompactThresholdTokens       *int64  `json:"compact_threshold_tokens,omitempty"`
	AutoContinue                 *bool   `json:"auto_continue,omitempty"`
	AutoContinueMaxHops          *int    `json:"auto_continue_max_hops,omitempty"`
	DefaultAgentProfile          *string `json:"default_profile,omitempty"`
	DefaultSubagentProfile       *string `json:"default_subagent_profile,omitempty"`
	HarnessProfile               *string `json:"harness_profile,omitempty"`
	HarnessDoomLoopThreshold     *int    `json:"harness_doom_loop_threshold,omitempty"`
	HarnessDoomLoopWindow        *int    `json:"harness_doom_loop_window,omitempty"`
	HarnessToolRepairConsecutive *int    `json:"harness_tool_repair_consecutive,omitempty"`
	HarnessToolRepairPerTurn     *int    `json:"harness_tool_repair_per_turn,omitempty"`
	HarnessReadOnlyParallelLimit *int    `json:"harness_readonly_parallel_limit,omitempty"`
	HarnessOffloadThresholdBytes *int    `json:"harness_offload_threshold_bytes,omitempty"`
	HarnessVerifyCommand         *string `json:"harness_verify_command,omitempty"`
	HarnessVerifyTimeoutS        *int    `json:"harness_verify_timeout_s,omitempty"`
	HarnessMaxVerifyRetries      *int    `json:"harness_max_verify_retries,omitempty"`
	HarnessRubricModel           *string `json:"harness_rubric_model,omitempty"`
	HarnessRubricPrompt          *string `json:"harness_rubric_prompt,omitempty"`
	IndexEnabled                 *bool   `json:"index_enabled,omitempty"`
	IndexAllowRemoteEmbeddings   *bool   `json:"index_allow_remote_embeddings,omitempty"`
	IndexMaxFileBytes            *int    `json:"index_max_file_bytes,omitempty"`
	IndexMaxChunksPerRoot        *int    `json:"index_max_chunks_per_root,omitempty"`
	IndexChunkLines              *int    `json:"index_chunk_lines,omitempty"`
	IndexChunkOverlapLines       *int    `json:"index_chunk_overlap_lines,omitempty"`
	ActiveAIEnabled              *bool   `json:"active_ai_enabled,omitempty"`
	ActiveAIPerMinute            *int    `json:"active_ai_per_minute,omitempty"`
	MaxMessageBytes              *int    `json:"max_message_bytes,omitempty"`
	NotificationsEnabled         *bool   `json:"notifications_enabled,omitempty"`
	PaneHistory                  *bool   `json:"pane_history,omitempty"`
	AllowEnvSecrets              *bool   `json:"allow_env_secrets,omitempty"`
	RulesCheck                   *bool   `json:"rules_check,omitempty"`
	RulesURL                     *string `json:"rules_url,omitempty"`
	RetentionRawOutputDays       *int    `json:"retention_raw_output_days,omitempty"`
	RetentionPlainOutputDays     *int    `json:"retention_plain_output_days,omitempty"`
	RetentionClosedStructureDays *int    `json:"retention_closed_structure_days,omitempty"`
	RetentionAuditDays           *int    `json:"retention_audit_days,omitempty"`
	StallLocalS                  *int    `json:"stall_local_s,omitempty"`
	StallRemoteS                 *int    `json:"stall_remote_s,omitempty"`
	WorktreeCommitTimeoutS       *int    `json:"worktree_commit_timeout_s,omitempty"`
	OTelEndpoint                 *string `json:"otel_endpoint,omitempty"`
	RemoteSSH                    *string `json:"remote_ssh,omitempty"`
	RemoteUmb                    *string `json:"remote_umb,omitempty"`
}

// OAuthPatchParams configures a provider's `[providers.oauth]` block (delta `2026-12-provider-patch-oauth`).
type OAuthPatchParams struct {
	Preset          string   `json:"preset"`
	Flow            string   `json:"flow,omitempty"`
	ClientID        string   `json:"client_id,omitempty"`
	ClientSecretRef string   `json:"client_secret_ref,omitempty"`
	AuthURL         string   `json:"auth_url,omitempty"`
	TokenURL        string   `json:"token_url,omitempty"`
	DeviceURL       string   `json:"device_url,omitempty"`
	Scopes          []string `json:"scopes,omitempty"`
	KeyringPath     string   `json:"keyring_path,omitempty"`
}

// ProviderPatchParams configures one provider entry in `models.toml` (references only, no plaintext secrets).
type ProviderPatchParams struct {
	ID          string            `json:"id"`
	Type        string            `json:"type"`
	BaseURL     string            `json:"base_url,omitempty"`
	APIKeyRef   string            `json:"api_key_ref,omitempty"`
	OAuth       *OAuthPatchParams `json:"oauth,omitempty"`
	MaxParallel int               `json:"max_parallel,omitempty"`
}

// ModelsPatchParams carries optional `models.toml` updates.
type ModelsPatchParams struct {
	Policy              *string              `json:"policy,omitempty"`
	Offline             *bool                `json:"offline,omitempty"`
	MaxCostUSDPerThread *float64             `json:"max_cost_usd_per_thread,omitempty"`
	BreakerFailures     *int                 `json:"breaker_failures,omitempty"`
	BreakerCooldownS    *int                 `json:"breaker_cooldown,omitempty"`
	Classes             map[string][]string  `json:"classes,omitempty"`
	UpsertProvider      *ProviderPatchParams `json:"upsert_provider,omitempty"`
	RemoveProviderID    string               `json:"remove_provider_id,omitempty"`
}

// SettingsUpdateView is `config.settings.update`'s answer.
type SettingsUpdateView struct {
	Settings        FullSettingsView `json:"settings"`
	Models          ModelsConfigView `json:"models"`
	AppliedLive     []string         `json:"applied_live"`
	RestartRequired []string         `json:"restart_required"`
	SnapshotRev     string           `json:"snapshot_rev,omitempty"`
}

// OnboardingCompleteParams drives `config.onboarding.complete` (§5.64).
type OnboardingCompleteParams struct {
	Skip         bool                 `json:"skip,omitempty"`
	Language     string               `json:"language,omitempty"`
	Theme        string               `json:"theme,omitempty"`
	Offline      *bool                `json:"offline,omitempty"`
	RouterPolicy string               `json:"router_policy,omitempty"`
	Provider     *ProviderPatchParams `json:"provider,omitempty"`
	APIKey       string               `json:"api_key,omitempty"`
	Classes      map[string][]string  `json:"classes,omitempty"`
	Settings     *SettingsPatchParams `json:"settings,omitempty"`
}

// OnboardingCompleteView is `config.onboarding.complete`'s answer.
type OnboardingCompleteView struct {
	Onboarding      OnboardingStatusView `json:"onboarding"`
	Settings        FullSettingsView     `json:"settings"`
	Models          ModelsConfigView     `json:"models"`
	RestartRequired []string             `json:"restart_required"`
	SnapshotRev     string               `json:"snapshot_rev,omitempty"`
}

func sanitizeFullSettings(s *FullSettingsView) {
	s.DesktopTheme = printable(s.DesktopTheme)
	s.DesktopAccent = printable(s.DesktopAccent)
	s.DesktopLanguage = printable(s.DesktopLanguage)
	s.HarnessProfile = printable(s.HarnessProfile)
	s.HarnessVerifyCommand = printable(s.HarnessVerifyCommand)
	s.HarnessRubricModel = printable(s.HarnessRubricModel)
	s.HarnessRubricPrompt = printable(s.HarnessRubricPrompt)
	s.RulesURL = printable(s.RulesURL)
	s.OTelEndpoint = printable(s.OTelEndpoint)
	s.RemoteSSH = printable(s.RemoteSSH)
	s.RemoteUmb = printable(s.RemoteUmb)
}

func sanitizeFullConfig(v *FullConfigView) {
	sanitizeFullSettings(&v.Settings)
	v.ConfigDir = printable(v.ConfigDir)
	v.Models.Policy = printable(v.Models.Policy)
	for i := range v.Models.Providers {
		v.Models.Providers[i].ID = printable(v.Models.Providers[i].ID)
		v.Models.Providers[i].Type = printable(v.Models.Providers[i].Type)
		v.Models.Providers[i].BaseURL = printable(v.Models.Providers[i].BaseURL)
		v.Models.Providers[i].Credential = printable(v.Models.Providers[i].Credential)
		v.Models.Providers[i].Health = printable(v.Models.Providers[i].Health)
		v.Models.Providers[i].Reason = printable(v.Models.Providers[i].Reason)
	}
	for i := range v.Onboarding.OllamaModels {
		v.Onboarding.OllamaModels[i] = printable(v.Onboarding.OllamaModels[i])
	}
}

// SettingsGet calls `config.settings.get` (API §5.64).
func (b *Bridge) SettingsGet() (FullConfigView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out FullConfigView
	if err := b.current().Call(ctx, "config.settings.get", map[string]any{}, &out); err != nil {
		return FullConfigView{}, err
	}
	sanitizeFullConfig(&out)
	return out, nil
}

// SettingsUpdate calls `config.settings.update` (API §5.64, `userOnly`).
func (b *Bridge) SettingsUpdate(settings *SettingsPatchParams, models *ModelsPatchParams, message string) (SettingsUpdateView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{}
	if settings != nil {
		params["settings"] = settings
	}
	if models != nil {
		params["models"] = models
	}
	if message != "" {
		params["message"] = message
	}
	var out SettingsUpdateView
	if err := b.current().Call(ctx, "config.settings.update", params, &out); err != nil {
		return SettingsUpdateView{}, err
	}
	sanitizeFullSettings(&out.Settings)
	return out, nil
}

// OnboardingComplete calls `config.onboarding.complete` (API §5.64, `userOnly`).
func (b *Bridge) OnboardingComplete(req OnboardingCompleteParams) (OnboardingCompleteView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out OnboardingCompleteView
	if err := b.current().Call(ctx, "config.onboarding.complete", req, &out); err != nil {
		return OnboardingCompleteView{}, err
	}
	sanitizeFullSettings(&out.Settings)
	return out, nil
}
