package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	harnessdomain "github.com/ecrespo/umbral/internal/harness/domain"
)

// Settings is what `$XDG_CONFIG_HOME/umbral/config.toml` can change about a daemon run
// (Tech Design §5.1, "Configuration").
//
// F0 reads one key. The type exists as a struct rather than a bool so that adding the second
// one is a field and not a signature change through every caller.
type Settings struct {
	// PaneHistory turns on REQ-TERM-010's capture and replay of pane screens. Off unless
	// the file says otherwise, and off is the default the requirement itself states:
	// pane output can contain secrets, so this is a thing a user opts into knowingly.
	PaneHistory bool
	// MaxMessageBytes is the frame limit a connection gets once it has completed the
	// handshake (`[api] max_message_bytes`, API Spec §1 and §8). DefaultMaxMessageBytes
	// unless the file says otherwise. It is the first live key: `limits.set` rewrites it and
	// the daemon applies it to new connections without a restart.
	MaxMessageBytes int
	// AllowEnvSecrets is `[secrets] allow_env`: whether `env:<VAR>` may stand in for a
	// keyring the machine does not have (REQ-SEC-012). Off by default, since the environment
	// is the weaker store — every child process inherits it.
	AllowEnvSecrets bool
	// OTelEndpoint is `[otel] endpoint`: the base URL of an OTLP/HTTP collector on this
	// machine that traces and metrics are exported to (REQ-OBS-003). Empty, the default,
	// exports nothing: there is no telemetry the user has not asked for (Art. 4).
	OTelEndpoint string
	// Retention is `[retention]`: Data Model §4's configurable windows, which the daily
	// maintenance job applies (T-F1-22).
	Retention Retention
	// NotificationsEnabled is `[notifications] enabled`: on unless the file says false, in
	// which case every notification answers `disabled` (REQ-NTF-001). Read at start.
	NotificationsEnabled bool
	// RulesCheck is `[update] rules_check`: whether the daemon fetches signed rule bundles
	// (REQ-SEC-011, DD-016). Off by default, and off means no request leaves the machine.
	RulesCheck bool
	// RulesURL is `[update] rules_url`, where bundles come from; the signature is the same
	// URL plus `.sig`. DefaultRulesURL unless the file says otherwise.
	RulesURL string
	// Stall is `[waits]`: how long a running turn may go without activity before it is
	// marked stalled (REQ-AUT-008). Read at start.
	Stall Stall
	// WorktreeCommitTimeoutS is `[worktrees] commit_timeout`: how long a worktree merge's
	// commit — hooks and signing included — may run before it is killed and refused as
	// `commit_failed` (REQ-WT-004). Read at start.
	WorktreeCommitTimeoutS int
	// MaxConcurrentTurns is `[agents] max_concurrent_turns`: how many agent turns, of all
	// threads, run at once; one over it is held, queued, until a turn ends (REQ-ORC-002).
	// Read at start.
	MaxConcurrentTurns int
	// DefaultBudgetTokens is `[agents] default_budget_tokens`: per-thread token budget when
	// thread.create omits budget_tokens (REQ-AGT-008). Zero keeps the runtime default (400,000).
	DefaultBudgetTokens int64
	// CompactThresholdTokens is `[agents] compact_threshold_tokens`: optional soft compaction
	// window in tokens (REQ-CTX-004). Zero uses the runtime's budget-aware automatic default.
	CompactThresholdTokens int64
	// DefaultAgentProfile is `[agents] default_profile`: optional declarative agent profile
	// applied to new native threads that omit `agent_profile` (DD-045, REQ-AGP-007).
	DefaultAgentProfile string
	// DefaultSubagentProfile is `[agents] default_subagent_profile`: optional declarative
	// profile applied when `delegate_subagent` omits `agent` (DD-045, REQ-AGP-007).
	DefaultSubagentProfile string
	// AutoContinue enables autonomous context continuation (Auto-Fork) when a top-level
	// native thread hits StopBudget or StopMaxSteps with pending work (DD-046, REQ-HRN-009).
	AutoContinue bool
	// AutoContinueMaxHops bounds how many consecutive auto-forks a task chain may perform
	// (`1..10`, default 6; DD-046, REQ-HRN-009).
	AutoContinueMaxHops int
	// ACP is `[acp]` and `[[acp.agents]]`: the third-party agents Umbral hosts and their
	// limits (REQ-ACP-001, REQ-ACP-005, REQ-ACP-006). Read at start.
	ACP ACP
	// ActiveAI is `[active_ai]`: one-line suggestions on failed blocks from a local model
	// (REQ-AAI-001). Off by default. Read at start.
	ActiveAI ActiveAI
	// Remote is `[remote]`: how remote daemons are reached over ssh (REQ-RMT-001). Read at
	// start.
	Remote Remote
	// Sandbox is `[sandbox]`: the opt-out and the extra write list of the sandbox around
	// hosted agents (REQ-SBX-003, REQ-SBX-004). Read at start.
	Sandbox Sandbox
	// Harness is `[harness]`: Loop 1 & Loop 2 middleware profile (REQ-HRN-001…005).
	Harness harnessdomain.Profile
	// Desktop is `[desktop]`: desktop theme, custom accent, language, and sidebar state
	// (REQ-DSK-006, REQ-DSK-007, REQ-DSK-008).
	Desktop DesktopPrefs
	// Index is `[index]`: local-first hybrid semantic code index settings (DD-040, REQ-IDX-001..005).
	Index SemanticIndex
	// Onboarding is `[onboarding]`: shared first-run wizard state across Desktop and Code (DD-041).
	Onboarding OnboardingPrefs
}

