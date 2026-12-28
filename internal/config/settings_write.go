package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// SettingsPatch carries optional typed overrides for `config.toml` sections (DD-041, REQ-CFG-004).
// Nil pointer fields are left untouched; non-nil fields are patched in-place while preserving
// comments, unknown keys, and `[sandbox]` / `[acp]` blocks.
type SettingsPatch struct {
	// [desktop]
	DesktopTheme            *string `json:"desktop_theme,omitempty"`
	DesktopAccent           *string `json:"desktop_accent,omitempty"`
	DesktopLanguage         *string `json:"desktop_language,omitempty"`
	DesktopSidebarCollapsed *bool   `json:"desktop_sidebar_collapsed,omitempty"`

	// [onboarding]
	OnboardingCompleted   *bool   `json:"onboarding_completed,omitempty"`
	OnboardingVersion     *int    `json:"onboarding_version,omitempty"`
	OnboardingCompletedAt *string `json:"onboarding_completed_at,omitempty"`

	// [agents]
	MaxConcurrentTurns     *int    `json:"max_concurrent_turns,omitempty"`
	DefaultBudgetTokens    *int64  `json:"default_budget_tokens,omitempty"`
	CompactThresholdTokens *int64  `json:"compact_threshold_tokens,omitempty"`
	DefaultAgentProfile    *string `json:"default_profile,omitempty"`
	DefaultSubagentProfile *string `json:"default_subagent_profile,omitempty"`
	AutoContinue           *bool   `json:"auto_continue,omitempty"`
	AutoContinueMaxHops    *int    `json:"auto_continue_max_hops,omitempty"`

	// [harness]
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

	// [index]
	IndexEnabled               *bool `json:"index_enabled,omitempty"`
	IndexAllowRemoteEmbeddings *bool `json:"index_allow_remote_embeddings,omitempty"`
	IndexMaxFileBytes          *int  `json:"index_max_file_bytes,omitempty"`
	IndexMaxChunksPerRoot      *int  `json:"index_max_chunks_per_root,omitempty"`
	IndexChunkLines            *int  `json:"index_chunk_lines,omitempty"`
	IndexChunkOverlapLines     *int  `json:"index_chunk_overlap_lines,omitempty"`

	// [active_ai]
	ActiveAIEnabled   *bool `json:"active_ai_enabled,omitempty"`
	ActiveAIPerMinute *int  `json:"active_ai_per_minute,omitempty"`

	// [api]
	MaxMessageBytes *int `json:"max_message_bytes,omitempty"`

	// [notifications]
	NotificationsEnabled *bool `json:"notifications_enabled,omitempty"`

	// [experimental]
	PaneHistory *bool `json:"pane_history,omitempty"`

	// [secrets]
	AllowEnvSecrets *bool `json:"allow_env_secrets,omitempty"`

	// [update]
	RulesCheck *bool   `json:"rules_check,omitempty"`
	RulesURL   *string `json:"rules_url,omitempty"`

	// [retention]
	RetentionRawOutputDays       *int `json:"retention_raw_output_days,omitempty"`
	RetentionPlainOutputDays     *int `json:"retention_plain_output_days,omitempty"`
	RetentionClosedStructureDays *int `json:"retention_closed_structure_days,omitempty"`
	RetentionAuditDays           *int `json:"retention_audit_days,omitempty"`

	// [waits]
	StallLocalS  *int `json:"stall_local_s,omitempty"`
	StallRemoteS *int `json:"stall_remote_s,omitempty"`

	// [worktrees]
	WorktreeCommitTimeoutS *int `json:"worktree_commit_timeout_s,omitempty"`

	// [otel]
	OTelEndpoint *string `json:"otel_endpoint,omitempty"`

	// [remote]
	RemoteSSH *string `json:"remote_ssh,omitempty"`
	RemoteUmb *string `json:"remote_umb,omitempty"`
}

const (
	secAgents  = "agents"
	keyEnabled = "enabled"
)

type sectionKeyValue struct {
	section string
	key     string
	rawTOML string // empty means remove the key from the section
}

const (
	agentsDefaultBudgetKey    = "default_budget_tokens"
	agentsCompactThresholdKey = "compact_threshold_tokens"
)

