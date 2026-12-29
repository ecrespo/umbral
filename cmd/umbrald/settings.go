package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/api"
	"github.com/ecrespo/umbral/internal/config"
	"github.com/ecrespo/umbral/internal/configver"
	"github.com/ecrespo/umbral/internal/security"
)

const (
	onboardingCurrentVersion = 1
	ollamaLoopbackTagsURL    = "http://127.0.0.1:11434/api/tags"
)

type daemonSettingsService struct {
	settingsPath           string
	modelsPath             string
	providers              *providerConfig
	auth                   *security.AuthService
	configVer              *configver.Service
	onAgentSettingsChanged func(defaultBudget, compactThreshold int64, primary, subagent string, autoContinue bool, autoContinueMaxHops int)
	logger                 *slog.Logger
}

func newDaemonSettingsService(
	settingsPath, modelsPath string,
	providers *providerConfig,
	auth *security.AuthService,
	configVer *configver.Service,
	logger *slog.Logger,
) *daemonSettingsService {
	return &daemonSettingsService{
		settingsPath: settingsPath,
		modelsPath:   modelsPath,
		providers:    providers,
		auth:         auth,
		configVer:    configVer,
		logger:       logger,
	}
}

func (s *daemonSettingsService) GetFull(ctx context.Context) (api.FullConfigResult, error) {
	settings, err := config.LoadSettings(s.logger, s.settingsPath)
	if err != nil {
		return api.FullConfigResult{}, fileInvalid(s.settingsPath, err)
	}
	models, err := config.LoadModels(s.modelsPath)
	if err != nil {
		return api.FullConfigResult{}, fileInvalid(s.modelsPath, err)
	}
	var liveProviders []api.ConfigProvider
	if s.providers != nil {
		if view, verr := s.providers.Get(ctx); verr == nil {
			liveProviders = view.Providers
		}
	}
	ollamaOK, ollamaModels := probeLocalOllama(ctx)
	return api.FullConfigResult{
		Settings: toFullSettingsView(settings),
		Models:   toModelsConfigView(models, liveProviders),
		Onboarding: api.OnboardingStatusView{
			Completed:           settings.Onboarding.Completed,
			NeedsOnboarding:     !settings.Onboarding.Completed && len(models.Providers) == 0,
			Version:             settings.Onboarding.Version,
			CompletedAt:         settings.Onboarding.CompletedAt,
			OllamaDetected:      ollamaOK,
			OllamaModels:        ollamaModels,
			ConfiguredProviders: len(models.Providers),
		},
		ConfigDir: filepath.Dir(s.settingsPath),
	}, nil
}

func (s *daemonSettingsService) Update(ctx context.Context, req api.SettingsUpdateParams) (api.SettingsUpdateResult, error) {
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		msg = "settings: update configuration"
	}
	var appliedLive, restartRequired []string

	if req.Settings != nil {
		updated, changed, err := config.SaveSettingsPatch(s.settingsPath, *req.Settings)
		if err != nil {
			return api.SettingsUpdateResult{}, fileInvalid(s.settingsPath, err)
		}
		if s.onAgentSettingsChanged != nil {
			s.onAgentSettingsChanged(
				updated.DefaultBudgetTokens,
				updated.CompactThresholdTokens,
				updated.DefaultAgentProfile,
				updated.DefaultSubagentProfile,
				updated.AutoContinue,
				updated.AutoContinueMaxHops,
			)
		}
		for _, k := range changed {
			if config.IsLiveSettingKey(k) {
				appliedLive = append(appliedLive, k)
			} else {
				restartRequired = append(restartRequired, k)
			}
		}
	}
	if req.Models != nil {
		if _, err := config.SaveModelsPatch(s.modelsPath, *req.Models); err != nil {
			return api.SettingsUpdateResult{}, fileInvalid(s.modelsPath, err)
		}
		appliedLive = append(appliedLive, "models.toml")
	}

	if s.providers != nil {
		if _, err := s.providers.Reload(ctx); err != nil {
			return api.SettingsUpdateResult{}, err
		}
	}
	rev := s.snapshot(ctx, msg)

	full, err := s.GetFull(ctx)
	if err != nil {
		return api.SettingsUpdateResult{}, err
	}
	sort.Strings(appliedLive)
	sort.Strings(restartRequired)
	return api.SettingsUpdateResult{
		Settings:        full.Settings,
		Models:          full.Models,
		AppliedLive:     appliedLive,
		RestartRequired: restartRequired,
		SnapshotRev:     rev,
	}, nil
}