// OnboardingPrefs holds `[onboarding]` completion metadata shared across thin clients (DD-041).
type OnboardingPrefs struct {
	Completed   bool
	Version     int
	CompletedAt string
}

// SemanticIndex configures `[index]` in config.toml (DD-040, Q-F2-07).
type SemanticIndex struct {
	Enabled               bool // `enabled`, default true
	AllowRemoteEmbeddings bool // `allow_remote_embeddings`, default false (LocalOnly, Art. 4)
	MaxFileBytes          int  // `max_file_bytes`, default 1 MiB
	MaxChunksPerRoot      int  // `max_chunks_per_root`, default 50000
	ChunkLines            int  // `chunk_lines`, default 80
	ChunkOverlapLines     int  // `chunk_overlap_lines`, default 12
}

// Bounds and defaults for `[index]`.
const (
	DefaultIndexMaxFileBytes      = 1 << 20 // 1 MiB
	MinIndexMaxFileBytes          = 4096
	MaxIndexMaxFileBytes          = 10 << 20 // 10 MiB
	DefaultIndexMaxChunksPerRoot  = 50_000
	MinIndexMaxChunksPerRoot      = 100
	MaxIndexMaxChunksPerRoot      = 500_000
	DefaultIndexChunkLines        = 80
	MinIndexChunkLines            = 20
	MaxIndexChunkLines            = 400
	DefaultIndexChunkOverlapLines = 12
	MinIndexChunkOverlapLines     = 0
	MaxIndexChunkOverlapLines     = 100
)

// DefaultSemanticIndex returns DD-040's local-first defaults.
func DefaultSemanticIndex() SemanticIndex {
	return SemanticIndex{
		Enabled:               true,
		AllowRemoteEmbeddings: false,
		MaxFileBytes:          DefaultIndexMaxFileBytes,
		MaxChunksPerRoot:      DefaultIndexMaxChunksPerRoot,
		ChunkLines:            DefaultIndexChunkLines,
		ChunkOverlapLines:     DefaultIndexChunkOverlapLines,
	}
}