// IsLiveSettingKey reports whether a `section.key` takes effect without restarting `umbrald`.
func IsLiveSettingKey(sectionKey string) bool {
	sec, key, ok := strings.Cut(sectionKey, ".")
	if !ok {
		return false
	}
	switch sec {
	case "api":
		return key == "max_message_bytes"
	case secAgents:
		return key == "default_profile" ||
			key == "default_subagent_profile" ||
			key == agentsDefaultBudgetKey ||
			key == agentsCompactThresholdKey ||
			key == "auto_continue" ||
			key == "auto_continue_max_hops"
	case desktopSection, "onboarding":
		return true
	default:
		return false
	}
}

// SaveSettingsPatch patches `config.toml` atomically, preserving comments, unknown keys, and
// `[sandbox]` / `[acp]` blocks, and validating via `LoadSettings` before writing `0o600` (REQ-CFG-004).
func SaveSettingsPatch(path string, patch SettingsPatch) (Settings, []string, error) {
	updates, err := patch.toUpdates()
	if err != nil {
		return Settings{}, nil, fmt.Errorf("%w: %w", ErrSettingsInvalid, err)
	}
	target, err := resolveLink(path)
	if err != nil {
		return Settings{}, nil, err
	}

	var existing string
	mode := desktopFileMode
	raw, err := os.ReadFile(target) // #nosec G304 -- user settings file
	switch {
	case errors.Is(err, fs.ErrNotExist):
		existing = ""
	case err != nil:
		return Settings{}, nil, fmt.Errorf("config: read %s: %w", target, err)
	default:
		existing = string(raw)
		if info, serr := os.Stat(target); serr == nil {
			if m := info.Mode().Perm() & desktopFileMode; m != 0 {
				mode = m
			}
		}
	}

	if len(updates) == 0 {
		cur, lerr := parseSettingsBytes(nil, target, []byte(existing))
		return cur, nil, lerr
	}

	rest, acpText := splitACP(existing)
	if strings.TrimSpace(rest) != "" {
		if _, perr := parseTOMLSubset(rest); perr != nil {
			return Settings{}, nil, fmt.Errorf("%w: %s: %w", ErrSettingsInvalid, target, perr)
		}
	}

	patchedRest := applySectionKeyUpdates(rest, updates)
	finalText := patchedRest
	if strings.TrimSpace(acpText) != "" {
		if finalText != "" && !strings.HasSuffix(finalText, "\n") {
			finalText += "\n"
		}
		if strings.TrimSpace(finalText) != "" {
			finalText += "\n"
		}
		finalText += strings.TrimLeft(acpText, "\r\n")
		if !strings.HasSuffix(finalText, "\n") {
			finalText += "\n"
		}
	}

	validated, err := parseSettingsBytes(nil, target, []byte(finalText))
	if err != nil {
		return Settings{}, nil, err
	}

	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		return Settings{}, nil, fmt.Errorf("config: create %s: %w", filepath.Dir(target), err)
	}
	if err := writeAtomically(target, finalText, mode); err != nil {
		return Settings{}, nil, err
	}

	changed := make([]string, 0, len(updates))
	for _, u := range updates {
		changed = append(changed, u.section+"."+u.key)
	}
	sort.Strings(changed)
	return validated, changed, nil
}

