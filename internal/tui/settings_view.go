package tui

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

const (
	setCatAppearance = 0
	setCatModels     = 1
	setCatAgents     = 2
	setCatIndex      = 3
	setCatSecurity   = 4
	setCatCount      = 5

	setFieldKindBool   = "bool"
	setFieldKindEnum   = "enum"
	setFieldKindInt    = "int"
	setFieldKindInt64  = "int64"
	setFieldKindFloat  = "float"
	setFieldKindString = "string"
	setFieldKindCSV    = "csv"
)

var (
	setPolicies        = []string{onbPolicyLocalFirst, "cost", "quality"}
	setHarnessProfiles = []string{"conservative", "balanced", "thorough"}
	setCategoryTitles  = []string{
		"Appearance",
		"Models & Routing",
		"Agents & Harness",
		"Index & Active AI",
		"Security & Advanced",
	}
)

type settingsFieldSpec struct {
	key     string
	label   string
	kind    string
	live    bool
	warning string
	options []string
	get     func(*ports.FullConfigView) string
	set     func(*ports.FullConfigView, string) error
}

type settingsOverlayView struct {
	loading bool
	saving  bool
	dirty   bool
	err     error
	notice  string

	catIdx   int
	fieldIdx int
	editing  bool
	editBuf  string

	cfg          ports.FullConfigView
	lastRestart  []string
	lastSnapshot string
}

type (
	settingsLoadedMsg struct {
		cfg ports.FullConfigView
		err error
	}
	settingsSavedMsg struct {
		res ports.SettingsUpdateResult
		err error
	}
)

// SettingsOverlayOpen reports whether the `/settings` interactive overlay is open (REQ-CFG-007).
func (m *Model) SettingsOverlayOpen() bool { return m.agent.settingsView != nil }

func (m *Model) openSettingsView() tea.Cmd {
	m.closeAllAgentOverlays()
	m.agent.open = true
	m.agent.mode = true
	m.agent.settingsView = &settingsOverlayView{loading: true}
	return m.loadSettingsViewCmd()
}