// Remote is `[remote]` (delta `2026-10-remote-hosts`).
type Remote struct {
	// SSH is `ssh`: the ssh binary, "ssh" on PATH by default.
	SSH string
	// Umb is `umb`: the command the remote side runs to answer its endpoint, "umb" by default.
	// ssh hands it to the remote user's shell.
	Umb string
}

// ActiveAI is `[active_ai]` (delta `2026-10-active-ai`).
type ActiveAI struct {
	Enabled bool // `enabled`
	// PerMinute is `per_minute`: suggestions asked in any sliding 60 s.
	PerMinute int
}

// DefaultActiveAIPerMinute is REQ-AAI-001's default.
const DefaultActiveAIPerMinute = 4

// The bounds of `[active_ai] per_minute`.
const (
	MinActiveAIPerMinute = 1
	MaxActiveAIPerMinute = 60
)

// DefaultMaxConcurrentTurns is REQ-ORC-002's default.
const DefaultMaxConcurrentTurns = 3

// The bounds of `[agents] max_concurrent_turns`.
const (
	MinConcurrentTurns = 1
	MaxConcurrentTurns = 64
)

// The bounds of `[agents] default_budget_tokens`.
const (
	MinDefaultBudgetTokens int64 = 1000
	MaxDefaultBudgetTokens int64 = 100_000_000
)

// The bounds of `[agents] compact_threshold_tokens`.
const (
	MinCompactThresholdTokens int64 = 8_000
	MaxCompactThresholdTokens int64 = 10_000_000
)

// The defaults and bounds of `[agents]` orchestration and auto-continue (DD-045, DD-046, REQ-HRN-009).
const (
	DefaultPrimaryAgentProfile  = "orchestrator"
	DefaultSubagentAgentProfile = "coder"
	DefaultAutoContinue         = true
	DefaultAutoContinueMaxHops  = 6
	MinAutoContinueMaxHops      = 1
	MaxAutoContinueMaxHops      = 10
)

// DefaultWorktreeCommitTimeoutS is REQ-WT-004's default, in seconds.
const DefaultWorktreeCommitTimeoutS = 60

// The bounds of `[worktrees] commit_timeout`, in seconds.
const (
	MinWorktreeCommitTimeoutS = 5
	MaxWorktreeCommitTimeoutS = 3600
)

// Stall is the stall windows, in seconds (delta `2026-10-wait-monitoring`, decision 8).
type Stall struct {
	LocalS  int // `stall_local_s`: a turn whose model has a local candidate
	RemoteS int // `stall_remote_s`: every other turn
}

// DefaultStall is Tech Design §4's defaults.
func DefaultStall() Stall { return Stall{LocalS: 120, RemoteS: 30} }

// The bounds of a stall window, in seconds.
const (
	MinStallSeconds = 5
	MaxStallSeconds = 3600
)

// DefaultRulesURL is Tech Design §4's default: the project's latest release asset.
const DefaultRulesURL = "https://github.com/ecrespo/umbral/releases/latest/download/rules.json"

// Retention is Data Model §4's configurable retention windows, in days.
type Retention struct {
	RawOutputDays       int // `raw_output_days`: a closed block's raw chunks
	PlainOutputDays     int // `plain_output_days`: a closed block's transcript
	ClosedStructureDays int // `closed_structure_days`: closed workspaces, tabs and panes
	AuditDays           int // `audit_days`: egress_log and usage
}

// DefaultRetention is Data Model §4's defaults.
func DefaultRetention() Retention {
	return Retention{RawOutputDays: 30, PlainOutputDays: 180, ClosedStructureDays: 30, AuditDays: 365}
}

// The bounds of a retention window, in days: at least one, at most ten years.
const (
	MinRetentionDays = 1
	MaxRetentionDays = 3650
)

// SettingsFileName is the file's name inside the configuration directory.
const SettingsFileName = "config.toml"