func (s *daemonSettingsService) CompleteOnboarding(ctx context.Context, req api.OnboardingCompleteParams) (api.OnboardingCompleteResult, error) {
	// 1. Store any supplied API key strictly in the OS keyring — NEVER write plaintext secrets (Art. 4).
	if req.Provider != nil && strings.TrimSpace(req.APIKey) != "" {
		if req.Provider.OAuth != nil {
			return api.OnboardingCompleteResult{}, api.ValidationError("cannot specify both api_key and provider.oauth")
		}
		if s.auth == nil {
			return api.OnboardingCompleteResult{}, api.ValidationError("keyring auth service is unavailable")
		}
		provID := strings.TrimSpace(req.Provider.ID)
		if provID == "" {
			return api.OnboardingCompleteResult{}, api.ValidationError("provider.id is required when api_key is set")
		}
		keyPath := "umbral/" + provID
		if err := s.auth.SetKey(ctx, keyPath, req.APIKey); err != nil {
			return api.OnboardingCompleteResult{}, err
		}
		req.Provider.APIKeyRef = "keyring:" + keyPath
	}

	// 2. Patch models.toml when non-skip onboarding configured routing/provider/classes.
	if !req.Skip && (req.Provider != nil || req.Offline != nil || strings.TrimSpace(req.RouterPolicy) != "" || len(req.Classes) > 0) {
		mp := config.ModelsPatch{
			Offline:        req.Offline,
			Classes:        req.Classes,
			UpsertProvider: req.Provider,
		}
		if pol := strings.TrimSpace(req.RouterPolicy); pol != "" {
			mp.Policy = &pol
		}
		if _, err := config.SaveModelsPatch(s.modelsPath, mp); err != nil {
			return api.OnboardingCompleteResult{}, fileInvalid(s.modelsPath, err)
		}
	}

	// 3. Patch config.toml including shared [onboarding] completion state.
	var sp config.SettingsPatch
	if req.Settings != nil {
		sp = *req.Settings
	}
	if !req.Skip {
		// Seed interactive orchestrator + coder subagent workflow and auto-continue defaults
		// for both Umbral Code and Umbral Desktop unless explicitly overridden (DD-045, DD-046).
		if sp.DefaultAgentProfile == nil {
			p := config.DefaultPrimaryAgentProfile
			sp.DefaultAgentProfile = &p
		}
		if sp.DefaultSubagentProfile == nil {
			sub := config.DefaultSubagentAgentProfile
			sp.DefaultSubagentProfile = &sub
		}
		if sp.AutoContinue == nil {
			on := config.DefaultAutoContinue
			sp.AutoContinue = &on
		}
		if sp.AutoContinueMaxHops == nil {
			hops := config.DefaultAutoContinueMaxHops
			sp.AutoContinueMaxHops = &hops
		}
	}
	if lang := strings.TrimSpace(req.Language); lang != "" {
		sp.DesktopLanguage = &lang
	}
	if theme := strings.TrimSpace(req.Theme); theme != "" {
		sp.DesktopTheme = &theme
	}
	done := true
	ver := onboardingCurrentVersion
	now := time.Now().UTC().Format(time.RFC3339)
	sp.OnboardingCompleted = &done
	sp.OnboardingVersion = &ver
	sp.OnboardingCompletedAt = &now

	updated, changed, err := config.SaveSettingsPatch(s.settingsPath, sp)
	if err != nil {
		return api.OnboardingCompleteResult{}, fileInvalid(s.settingsPath, err)
	}
	if s.onAgentSettingsChanged != nil {
		s.onAgentSettingsChanged(
			updated.DefaultBudgetTokens,
			updated.CompactThresholdTokens,
			updated.DefaultAgentProfile,
			updated.DefaultSubagentProfile,
			updated.AutoContinue,
			updated.AutoContinueMaxHops,
		)
	}
	var restartRequired []string
	for _, k := range changed {
		if !config.IsLiveSettingKey(k) {
			restartRequired = append(restartRequired, k)
		}
	}

	if s.providers != nil {
		_, _ = s.providers.Reload(ctx)
	}
	rev := s.snapshot(ctx, "onboarding: complete setup wizard")

	full, err := s.GetFull(ctx)
	if err != nil {
		return api.OnboardingCompleteResult{}, err
	}
	return api.OnboardingCompleteResult{
		Onboarding:      full.Onboarding,
		Settings:        full.Settings,
		Models:          full.Models,
		RestartRequired: restartRequired,
		SnapshotRev:     rev,
	}, nil
}

func (s *daemonSettingsService) snapshot(ctx context.Context, message string) string {
	if s.configVer == nil {
		return ""
	}
	res, err := s.configVer.Snapshot(ctx, message, "user")
	if err != nil {
		if s.logger != nil {
			s.logger.Warn("config snapshot failed after settings update", slog.Any("error", err))
		}
		return ""
	}
	return res.Revision.ShortHash
}

// probeLocalOllama checks loopback 127.0.0.1:11434/api/tags (zero external egress, Art. 4)
// so the Onboarding Wizard can auto-offer local Ollama models.
func probeLocalOllama(ctx context.Context) (bool, []string) {
	pctx, cancel := context.WithTimeout(ctx, 400*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, ollamaLoopbackTagsURL, http.NoBody)
	if err != nil {
		return false, nil
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false, nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return false, nil
	}
	var body struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return true, nil
	}
	names := make([]string, 0, len(body.Models))
	for _, m := range body.Models {
		if n := strings.TrimSpace(m.Name); n != "" {
			names = append(names, n)
		}
	}
	return true, names
}