func (m *Model) loadSettingsViewCmd() tea.Cmd {
	cli, ok := m.daemon.(ports.SettingsClient)
	if !ok {
		return func() tea.Msg {
			return settingsLoadedMsg{err: errors.New("daemon client does not support config.settings.*")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		cfg, err := cli.SettingsGet(ctx)
		return settingsLoadedMsg{cfg: cfg, err: err}
	}
}

func (m *Model) saveSettingsViewCmd(sp *ports.SettingsPatch, mp *ports.ModelsPatch, msg string) tea.Cmd {
	cli, ok := m.daemon.(ports.SettingsClient)
	if !ok {
		return func() tea.Msg {
			return settingsSavedMsg{err: errors.New("daemon client does not support config.settings.update")}
		}
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		res, err := cli.SettingsUpdate(ctx, sp, mp, msg)
		return settingsSavedMsg{res: res, err: err}
	}
}

func (m *Model) settingsViewLoaded(msg settingsLoadedMsg) {
	v := m.agent.settingsView
	if v == nil {
		return
	}
	v.loading = false
	if msg.err != nil {
		v.err = msg.err
		return
	}
	v.err = nil
	v.cfg = msg.cfg
	if v.cfg.Models.Classes == nil {
		v.cfg.Models.Classes = map[string][]string{}
	}
	v.dirty = false
}

func (m *Model) settingsViewSaved(msg settingsSavedMsg) {
	v := m.agent.settingsView
	if v == nil {
		return
	}
	v.saving = false
	if msg.err != nil {
		v.err = msg.err
		return
	}
	v.err = nil
	v.dirty = false
	v.cfg.Settings = msg.res.Settings
	v.cfg.Models = msg.res.Models
	v.lastRestart = append([]string(nil), msg.res.RestartRequired...)
	v.lastSnapshot = msg.res.SnapshotRev
	if len(msg.res.RestartRequired) > 0 {
		v.notice = fmt.Sprintf("Saved (rev %s) — restart umbrald for: %s",
			oneLine(msg.res.SnapshotRev), strings.Join(msg.res.RestartRequired, ", "))
	} else {
		v.notice = fmt.Sprintf("Saved & applied live (rev %s): %s",
			oneLine(msg.res.SnapshotRev), strings.Join(msg.res.AppliedLive, ", "))
	}
}

func settingsFieldsForCategory(cat int) []settingsFieldSpec {
	switch cat {
	case setCatAppearance:
		return []settingsFieldSpec{
			{
				key: "desktop.theme", label: "Theme preset", kind: setFieldKindEnum, live: true, options: onbThemes,
				get: func(c *ports.FullConfigView) string { return c.Settings.DesktopTheme },
				set: func(c *ports.FullConfigView, s string) error { c.Settings.DesktopTheme = s; return nil },
			},
			{
				key: "desktop.accent", label: "Accent (#RRGGBB)", kind: setFieldKindString, live: true,
				get: func(c *ports.FullConfigView) string { return c.Settings.DesktopAccent },
				set: func(c *ports.FullConfigView, s string) error { c.Settings.DesktopAccent = s; return nil },
			},
			{
				key: "desktop.language", label: "Language", kind: setFieldKindEnum, live: true, options: onbLanguages,
				get: func(c *ports.FullConfigView) string { return c.Settings.DesktopLanguage },
				set: func(c *ports.FullConfigView, s string) error { c.Settings.DesktopLanguage = s; return nil },
			},
			{
				key: "desktop.sidebar_collapsed", label: "Sidebar collapsed", kind: setFieldKindBool, live: true,
				get: func(c *ports.FullConfigView) string { return strconv.FormatBool(c.Settings.DesktopSidebarCollapsed) },
				set: func(c *ports.FullConfigView, s string) error {
					b, err := strconv.ParseBool(s)
					if err != nil {
						return err
					}
					c.Settings.DesktopSidebarCollapsed = b
					return nil
				},
			},
		}
	case setCatModels:
		return []settingsFieldSpec{
			{
				key: "router.policy", label: "Router policy", kind: setFieldKindEnum, live: true, options: setPolicies,
				get: func(c *ports.FullConfigView) string { return c.Models.Policy },
				set: func(c *ports.FullConfigView, s string) error { c.Models.Policy = s; return nil },
			},
			{
				key: "router.offline", label: "Offline / local-only", kind: setFieldKindBool, live: true,
				get: func(c *ports.FullConfigView) string { return strconv.FormatBool(c.Models.Offline) },
				set: func(c *ports.FullConfigView, s string) error {
					b, err := strconv.ParseBool(s)
					if err != nil {
						return err
					}
					c.Models.Offline = b
					return nil
				},
			},
			{
				key: "router.max_cost_usd_per_thread", label: "Max cost USD/thread", kind: setFieldKindFloat, live: true,
				get: func(c *ports.FullConfigView) string {
					return strconv.FormatFloat(c.Models.MaxCostUSDPerThread, 'f', -1, 64)
				},
				set: func(c *ports.FullConfigView, s string) error {
					f, err := strconv.ParseFloat(s, 64)
					if err != nil || f < 0 {
						return errors.New("max_cost_usd_per_thread must be a number >= 0")
					}
					c.Models.MaxCostUSDPerThread = f
					return nil
				},
			},
			{
				key: "router.breaker_failures", label: "Breaker failures", kind: setFieldKindInt, live: true,
				get: func(c *ports.FullConfigView) string { return strconv.Itoa(c.Models.BreakerFailures) },
				set: func(c *ports.FullConfigView, s string) error {
					n, err := strconv.Atoi(s)
					if err != nil || n < 1 {
						return errors.New("breaker_failures must be >= 1")
					}
					c.Models.BreakerFailures = n
					return nil
				},
			},
			{
				key: "router.breaker_cooldown", label: "Breaker cooldown (s)", kind: setFieldKindInt, live: true,
				get: func(c *ports.FullConfigView) string { return strconv.Itoa(c.Models.BreakerCooldownS) },
				set: func(c *ports.FullConfigView, s string) error {
					n, err := strconv.Atoi(s)
					if err != nil || n < 1 {
						return errors.New("breaker_cooldown must be >= 1")
					}
					c.Models.BreakerCooldownS = n
					return nil
				},
			},
			{
				key: "classes.default", label: "Class default (CSV)", kind: setFieldKindCSV, live: true,
				get: func(c *ports.FullConfigView) string { return strings.Join(c.Models.Classes["default"], ", ") },
				set: func(c *ports.FullConfigView, s string) error { setClassCSV(c, "default", s); return nil },
			},
			{
				key: "classes.fast", label: "Class fast (CSV)", kind: setFieldKindCSV, live: true,
				get: func(c *ports.FullConfigView) string { return strings.Join(c.Models.Classes["fast"], ", ") },
				set: func(c *ports.FullConfigView, s string) error { setClassCSV(c, "fast", s); return nil },
			},
			{
				key: "classes.strong", label: "Class strong (CSV)", kind: setFieldKindCSV, live: true,
				get: func(c *ports.FullConfigView) string { return strings.Join(c.Models.Classes["strong"], ", ") },
				set: func(c *ports.FullConfigView, s string) error { setClassCSV(c, "strong", s); return nil },
			},
			{
				key: "classes.embed", label: "Class embed (CSV)", kind: setFieldKindCSV, live: true,
				get: func(c *ports.FullConfigView) string { return strings.Join(c.Models.Classes["embed"], ", ") },
				set: func(c *ports.FullConfigView, s string) error { setClassCSV(c, "embed", s); return nil },
			},
		}
	case setCatAgents:
		return []settingsFieldSpec{
			{
				key: "agent.default_budget_tokens", label: "Default budget tokens", kind: setFieldKindInt64, live: true,
				get: func(c *ports.FullConfigView) string { return strconv.FormatInt(c.Settings.DefaultBudgetTokens, 10) },
				set: func(c *ports.FullConfigView, s string) error {
					n, err := strconv.ParseInt(s, 10, 64)
					if err != nil || n <= 0 {
						return errors.New("default_budget_tokens must be a positive integer")
					}
					c.Settings.DefaultBudgetTokens = n
					return nil
				},
			},
			{
				key: "agent.max_concurrent_turns", label: "Max concurrent turns", kind: setFieldKindInt,
				get: func(c *ports.FullConfigView) string { return strconv.Itoa(c.Settings.MaxConcurrentTurns) },
				set: func(c *ports.FullConfigView, s string) error {
					n, err := strconv.Atoi(s)
					if err != nil || n <= 0 {
						return errors.New("max_concurrent_turns must be a positive integer")
					}
					c.Settings.MaxConcurrentTurns = n
					return nil
				},
			},
			{
				key: "agent.compact_threshold_tokens", label: "Auto-compact threshold", kind: setFieldKindInt64, live: true,
				get: func(c *ports.FullConfigView) string { return strconv.FormatInt(c.Settings.CompactThresholdTokens, 10) },
				set: func(c *ports.FullConfigView, s string) error {
					n, err := strconv.ParseInt(s, 10, 64)
					if err != nil || n < 0 {
						return errors.New("compact_threshold_tokens must be >= 0")
					}
					c.Settings.CompactThresholdTokens = n
					return nil
				},
			},
			{
				key: "agents.auto_continue", label: "Auto-continue (Auto-Fork)", kind: setFieldKindBool, live: true,
				get: func(c *ports.FullConfigView) string { return strconv.FormatBool(c.Settings.AutoContinue) },
				set: func(c *ports.FullConfigView, s string) error {
					b, err := strconv.ParseBool(s)
					if err != nil {
						return errors.New("auto_continue must be true or false")
					}
					c.Settings.AutoContinue = b
					return nil
				},
			},
			{
				key: "agents.auto_continue_max_hops", label: "Auto-continue max hops (1-10)", kind: setFieldKindInt, live: true,
				get: func(c *ports.FullConfigView) string {
					if c.Settings.AutoContinueMaxHops <= 0 {
						return "6"
					}
					return strconv.Itoa(c.Settings.AutoContinueMaxHops)
				},
				set: func(c *ports.FullConfigView, s string) error {
					n, err := strconv.Atoi(s)
					if err != nil || n < 1 || n > 10 {
						return errors.New("auto_continue_max_hops must be 1..10")
					}
					c.Settings.AutoContinueMaxHops = n
					return nil
				},
			},
			{
				key: "agents.default_profile", label: "Default primary agent (.md)", kind: setFieldKindString, live: true,
				get: func(c *ports.FullConfigView) string { return c.Settings.DefaultAgentProfile },
				set: func(c *ports.FullConfigView, s string) error {
					c.Settings.DefaultAgentProfile = strings.TrimSpace(s)
					return nil
				},
			},
			{
				key: "agents.default_subagent_profile", label: "Default subagent (.md)", kind: setFieldKindString, live: true,
				get: func(c *ports.FullConfigView) string { return c.Settings.DefaultSubagentProfile },
				set: func(c *ports.FullConfigView, s string) error {
					c.Settings.DefaultSubagentProfile = strings.TrimSpace(s)
					return nil
				},
			},
			{
				key: "harness.profile", label: "Harness profile", kind: setFieldKindEnum, options: setHarnessProfiles,
				get: func(c *ports.FullConfigView) string { return c.Settings.HarnessProfile },
				set: func(c *ports.FullConfigView, s string) error { c.Settings.HarnessProfile = s; return nil },
			},
			{
				key: "harness.doom_loop_threshold", label: "Doom loop threshold", kind: setFieldKindInt,
				get: func(c *ports.FullConfigView) string { return strconv.Itoa(c.Settings.HarnessDoomLoopThreshold) },
				set: func(c *ports.FullConfigView, s string) error {
					n, err := strconv.Atoi(s)
					if err != nil || n < 1 {
						return errors.New("doom_loop_threshold must be >= 1")
					}
					c.Settings.HarnessDoomLoopThreshold = n
					return nil
				},
			},
			{
				key: "harness.readonly_parallel_limit", label: "Read-only parallel limit", kind: setFieldKindInt,
				get: func(c *ports.FullConfigView) string { return strconv.Itoa(c.Settings.HarnessReadOnlyParallelLimit) },
				set: func(c *ports.FullConfigView, s string) error {
					n, err := strconv.Atoi(s)
					if err != nil || n < 1 {
						return errors.New("readonly_parallel_limit must be >= 1")
					}
					c.Settings.HarnessReadOnlyParallelLimit = n
					return nil
				},
			},
			{
				key: "harness.verify_command", label: "Verify command", kind: setFieldKindString,
				get: func(c *ports.FullConfigView) string { return c.Settings.HarnessVerifyCommand },
				set: func(c *ports.FullConfigView, s string) error { c.Settings.HarnessVerifyCommand = s; return nil },
			},
		}
	case setCatIndex:
		return []settingsFieldSpec{
			{
				key: "index.enabled", label: "Local Semantic Index", kind: setFieldKindBool,
				get: func(c *ports.FullConfigView) string { return strconv.FormatBool(c.Settings.IndexEnabled) },
				set: func(c *ports.FullConfigView, s string) error {
					b, err := strconv.ParseBool(s)
					if err != nil {
						return err
					}
					c.Settings.IndexEnabled = b
					return nil
				},
			},
			{
				key: "index.allow_remote_embeddings", label: "Allow remote embeddings", kind: setFieldKindBool,
				warning: "⚠ Sends code chunks to remote embedding providers (Art. 4).",
				get:     func(c *ports.FullConfigView) string { return strconv.FormatBool(c.Settings.IndexAllowRemoteEmbeddings) },
				set: func(c *ports.FullConfigView, s string) error {
					b, err := strconv.ParseBool(s)
					if err != nil {
						return err
					}
					c.Settings.IndexAllowRemoteEmbeddings = b
					return nil
				},
			},
			{
				key: "index.max_file_bytes", label: "Max file bytes", kind: setFieldKindInt,
				get: func(c *ports.FullConfigView) string { return strconv.Itoa(c.Settings.IndexMaxFileBytes) },
				set: func(c *ports.FullConfigView, s string) error {
					n, err := strconv.Atoi(s)
					if err != nil || n < 1024 {
						return errors.New("max_file_bytes must be >= 1024")
					}
					c.Settings.IndexMaxFileBytes = n
					return nil
				},
			},
			{
				key: "index.chunk_lines", label: "Chunk lines", kind: setFieldKindInt,
				get: func(c *ports.FullConfigView) string { return strconv.Itoa(c.Settings.IndexChunkLines) },
				set: func(c *ports.FullConfigView, s string) error {
					n, err := strconv.Atoi(s)
					if err != nil || n < 10 {
						return errors.New("chunk_lines must be >= 10")
					}
					c.Settings.IndexChunkLines = n
					return nil
				},
			},
			{
				key: "active_ai.enabled", label: "Active AI enabled", kind: setFieldKindBool,
				get: func(c *ports.FullConfigView) string { return strconv.FormatBool(c.Settings.ActiveAIEnabled) },
				set: func(c *ports.FullConfigView, s string) error {
					b, err := strconv.ParseBool(s)
					if err != nil {
						return err
					}
					c.Settings.ActiveAIEnabled = b
					return nil
				},
			},
			{
				key: "active_ai.per_minute", label: "Active AI per minute", kind: setFieldKindInt,
				get: func(c *ports.FullConfigView) string { return strconv.Itoa(c.Settings.ActiveAIPerMinute) },
				set: func(c *ports.FullConfigView, s string) error {
					n, err := strconv.Atoi(s)
					if err != nil || n < 1 {
						return errors.New("active_ai.per_minute must be >= 1")
					}
					c.Settings.ActiveAIPerMinute = n
					return nil
				},
			},
		}
	default:
		return []settingsFieldSpec{
			{
				key: "api.max_message_bytes", label: "API max message bytes", kind: setFieldKindInt, live: true,
				get: func(c *ports.FullConfigView) string { return strconv.Itoa(c.Settings.MaxMessageBytes) },
				set: func(c *ports.FullConfigView, s string) error {
					n, err := strconv.Atoi(s)
					if err != nil || n < 4096 {
						return errors.New("max_message_bytes must be >= 4096")
					}
					c.Settings.MaxMessageBytes = n
					return nil
				},
			},
			{
				key: "notifications.enabled", label: "Notifications enabled", kind: setFieldKindBool,
				get: func(c *ports.FullConfigView) string { return strconv.FormatBool(c.Settings.NotificationsEnabled) },
				set: func(c *ports.FullConfigView, s string) error {
					b, err := strconv.ParseBool(s)
					if err != nil {
						return err
					}
					c.Settings.NotificationsEnabled = b
					return nil
				},
			},
			{
				key: "experimental.pane_history", label: "Pane history (experimental)", kind: setFieldKindBool,
				warning: "⚠ Stores scrollback history locally on disk (Art. 4).",
				get:     func(c *ports.FullConfigView) string { return strconv.FormatBool(c.Settings.PaneHistory) },
				set: func(c *ports.FullConfigView, s string) error {
					b, err := strconv.ParseBool(s)
					if err != nil {
						return err
					}
					c.Settings.PaneHistory = b
					return nil
				},
			},
			{
				key: "secrets.allow_env", label: "Allow env secrets", kind: setFieldKindBool,
				warning: "⚠ Reads provider secrets from process environment (Art. 4/5).",
				get:     func(c *ports.FullConfigView) string { return strconv.FormatBool(c.Settings.AllowEnvSecrets) },
				set: func(c *ports.FullConfigView, s string) error {
					b, err := strconv.ParseBool(s)
					if err != nil {
						return err
					}
					c.Settings.AllowEnvSecrets = b
					return nil
				},
			},
			{
				key: "rules.check", label: "Signed rules check", kind: setFieldKindBool,
				get: func(c *ports.FullConfigView) string { return strconv.FormatBool(c.Settings.RulesCheck) },
				set: func(c *ports.FullConfigView, s string) error {
					b, err := strconv.ParseBool(s)
					if err != nil {
						return err
					}
					c.Settings.RulesCheck = b
					return nil
				},
			},
			{
				key: "retention.raw_output_days", label: "Raw output retention (days)", kind: setFieldKindInt,
				get: func(c *ports.FullConfigView) string { return strconv.Itoa(c.Settings.RetentionRawOutputDays) },
				set: func(c *ports.FullConfigView, s string) error {
					n, err := strconv.Atoi(s)
					if err != nil || n < 1 {
						return errors.New("retention.raw_output_days must be >= 1")
					}
					c.Settings.RetentionRawOutputDays = n
					return nil
				},
			},
			{
				key: "retention.audit_days", label: "Audit retention (days)", kind: setFieldKindInt,
				get: func(c *ports.FullConfigView) string { return strconv.Itoa(c.Settings.RetentionAuditDays) },
				set: func(c *ports.FullConfigView, s string) error {
					n, err := strconv.Atoi(s)
					if err != nil || n < 1 {
						return errors.New("retention.audit_days must be >= 1")
					}
					c.Settings.RetentionAuditDays = n
					return nil
				},
			},
			{
				key: "telemetry.otel_endpoint", label: "OTel endpoint", kind: setFieldKindString,
				get: func(c *ports.FullConfigView) string { return c.Settings.OTelEndpoint },
				set: func(c *ports.FullConfigView, s string) error { c.Settings.OTelEndpoint = s; return nil },
			},
			{
				key: "remote.ssh", label: "Remote SSH host", kind: setFieldKindString,
				get: func(c *ports.FullConfigView) string { return c.Settings.RemoteSSH },
				set: func(c *ports.FullConfigView, s string) error { c.Settings.RemoteSSH = s; return nil },
			},
		}
	}
}

func setClassCSV(c *ports.FullConfigView, name, raw string) {
	if c.Models.Classes == nil {
		c.Models.Classes = map[string][]string{}
	}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	c.Models.Classes[name] = out
}

func (v *settingsOverlayView) buildCategoryPatch() (*ports.SettingsPatch, *ports.ModelsPatch, string) {
	s := v.cfg.Settings
	m := v.cfg.Models
	switch v.catIdx {
	case setCatAppearance:
		return &ports.SettingsPatch{
			DesktopTheme:            &s.DesktopTheme,
			DesktopAccent:           &s.DesktopAccent,
			DesktopLanguage:         &s.DesktopLanguage,
			DesktopSidebarCollapsed: &s.DesktopSidebarCollapsed,
		}, nil, "tui: update Appearance settings"
	case setCatModels:
		return nil, &ports.ModelsPatch{
			Policy:              &m.Policy,
			Offline:             &m.Offline,
			MaxCostUSDPerThread: &m.MaxCostUSDPerThread,
			BreakerFailures:     &m.BreakerFailures,
			BreakerCooldownS:    &m.BreakerCooldownS,
			Classes:             m.Classes,
		}, "tui: update Models & Routing"
	case setCatAgents:
		hops := s.AutoContinueMaxHops
		if hops <= 0 {
			hops = 3
		}
		return &ports.SettingsPatch{
			DefaultBudgetTokens:          &s.DefaultBudgetTokens,
			MaxConcurrentTurns:           &s.MaxConcurrentTurns,
			CompactThresholdTokens:       &s.CompactThresholdTokens,
			DefaultAgentProfile:          &s.DefaultAgentProfile,
			DefaultSubagentProfile:       &s.DefaultSubagentProfile,
			AutoContinue:                 &s.AutoContinue,
			AutoContinueMaxHops:          &hops,
			HarnessProfile:               &s.HarnessProfile,
			HarnessDoomLoopThreshold:     &s.HarnessDoomLoopThreshold,
			HarnessReadOnlyParallelLimit: &s.HarnessReadOnlyParallelLimit,
			HarnessVerifyCommand:         &s.HarnessVerifyCommand,
		}, nil, "tui: update Agents & Harness settings"
	case setCatIndex:
		return &ports.SettingsPatch{
			IndexEnabled:               &s.IndexEnabled,
			IndexAllowRemoteEmbeddings: &s.IndexAllowRemoteEmbeddings,
			IndexMaxFileBytes:          &s.IndexMaxFileBytes,
			IndexChunkLines:            &s.IndexChunkLines,
			ActiveAIEnabled:            &s.ActiveAIEnabled,
			ActiveAIPerMinute:          &s.ActiveAIPerMinute,
		}, nil, "tui: update Semantic Index & Active AI"
	default:
		return &ports.SettingsPatch{
			MaxMessageBytes:        &s.MaxMessageBytes,
			NotificationsEnabled:   &s.NotificationsEnabled,
			PaneHistory:            &s.PaneHistory,
			AllowEnvSecrets:        &s.AllowEnvSecrets,
			RulesCheck:             &s.RulesCheck,
			RetentionRawOutputDays: &s.RetentionRawOutputDays,
			RetentionAuditDays:     &s.RetentionAuditDays,
			OTelEndpoint:           &s.OTelEndpoint,
			RemoteSSH:              &s.RemoteSSH,
		}, nil, "tui: update Security & Advanced settings"
	}
}

func (m *Model) handleSettingsViewKey(msg tea.KeyPressMsg) tea.Cmd {
	v := m.agent.settingsView
	if v == nil || v.saving {
		return nil
	}
	key := msg.String()
	fields := settingsFieldsForCategory(v.catIdx)
	if v.fieldIdx >= len(fields) {
		v.fieldIdx = 0
	}

	if v.editing {
		switch key {
		case keyEsc:
			v.editing = false
			v.editBuf = ""
			return nil
		case keyEnter:
			if v.fieldIdx < len(fields) {
				if err := fields[v.fieldIdx].set(&v.cfg, strings.TrimSpace(v.editBuf)); err != nil {
					v.err = err
					return nil
				}
				v.err = nil
				v.dirty = true
			}
			v.editing = false
			v.editBuf = ""
			return nil
		case keyBackspace:
			if len(v.editBuf) > 0 {
				r := []rune(v.editBuf)
				v.editBuf = string(r[:len(r)-1])
			}
			return nil
		default:
			if msg.Text != "" {
				v.editBuf += msg.Text
			}
			return nil
		}
	}

	switch key {
	case keyEsc, "q":
		m.agent.settingsView = nil
		return nil
	case keyRight, "l", keyTab:
		v.catIdx = (v.catIdx + 1) % setCatCount
		v.fieldIdx = 0
		v.err = nil
		return nil
	case keyLeft, "h", "shift+tab":
		v.catIdx = (v.catIdx - 1 + setCatCount) % setCatCount
		v.fieldIdx = 0
		v.err = nil
		return nil
	case keyDown, "j":
		if len(fields) > 0 {
			v.fieldIdx = (v.fieldIdx + 1) % len(fields)
		}
		return nil
	case keyUp, "k":
		if len(fields) > 0 {
			v.fieldIdx = (v.fieldIdx - 1 + len(fields)) % len(fields)
		}
		return nil
	case keySpace:
		if v.fieldIdx < len(fields) {
			f := fields[v.fieldIdx]
			switch f.kind {
			case setFieldKindBool:
				cur := f.get(&v.cfg) == "true"
				_ = f.set(&v.cfg, strconv.FormatBool(!cur))
				v.dirty = true
				v.err = nil
			case setFieldKindEnum:
				next := cycleSlice(f.options, f.get(&v.cfg), +1)
				_ = f.set(&v.cfg, next)
				v.dirty = true
				v.err = nil
			}
		}
		return nil
	case "e", keyEnter:
		if v.fieldIdx < len(fields) {
			f := fields[v.fieldIdx]
			if f.kind == setFieldKindBool || f.kind == setFieldKindEnum {
				return m.handleSettingsViewKey(tea.KeyPressMsg{Code: ' ', Text: " "})
			}
			v.editing = true
			v.editBuf = f.get(&v.cfg)
			v.err = nil
		}
		return nil
	case "s":
		sp, mp, note := v.buildCategoryPatch()
		v.saving = true
		v.err = nil
		return m.saveSettingsViewCmd(sp, mp, note)
	case "r":
		v.loading = true
		v.err = nil
		return m.loadSettingsViewCmd()
	case "o":
		return m.openOnboardingView()
	}
	return nil
}

func (m *Model) renderSettingsViewLines(width, height int) []string {
	v := m.agent.settingsView
	if v == nil {
		return nil
	}
	rich := m.richChrome
	paint := func(code, s string) string {
		if !rich {
			return s
		}
		return code + s + sgrReset
	}

	var tabParts []string
	for i, title := range setCategoryTitles {
		if i == v.catIdx {
			tabParts = append(tabParts, paint(sgrBold+fgWhite, "["+title+"]"))
		} else {
			tabParts = append(tabParts, paint(fgMuted, " "+title+" "))
		}
	}
	lines := []string{
		paint(sgrBold+fgWhite, "└ Umbral Settings (/settings) — "+oneLine(v.cfg.ConfigDir)),
		"  " + strings.Join(tabParts, " "),
		"",
	}
	if v.loading {
		lines = append(lines, paint(fgMuted, "  Loading configuration from daemon…"))
	} else if v.saving {
		lines = append(lines, paint(fgMuted, "  Validating & saving configuration…"))
	}
	if v.err != nil {
		lines = append(lines, "  Error: "+oneLine(v.err.Error()))
	}
	if v.notice != "" {
		lines = append(lines, "  "+oneLine(v.notice))
	}

	fields := settingsFieldsForCategory(v.catIdx)
	for i, f := range fields {
		prefix := "   "
		if i == v.fieldIdx {
			prefix = " ▸ "
		}
		badge := "[restart]"
		if f.live {
			badge = "[live]"
		}
		lines = append(lines, fmt.Sprintf("%s%-28s %-24s %s", prefix, f.label, oneLine(f.get(&v.cfg)), badge))
		if i == v.fieldIdx && f.warning != "" {
			lines = append(lines, paint(fgMuted, "     "+f.warning))
		}
	}
	if v.editing && v.fieldIdx < len(fields) {
		lines = append(lines, "", paint(sgrBold+fgWhite, "  Edit "+fields[v.fieldIdx].key+": "+oneLine(v.editBuf)+"_ (Enter confirm · Esc cancel)"))
	}
	if v.dirty {
		lines = append(lines, "", paint(sgrBold+fgWhite, "  * Unsaved changes in this category — press [s] to save"))
	}

	footer := paint(fgMuted, "[←/→/Tab] Category  [↑/↓] Field  [Space/e] Edit  [s] Save  [o] Onboarding  [r] Reload  [Esc] Close")
	room := max(height-2, 1)
	if len(lines) > room {
		lines = lines[:room]
	}
	lines = append(lines, "", footer)
	_ = width
	return fitLines(lines, height)
}