// Dir is where Umbral keeps files a user edits, as opposed to the runtime directory, which
// holds files only the daemon writes.
func Dir() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "umbral"), nil
	}
	if runtime.GOOS == osWindows {
		return windowsDir("APPDATA", "")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("config: locate the home directory: %w", err)
	}
	if runtime.GOOS == osDarwin {
		return filepath.Join(home, "Library", "Application Support", "Umbral"), nil
	}
	return filepath.Join(home, ".config", "umbral"), nil
}

// SettingsPath is the settings file's full path.
func SettingsPath() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, SettingsFileName), nil
}

// LoadSettings reads the settings file.
//
// **An absent file is the default configuration and not an error.** Umbral runs with no
// configuration at all; a local-first tool owes a new user a working daemon before it owes
// them a settings file.
//
// **A malformed file stops the daemon.** Falling back to defaults after a user has asked for
// something is how `pane_history = true` silently becomes false, and someone believes their
// screens are being captured when they are not. That is the same reasoning REQ-SEC-010
// applies to rule files — "SHALL NOT fall back to an empty rule set" — pointed the other way:
// once a user has stated an intention, guessing is worse than stopping.
//
// An unknown key is a warning, so a file written for a later version still starts this one.
func LoadSettings(logger *slog.Logger, path string) (Settings, error) {
	raw, err := ReadConfigFile(path, DefaultMaxConfigBytes)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultSettings(), nil
	}
	if err != nil {
		return DefaultSettings(), fmt.Errorf("config: read %s: %w", path, err)
	}
	return parseSettingsBytes(logger, path, raw)
}

// DefaultSettings returns Umbral's baseline daemon configuration when `config.toml` is absent.
// Note: DefaultAgentProfile stays empty at the raw daemon layer so headless clients (`umb ai`)
// and zero-config setups without `[classes] plan` work directly; interactive onboarding sets
// `default_profile = "orchestrator"` for Umbral Code and Umbral Desktop.
func DefaultSettings() Settings {
	return Settings{
		MaxMessageBytes: DefaultMaxMessageBytes, Retention: DefaultRetention(), NotificationsEnabled: true,
		RulesURL: DefaultRulesURL, Stall: DefaultStall(), WorktreeCommitTimeoutS: DefaultWorktreeCommitTimeoutS,
		MaxConcurrentTurns:     DefaultMaxConcurrentTurns,
		DefaultSubagentProfile: DefaultSubagentAgentProfile,
		AutoContinue:           DefaultAutoContinue,
		AutoContinueMaxHops:    DefaultAutoContinueMaxHops,
		ACP:                    DefaultACP(),
		ActiveAI:               ActiveAI{PerMinute: DefaultActiveAIPerMinute},
		Harness:                harnessdomain.DefaultProfile(),
		Desktop:                DefaultDesktopPrefs(),
		Index:                  DefaultSemanticIndex(),
	}
}