func toFullSettingsView(s config.Settings) api.FullSettingsView {
	return api.FullSettingsView{
		DesktopTheme:                 s.Desktop.Theme,
		DesktopAccent:                s.Desktop.Accent,
		DesktopLanguage:              s.Desktop.Language,
		DesktopSidebarCollapsed:      s.Desktop.SidebarCollapsed,
		OnboardingCompleted:          s.Onboarding.Completed,
		OnboardingVersion:            s.Onboarding.Version,
		OnboardingCompletedAt:        s.Onboarding.CompletedAt,
		MaxConcurrentTurns:           s.MaxConcurrentTurns,
		DefaultBudgetTokens:          s.DefaultBudgetTokens,
		CompactThresholdTokens:       s.CompactThresholdTokens,
		DefaultAgentProfile:          s.DefaultAgentProfile,
		DefaultSubagentProfile:       s.DefaultSubagentProfile,
		AutoContinue:                 s.AutoContinue,
		AutoContinueMaxHops:          s.AutoContinueMaxHops,
		HarnessProfile:               s.Harness.Name,
		HarnessDoomLoopThreshold:     s.Harness.DoomLoopThreshold,
		HarnessDoomLoopWindow:        s.Harness.DoomLoopWindow,
		HarnessToolRepairConsecutive: s.Harness.ToolRepairConsecutive,
		HarnessToolRepairPerTurn:     s.Harness.ToolRepairPerTurn,
		HarnessReadOnlyParallelLimit: s.Harness.ReadOnlyParallelLimit,
		HarnessOffloadThresholdBytes: s.Harness.OffloadThresholdBytes,
		HarnessVerifyCommand:         strings.Join(s.Harness.VerifyCommands, "; "),
		HarnessVerifyTimeoutS:        s.Harness.VerifyTimeoutS,
		HarnessMaxVerifyRetries:      s.Harness.MaxVerifyRetries,
		HarnessRubricModel:           s.Harness.RubricModel,
		HarnessRubricPrompt:          s.Harness.RubricPrompt,
		IndexEnabled:                 s.Index.Enabled,
		IndexAllowRemoteEmbeddings:   s.Index.AllowRemoteEmbeddings,
		IndexMaxFileBytes:            s.Index.MaxFileBytes,
		IndexMaxChunksPerRoot:        s.Index.MaxChunksPerRoot,
		IndexChunkLines:              s.Index.ChunkLines,
		IndexChunkOverlapLines:       s.Index.ChunkOverlapLines,
		ActiveAIEnabled:              s.ActiveAI.Enabled,
		ActiveAIPerMinute:            s.ActiveAI.PerMinute,
		MaxMessageBytes:              s.MaxMessageBytes,
		NotificationsEnabled:         s.NotificationsEnabled,
		PaneHistory:                  s.PaneHistory,
		AllowEnvSecrets:              s.AllowEnvSecrets,
		RulesCheck:                   s.RulesCheck,
		RulesURL:                     s.RulesURL,
		RetentionRawOutputDays:       s.Retention.RawOutputDays,
		RetentionPlainOutputDays:     s.Retention.PlainOutputDays,
		RetentionClosedStructureDays: s.Retention.ClosedStructureDays,
		RetentionAuditDays:           s.Retention.AuditDays,
		StallLocalS:                  s.Stall.LocalS,
		StallRemoteS:                 s.Stall.RemoteS,
		WorktreeCommitTimeoutS:       s.WorktreeCommitTimeoutS,
		OTelEndpoint:                 s.OTelEndpoint,
		RemoteSSH:                    s.Remote.SSH,
		RemoteUmb:                    s.Remote.Umb,
	}
}

func toModelsConfigView(m config.Models, liveProviders []api.ConfigProvider) api.ModelsConfigView {
	classes := make(map[string][]string, len(m.Classes))
	for k, v := range m.Classes {
		cp := make([]string, len(v))
		copy(cp, v)
		classes[k] = cp
	}
	provs := liveProviders
	if len(provs) == 0 && len(m.Providers) > 0 {
		provs = make([]api.ConfigProvider, 0, len(m.Providers))
		for _, p := range m.Providers {
			var roles map[string]string
			if len(p.Roles) > 0 {
				roles = make(map[string]string, len(p.Roles))
				for k, v := range p.Roles {
					roles[k] = v
				}
			}
			provs = append(provs, api.ConfigProvider{
				ID:         p.ID,
				Type:       p.Type,
				BaseURL:    p.BaseURL,
				Credential: p.Credential.String(),
				Health:     "ok",
				Roles:      roles,
			})
		}
	}
	return api.ModelsConfigView{
		Policy:              m.Router.Policy,
		Offline:             m.Router.Offline,
		MaxCostUSDPerThread: float64(m.Router.MaxCostMicroUSDPerThread) / 1_000_000.0,
		BreakerFailures:     m.Router.BreakerFailures,
		BreakerCooldownS:    m.Router.BreakerCooldownS,
		Classes:             classes,
		Providers:           provs,
	}
}