// ParseSettingKeyValue builds a single-key SettingsPatch from CLI `section.key` and value text.
func ParseSettingKeyValue(sectionKey, rawVal string) (SettingsPatch, error) {
	var p SettingsPatch
	k := strings.TrimSpace(sectionKey)
	v := strings.TrimSpace(rawVal)

	parseBool := func() (*bool, error) {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, fmt.Errorf("%s: want true or false, got %q", k, v)
		}
		return &b, nil
	}
	parseInt := func() (*int, error) {
		n, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("%s: want integer, got %q", k, v)
		}
		return &n, nil
	}
	parseInt64 := func() (*int64, error) {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%s: want integer, got %q", k, v)
		}
		return &n, nil
	}

	sec, key, ok := strings.Cut(k, ".")
	if !ok {
		return SettingsPatch{}, fmt.Errorf("setting key %q must have form section.key", k)
	}

	var err error
	switch sec {
	case desktopSection:
		switch key {
		case desktopThemeKey:
			p.DesktopTheme = &v
		case desktopAccentKey:
			p.DesktopAccent = &v
		case desktopLanguageKey:
			p.DesktopLanguage = &v
		case desktopSidebarKey:
			p.DesktopSidebarCollapsed, err = parseBool()
		default:
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
	case "onboarding":
		if key != "completed" {
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
		p.OnboardingCompleted, err = parseBool()
	case secAgents:
		switch key {
		case "max_concurrent_turns":
			p.MaxConcurrentTurns, err = parseInt()
		case agentsDefaultBudgetKey:
			p.DefaultBudgetTokens, err = parseInt64()
		case agentsCompactThresholdKey:
			p.CompactThresholdTokens, err = parseInt64()
		case "default_profile":
			p.DefaultAgentProfile = &v
		case "default_subagent_profile":
			p.DefaultSubagentProfile = &v
		case "auto_continue":
			p.AutoContinue, err = parseBool()
		case "auto_continue_max_hops":
			p.AutoContinueMaxHops, err = parseInt()
		default:
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
	case "harness":
		switch key {
		case "profile":
			p.HarnessProfile = &v
		case "doom_loop_threshold":
			p.HarnessDoomLoopThreshold, err = parseInt()
		case "doom_loop_window":
			p.HarnessDoomLoopWindow, err = parseInt()
		case "tool_repair_consecutive":
			p.HarnessToolRepairConsecutive, err = parseInt()
		case "tool_repair_per_turn":
			p.HarnessToolRepairPerTurn, err = parseInt()
		case "readonly_parallel_limit":
			p.HarnessReadOnlyParallelLimit, err = parseInt()
		case "offload_threshold_bytes":
			p.HarnessOffloadThresholdBytes, err = parseInt()
		case "verify_command":
			p.HarnessVerifyCommand = &v
		case "verify_timeout_s":
			p.HarnessVerifyTimeoutS, err = parseInt()
		case "max_verify_retries":
			p.HarnessMaxVerifyRetries, err = parseInt()
		case "rubric_model":
			p.HarnessRubricModel = &v
		case "rubric_prompt":
			p.HarnessRubricPrompt = &v
		default:
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
	case "index":
		switch key {
		case keyEnabled:
			p.IndexEnabled, err = parseBool()
		case "allow_remote_embeddings":
			p.IndexAllowRemoteEmbeddings, err = parseBool()
		case "max_file_bytes":
			p.IndexMaxFileBytes, err = parseInt()
		case "max_chunks_per_root":
			p.IndexMaxChunksPerRoot, err = parseInt()
		case "chunk_lines":
			p.IndexChunkLines, err = parseInt()
		case "chunk_overlap_lines":
			p.IndexChunkOverlapLines, err = parseInt()
		default:
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
	case "active_ai":
		switch key {
		case keyEnabled:
			p.ActiveAIEnabled, err = parseBool()
		case "per_minute":
			p.ActiveAIPerMinute, err = parseInt()
		default:
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
	case "api":
		if key != "max_message_bytes" {
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
		n, perr := ParseSize(v)
		if perr != nil {
			return SettingsPatch{}, fmt.Errorf("%s: %w", k, perr)
		}
		p.MaxMessageBytes = &n
	case "notifications":
		if key != keyEnabled {
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
		p.NotificationsEnabled, err = parseBool()
	case "experimental":
		if key != "pane_history" {
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
		p.PaneHistory, err = parseBool()
	case "secrets":
		if key != "allow_env" {
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
		p.AllowEnvSecrets, err = parseBool()
	case "update":
		switch key {
		case "rules_check":
			p.RulesCheck, err = parseBool()
		case "rules_url":
			p.RulesURL = &v
		default:
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
	case "retention":
		switch key {
		case "raw_output_days":
			p.RetentionRawOutputDays, err = parseInt()
		case "plain_output_days":
			p.RetentionPlainOutputDays, err = parseInt()
		case "closed_structure_days":
			p.RetentionClosedStructureDays, err = parseInt()
		case "audit_days":
			p.RetentionAuditDays, err = parseInt()
		default:
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
	case "waits":
		switch key {
		case "stall_local_s":
			p.StallLocalS, err = parseInt()
		case "stall_remote_s":
			p.StallRemoteS, err = parseInt()
		default:
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
	case "worktrees":
		if key != "commit_timeout" {
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
		p.WorktreeCommitTimeoutS, err = parseInt()
	case "otel":
		if key != "endpoint" {
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
		p.OTelEndpoint = &v
	case "remote":
		switch key {
		case "ssh":
			p.RemoteSSH = &v
		case "umb":
			p.RemoteUmb = &v
		default:
			return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
		}
	default:
		return SettingsPatch{}, fmt.Errorf("unknown setting key %q", k)
	}
	return p, err
}

func (p SettingsPatch) toUpdates() ([]sectionKeyValue, error) {
	var out []sectionKeyValue
	addStr := func(sec, key string, val *string, omitEmpty bool) error {
		if val == nil {
			return nil
		}
		s := strings.TrimSpace(*val)
		if strings.ContainsAny(s, "\r\n\"") {
			return fmt.Errorf("%s.%s contains unsupported newline or quote characters", sec, key)
		}
		if s == "" && omitEmpty {
			out = append(out, sectionKeyValue{section: sec, key: key, rawTOML: ""})
			return nil
		}
		out = append(out, sectionKeyValue{section: sec, key: key, rawTOML: strconv.Quote(s)})
		return nil
	}
	addBool := func(sec, key string, val *bool) {
		if val == nil {
			return
		}
		out = append(out, sectionKeyValue{section: sec, key: key, rawTOML: strconv.FormatBool(*val)})
	}
	addInt := func(sec, key string, val *int) {
		if val == nil {
			return
		}
		out = append(out, sectionKeyValue{section: sec, key: key, rawTOML: strconv.Itoa(*val)})
	}
	addInt64 := func(sec, key string, val *int64) {
		if val == nil {
			return
		}
		out = append(out, sectionKeyValue{section: sec, key: key, rawTOML: strconv.FormatInt(*val, 10)})
	}

	if err := addStr("desktop", "theme", p.DesktopTheme, false); err != nil {
		return nil, err
	}
	if err := addStr("desktop", "accent", p.DesktopAccent, true); err != nil {
		return nil, err
	}
	if err := addStr("desktop", "language", p.DesktopLanguage, false); err != nil {
		return nil, err
	}
	addBool("desktop", "sidebar_collapsed", p.DesktopSidebarCollapsed)

	addBool("onboarding", "completed", p.OnboardingCompleted)
	addInt("onboarding", "version", p.OnboardingVersion)
	if err := addStr("onboarding", "completed_at", p.OnboardingCompletedAt, true); err != nil {
		return nil, err
	}

	addInt(secAgents, "max_concurrent_turns", p.MaxConcurrentTurns)
	if p.DefaultBudgetTokens != nil && *p.DefaultBudgetTokens == 0 {
		out = append(out, sectionKeyValue{section: secAgents, key: agentsDefaultBudgetKey, rawTOML: ""})
	} else {
		addInt64(secAgents, agentsDefaultBudgetKey, p.DefaultBudgetTokens)
	}
	if p.CompactThresholdTokens != nil && *p.CompactThresholdTokens == 0 {
		out = append(out, sectionKeyValue{section: secAgents, key: agentsCompactThresholdKey, rawTOML: ""})
	} else {
		addInt64(secAgents, agentsCompactThresholdKey, p.CompactThresholdTokens)
	}
	if err := addStr(secAgents, "default_profile", p.DefaultAgentProfile, true); err != nil {
		return nil, err
	}
	if err := addStr(secAgents, "default_subagent_profile", p.DefaultSubagentProfile, true); err != nil {
		return nil, err
	}
	addBool(secAgents, "auto_continue", p.AutoContinue)
	addInt(secAgents, "auto_continue_max_hops", p.AutoContinueMaxHops)

	if err := addStr("harness", "profile", p.HarnessProfile, true); err != nil {
		return nil, err
	}
	addInt("harness", "doom_loop_threshold", p.HarnessDoomLoopThreshold)
	addInt("harness", "doom_loop_window", p.HarnessDoomLoopWindow)
	addInt("harness", "tool_repair_consecutive", p.HarnessToolRepairConsecutive)
	addInt("harness", "tool_repair_per_turn", p.HarnessToolRepairPerTurn)
	addInt("harness", "readonly_parallel_limit", p.HarnessReadOnlyParallelLimit)
	addInt("harness", "offload_threshold_bytes", p.HarnessOffloadThresholdBytes)
	if err := addStr("harness", "verify_command", p.HarnessVerifyCommand, true); err != nil {
		return nil, err
	}
	addInt("harness", "verify_timeout_s", p.HarnessVerifyTimeoutS)
	addInt("harness", "max_verify_retries", p.HarnessMaxVerifyRetries)
	if err := addStr("harness", "rubric_model", p.HarnessRubricModel, true); err != nil {
		return nil, err
	}
	if err := addStr("harness", "rubric_prompt", p.HarnessRubricPrompt, true); err != nil {
		return nil, err
	}

	addBool("index", keyEnabled, p.IndexEnabled)
	addBool("index", "allow_remote_embeddings", p.IndexAllowRemoteEmbeddings)
	addInt("index", "max_file_bytes", p.IndexMaxFileBytes)
	addInt("index", "max_chunks_per_root", p.IndexMaxChunksPerRoot)
	addInt("index", "chunk_lines", p.IndexChunkLines)
	addInt("index", "chunk_overlap_lines", p.IndexChunkOverlapLines)

	addBool("active_ai", keyEnabled, p.ActiveAIEnabled)
	addInt("active_ai", "per_minute", p.ActiveAIPerMinute)

	addInt("api", "max_message_bytes", p.MaxMessageBytes)
	addBool("notifications", keyEnabled, p.NotificationsEnabled)
	addBool("experimental", "pane_history", p.PaneHistory)
	addBool("secrets", "allow_env", p.AllowEnvSecrets)
	addBool("update", "rules_check", p.RulesCheck)
	if err := addStr("update", "rules_url", p.RulesURL, true); err != nil {
		return nil, err
	}

	addInt("retention", "raw_output_days", p.RetentionRawOutputDays)
	addInt("retention", "plain_output_days", p.RetentionPlainOutputDays)
	addInt("retention", "closed_structure_days", p.RetentionClosedStructureDays)
	addInt("retention", "audit_days", p.RetentionAuditDays)

	addInt("waits", "stall_local_s", p.StallLocalS)
	addInt("waits", "stall_remote_s", p.StallRemoteS)
	addInt("worktrees", "commit_timeout", p.WorktreeCommitTimeoutS)

	if err := addStr("otel", "endpoint", p.OTelEndpoint, true); err != nil {
		return nil, err
	}
	if err := addStr("remote", "ssh", p.RemoteSSH, true); err != nil {
		return nil, err
	}
	if err := addStr("remote", "umb", p.RemoteUmb, true); err != nil {
		return nil, err
	}
	return out, nil
}

// applySectionKeyUpdates patches individual `key = value` lines inside their `[section]`
// while keeping all comments, blank lines, and untouched keys intact.
func applySectionKeyUpdates(text string, updates []sectionKeyValue) string {
	eol := "\n"
	if strings.Contains(text, "\r\n") {
		eol = "\r\n"
	}
	cr := strings.TrimSuffix(eol, "\n")

	lines := []string{}
	if text != "" {
		lines = strings.Split(text, "\n")
	}

	for _, u := range updates {
		lines = upsertSectionKey(lines, u.section, u.key, u.rawTOML, cr)
	}

	out := strings.Join(lines, "\n")
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += eol
	}
	return out
}

func upsertSectionKey(lines []string, section, key, rawTOML, cr string) []string {
	secStart, secEnd := -1, len(lines)
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") && !strings.HasPrefix(trimmed, "[[") {
			name := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			if secStart >= 0 {
				secEnd = i
				break
			}
			if name == section {
				secStart = i
			}
		}
	}

	// Section exists: find existing key line or insert at end of section.
	if secStart >= 0 {
		for i := secStart + 1; i < secEnd; i++ {
			trimmed := strings.TrimSpace(lines[i])
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			k, _, ok := strings.Cut(trimmed, "=")
			if ok && strings.TrimSpace(k) == key {
				if rawTOML == "" {
					return append(lines[:i], lines[i+1:]...)
				}
				lines[i] = fmt.Sprintf("%s = %s%s", key, rawTOML, cr)
				return lines
			}
		}
		if rawTOML == "" {
			return lines
		}
		// Insert before any trailing blank lines of the section.
		insertAt := secEnd
		for insertAt > secStart+1 && strings.TrimSpace(lines[insertAt-1]) == "" {
			insertAt--
		}
		newLine := fmt.Sprintf("%s = %s%s", key, rawTOML, cr)
		out := make([]string, 0, len(lines)+1)
		out = append(out, lines[:insertAt]...)
		out = append(out, newLine)
		out = append(out, lines[insertAt:]...)
		return out
	}

	// Section does not exist yet: nothing to delete if rawTOML == "".
	if rawTOML == "" {
		return lines
	}
	// Trim trailing empty strings from split before appending new section.
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > 0 {
		lines = append(lines, cr)
	}
	lines = append(lines, "["+section+"]"+cr, fmt.Sprintf("%s = %s%s", key, rawTOML, cr))
	return lines
}