func parseSettingsBytes(logger *slog.Logger, path string, raw []byte) (Settings, error) {
	settings := DefaultSettings()

	rest, acpText := splitACP(string(raw))
	var err error
	if settings.ACP, settings.Sandbox, err = parseACP(acpText); err != nil {
		return Settings{}, fmt.Errorf("%w: %s: %w", ErrSettingsInvalid, path, err)
	}
	values, err := parseTOMLSubset(rest)
	if err != nil {
		return settings, fmt.Errorf("%w: %s: %w", ErrSettingsInvalid, path, err)
	}

	for key, value := range values {
		switch key {
		case "experimental.pane_history":
			on, err := strconv.ParseBool(value)
			if err != nil {
				return Settings{}, fmt.Errorf(
					"%w: %s: experimental.pane_history is %q, want true or false",
					ErrSettingsInvalid, path, value)
			}
			settings.PaneHistory = on
		case "secrets.allow_env":
			on, err := strconv.ParseBool(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: secrets.allow_env is %q, want true or false",
					ErrSettingsInvalid, path, value)
			}
			settings.AllowEnvSecrets = on
		case "notifications.enabled":
			on, err := strconv.ParseBool(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: notifications.enabled is %q, want true or false",
					ErrSettingsInvalid, path, value)
			}
			settings.NotificationsEnabled = on
		case "update.rules_check":
			on, err := strconv.ParseBool(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: update.rules_check is %q, want true or false",
					ErrSettingsInvalid, path, value)
			}
			settings.RulesCheck = on
		case "update.rules_url":
			u, err := parseRulesURL(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: update.rules_url: %w", ErrSettingsInvalid, path, err)
			}
			settings.RulesURL = u
		case "otel.endpoint":
			endpoint, err := parseOTelEndpoint(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: otel.endpoint: %w", ErrSettingsInvalid, path, err)
			}
			settings.OTelEndpoint = endpoint
		case "retention.raw_output_days", "retention.plain_output_days",
			"retention.closed_structure_days", "retention.audit_days":
			days, err := strconv.Atoi(value)
			if err != nil || days < MinRetentionDays || days > MaxRetentionDays {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want whole days from %d to %d",
					ErrSettingsInvalid, path, key, value, MinRetentionDays, MaxRetentionDays)
			}
			switch key {
			case "retention.raw_output_days":
				settings.Retention.RawOutputDays = days
			case "retention.plain_output_days":
				settings.Retention.PlainOutputDays = days
			case "retention.closed_structure_days":
				settings.Retention.ClosedStructureDays = days
			default:
				settings.Retention.AuditDays = days
			}
		case "waits.stall_local_s", "waits.stall_remote_s":
			secs, err := strconv.Atoi(value)
			if err != nil || secs < MinStallSeconds || secs > MaxStallSeconds {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want whole seconds from %d to %d",
					ErrSettingsInvalid, path, key, value, MinStallSeconds, MaxStallSeconds)
			}
			if key == "waits.stall_local_s" {
				settings.Stall.LocalS = secs
			} else {
				settings.Stall.RemoteS = secs
			}
		case "worktrees.commit_timeout":
			secs, err := strconv.Atoi(value)
			if err != nil || secs < MinWorktreeCommitTimeoutS || secs > MaxWorktreeCommitTimeoutS {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want whole seconds from %d to %d",
					ErrSettingsInvalid, path, key, value, MinWorktreeCommitTimeoutS, MaxWorktreeCommitTimeoutS)
			}
			settings.WorktreeCommitTimeoutS = secs
		case "agents.max_concurrent_turns":
			n, err := strconv.Atoi(value)
			if err != nil || n < MinConcurrentTurns || n > MaxConcurrentTurns {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want a whole number from %d to %d",
					ErrSettingsInvalid, path, key, value, MinConcurrentTurns, MaxConcurrentTurns)
			}
			settings.MaxConcurrentTurns = n
		case "agents.default_budget_tokens":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil || n < MinDefaultBudgetTokens || n > MaxDefaultBudgetTokens {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want a whole number from %d to %d",
					ErrSettingsInvalid, path, key, value, MinDefaultBudgetTokens, MaxDefaultBudgetTokens)
			}
			settings.DefaultBudgetTokens = n
		case "agents.compact_threshold_tokens":
			n, err := strconv.ParseInt(value, 10, 64)
			if err != nil || n < MinCompactThresholdTokens || n > MaxCompactThresholdTokens {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want a whole number from %d to %d",
					ErrSettingsInvalid, path, key, value, MinCompactThresholdTokens, MaxCompactThresholdTokens)
			}
			settings.CompactThresholdTokens = n
		case "agents.default_profile":
			if !validProfileName(value) {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want lowercase alphanumeric/hyphens",
					ErrSettingsInvalid, path, key, value)
			}
			settings.DefaultAgentProfile = value
		case "agents.default_subagent_profile":
			if !validProfileName(value) {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want lowercase alphanumeric/hyphens",
					ErrSettingsInvalid, path, key, value)
			}
			settings.DefaultSubagentProfile = value
		case "agents.auto_continue":
			on, err := strconv.ParseBool(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want true or false",
					ErrSettingsInvalid, path, key, value)
			}
			settings.AutoContinue = on
		case "agents.auto_continue_max_hops":
			n, err := strconv.Atoi(value)
			if err != nil || n < MinAutoContinueMaxHops || n > MaxAutoContinueMaxHops {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want a whole number from %d to %d",
					ErrSettingsInvalid, path, key, value, MinAutoContinueMaxHops, MaxAutoContinueMaxHops)
			}
			settings.AutoContinueMaxHops = n
		case "active_ai.enabled":
			on, err := strconv.ParseBool(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: active_ai.enabled is %q, want true or false",
					ErrSettingsInvalid, path, value)
			}
			settings.ActiveAI.Enabled = on
		case "index.enabled":
			on, err := strconv.ParseBool(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: index.enabled is %q, want true or false",
					ErrSettingsInvalid, path, value)
			}
			settings.Index.Enabled = on
		case "index.allow_remote_embeddings":
			on, err := strconv.ParseBool(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: index.allow_remote_embeddings is %q, want true or false",
					ErrSettingsInvalid, path, value)
			}
			settings.Index.AllowRemoteEmbeddings = on
		case "index.max_file_bytes":
			n, err := strconv.Atoi(value)
			if err != nil || n < MinIndexMaxFileBytes || n > MaxIndexMaxFileBytes {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want bytes from %d to %d",
					ErrSettingsInvalid, path, key, value, MinIndexMaxFileBytes, MaxIndexMaxFileBytes)
			}
			settings.Index.MaxFileBytes = n
		case "index.max_chunks_per_root":
			n, err := strconv.Atoi(value)
			if err != nil || n < MinIndexMaxChunksPerRoot || n > MaxIndexMaxChunksPerRoot {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want a whole number from %d to %d",
					ErrSettingsInvalid, path, key, value, MinIndexMaxChunksPerRoot, MaxIndexMaxChunksPerRoot)
			}
			settings.Index.MaxChunksPerRoot = n
		case "index.chunk_lines":
			n, err := strconv.Atoi(value)
			if err != nil || n < MinIndexChunkLines || n > MaxIndexChunkLines {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want lines from %d to %d",
					ErrSettingsInvalid, path, key, value, MinIndexChunkLines, MaxIndexChunkLines)
			}
			settings.Index.ChunkLines = n
		case "index.chunk_overlap_lines":
			n, err := strconv.Atoi(value)
			if err != nil || n < MinIndexChunkOverlapLines || n > MaxIndexChunkOverlapLines {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want lines from %d to %d",
					ErrSettingsInvalid, path, key, value, MinIndexChunkOverlapLines, MaxIndexChunkOverlapLines)
			}
			settings.Index.ChunkOverlapLines = n
		case "remote.ssh", "remote.umb":
			if value == "" || strings.ContainsAny(value, "\n\r\x00") || strings.HasPrefix(value, "-") {
				return Settings{}, fmt.Errorf("%w: %s: %s must be a command, not empty or an option",
					ErrSettingsInvalid, path, key)
			}
			if key == "remote.ssh" {
				settings.Remote.SSH = value
			} else {
				settings.Remote.Umb = value
			}
		case "active_ai.per_minute":
			n, err := strconv.Atoi(value)
			if err != nil || n < MinActiveAIPerMinute || n > MaxActiveAIPerMinute {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want a whole number from %d to %d",
					ErrSettingsInvalid, path, key, value, MinActiveAIPerMinute, MaxActiveAIPerMinute)
			}
			settings.ActiveAI.PerMinute = n
		case apiSection + "." + maxMessageKey:
			n, err := parseMaxMessageBytes(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: %s.%s: %w",
					ErrSettingsInvalid, path, apiSection, maxMessageKey, err)
			}
			settings.MaxMessageBytes = n
		case "harness.profile":
			settings.Harness.Name = value
		case "harness.doom_loop_threshold", "harness.doom_loop_window",
			"harness.tool_repair_consecutive", "harness.tool_repair_per_turn",
			"harness.readonly_parallel_limit", "harness.offload_threshold_bytes",
			"harness.verify_timeout_s", "harness.max_verify_retries":
			n, err := strconv.Atoi(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want an integer", ErrSettingsInvalid, path, key, value)
			}
			switch key {
			case "harness.doom_loop_threshold":
				settings.Harness.DoomLoopThreshold = n
			case "harness.doom_loop_window":
				settings.Harness.DoomLoopWindow = n
			case "harness.tool_repair_consecutive":
				settings.Harness.ToolRepairConsecutive = n
			case "harness.tool_repair_per_turn":
				settings.Harness.ToolRepairPerTurn = n
			case "harness.readonly_parallel_limit":
				settings.Harness.ReadOnlyParallelLimit = n
			case "harness.offload_threshold_bytes":
				settings.Harness.OffloadThresholdBytes = n
			case "harness.verify_timeout_s":
				settings.Harness.VerifyTimeoutS = n
			case "harness.max_verify_retries":
				settings.Harness.MaxVerifyRetries = n
			}
		case "harness.verify_command":
			if strings.TrimSpace(value) != "" {
				settings.Harness.VerifyCommands = append(settings.Harness.VerifyCommands, value)
			}
		case "harness.rubric_model":
			settings.Harness.RubricModel = value
		case "harness.rubric_prompt":
			settings.Harness.RubricPrompt = value
		case desktopSection + "." + desktopThemeKey:
			if !ValidThemeName(value) {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want one of %s",
					ErrSettingsInvalid, path, key, value, strings.Join(desktopThemePresets, ", "))
			}
			settings.Desktop.Theme = value
		case desktopSection + "." + desktopAccentKey:
			accent, err := NormalizeHexAccent(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: %s: %w", ErrSettingsInvalid, path, key, err)
			}
			settings.Desktop.Accent = accent
		case desktopSection + "." + desktopLanguageKey:
			lang, err := NormalizeLanguage(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: %s: %w", ErrSettingsInvalid, path, key, err)
			}
			settings.Desktop.Language = lang
		case desktopSection + "." + desktopSidebarKey:
			on, err := strconv.ParseBool(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: %s is %q, want true or false",
					ErrSettingsInvalid, path, key, value)
			}
			settings.Desktop.SidebarCollapsed = on
		case "onboarding.completed":
			on, err := strconv.ParseBool(value)
			if err != nil {
				return Settings{}, fmt.Errorf("%w: %s: onboarding.completed is %q, want true or false",
					ErrSettingsInvalid, path, value)
			}
			settings.Onboarding.Completed = on
		case "onboarding.version":
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 || n > 1000 {
				return Settings{}, fmt.Errorf("%w: %s: onboarding.version is %q, want 0..1000",
					ErrSettingsInvalid, path, value)
			}
			settings.Onboarding.Version = n
		case "onboarding.completed_at":
			settings.Onboarding.CompletedAt = value
		default:
			if logger != nil {
				logger.Warn("unknown setting ignored",
					slog.String("key", key), slog.String("file", path))
			}
		}
	}
	if err := settings.Harness.Validate(); err != nil {
		return Settings{}, fmt.Errorf("%w: %s: %w", ErrSettingsInvalid, path, err)
	}
	return settings, nil
}

// parseRulesURL checks `[update] rules_url`: an https URL with a host and no credentials. The
// signature makes a bundle trustworthy, not the transport; https keeps what is fetched from
// being read on the way. The error never repeats the value, which may hold a credential.
func parseRulesURL(value string) (string, error) {
	u, err := url.Parse(value)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return "", errors.New("want an https:// URL such as " + DefaultRulesURL)
	}
	if u.User != nil {
		return "", errors.New("want a URL with no credentials in it")
	}
	return u.String(), nil
}

// parseOTelEndpoint checks `[otel] endpoint`: an http or https base URL — no path, query,
// fragment or credentials — whose host is `localhost` or a loopback address. A collector
// elsewhere would make the telemetry an egress Art. 4 requires to be recorded and redacted;
// F1 exports to a local collector only, which forwards wherever the user configures it to.
// The error never repeats the value, which may hold a credential.
func parseOTelEndpoint(value string) (string, error) {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("want an http:// or https:// URL such as http://127.0.0.1:4318")
	}
	if u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return "", errors.New("want the collector's base URL, with no path, query or credentials")
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return "", errors.New("the collector must be on this machine: localhost or a loopback address")
	}
	return strings.TrimSuffix(u.String(), "/"), nil
}

// parseTOMLSubset reads the part of TOML this file uses: comments, `[section]` headers and
// `key = value` lines, returning `section.key` → the value's literal text.
//
// Not a TOML library, and deliberately not: F0 reads one boolean, and a dependency for that
// would be carried by everything that links the daemon. What it must not do is accept a file
// it has not understood — a parser that skips what it cannot read is the silent-fallback this
// function exists to avoid — so anything outside the subset is an error naming its line.
func parseTOMLSubset(text string) (map[string]string, error) {
	values := map[string]string{}
	section := ""

	for n, line := range strings.Split(text, "\n") {
		lineNo := n + 1
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		if strings.HasPrefix(trimmed, "[") {
			if !strings.HasSuffix(trimmed, "]") {
				return nil, fmt.Errorf("line %d: %q is not a [section] header", lineNo, trimmed)
			}
			section = strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			if section == "" {
				return nil, fmt.Errorf("line %d: an empty section name", lineNo)
			}
			continue
		}

		key, value, found := strings.Cut(trimmed, "=")
		if !found {
			return nil, fmt.Errorf("line %d: %q is neither a section nor a key = value", lineNo, trimmed)
		}
		key = strings.TrimSpace(key)
		if key == "" {
			return nil, fmt.Errorf("line %d: a value with no key", lineNo)
		}

		// A quoted value ends at its closing quote, and only a comment may follow it; an
		// unquoted one ends at an inline comment. `[api] max_message_bytes = "8MiB"  # why`
		// is why the difference matters: reading past the quote made the comment part of
		// the size. Escapes inside quotes are not part of the subset.
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, `"`) {
			end := strings.Index(value[1:], `"`)
			if end < 0 {
				return nil, fmt.Errorf("line %d: %q has an unterminated string", lineNo, key)
			}
			if rest := strings.TrimSpace(value[end+2:]); rest != "" && !strings.HasPrefix(rest, "#") {
				return nil, fmt.Errorf("line %d: %q has text after its value", lineNo, key)
			}
			value = value[1 : end+1]
		} else if i := strings.Index(value, "#"); i >= 0 {
			value = strings.TrimSpace(value[:i])
		}
		// Inline tables and arrays are outside the subset. Read as a plain value, an
		// `api = { max_message_bytes = … }` became an unknown key `api` and the daemon
		// started with the default, which is the silent fallback this parser refuses.
		if strings.HasPrefix(value, "{") || strings.HasPrefix(value, "[") {
			return nil, fmt.Errorf("line %d: %q is an inline table or array, which this file "+
				"does not support; write it as a [section] with one key per line", lineNo, key)
		}
		if value == "" {
			return nil, fmt.Errorf("line %d: %q has no value", lineNo, key)
		}

		if section != "" {
			key = section + "." + key
		}
		values[key] = value
	}
	return values, nil
}

func validProfileName(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			continue
		}
		if r == '-' && i > 0 {
			continue
		}
		return false
	}
	return true
}
