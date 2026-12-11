// Package domain defines the pure domain types, matchers, canonical SHA-256 trust digest,
// and policy-subordination invariants for Umbral's declarative lifecycle hooks engine
// (DD-039, REQ-HOK-001..006). It imports only the standard library and other modules' domain
// layers (Art. 3).
package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strings"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// Sentinel errors mapped to JSON-RPC domain error codes by internal/api.
var (
	ErrValidation = errors.New("hooks: validation error")
	ErrNotFound   = errors.New("hooks: hook not found")
	ErrConflict   = errors.New("hooks: conflict")
	ErrUntrusted  = errors.New("hooks: project hook is held until its SHA-256 digest is trusted")
)

// Event names one of the 13 supported declarative lifecycle hook points (REQ-HOK-001).
type Event string

// Supported lifecycle hook events.
const (
	EventSessionStart       Event = "SessionStart"
	EventUserPromptSubmit   Event = "UserPromptSubmit"
	EventBeforeTurn         Event = "BeforeTurn"
	EventPreToolUse         Event = "PreToolUse"
	EventPostToolUse        Event = "PostToolUse"
	EventPostToolUseFailure Event = "PostToolUseFailure"
	EventPreCompact         Event = "PreCompact"
	EventSubagentStart      Event = "SubagentStart"
	EventSubagentStop       Event = "SubagentStop"
	EventWorktreeCreate     Event = "WorktreeCreate"
	EventWorktreeRemove     Event = "WorktreeRemove"
	EventStop               Event = "Stop"
	EventNotification       Event = "Notification"
)

// AllEvents lists all 13 lifecycle events in canonical order.
var AllEvents = []Event{
	EventSessionStart,
	EventUserPromptSubmit,
	EventBeforeTurn,
	EventPreToolUse,
	EventPostToolUse,
	EventPostToolUseFailure,
	EventPreCompact,
	EventSubagentStart,
	EventSubagentStop,
	EventWorktreeCreate,
	EventWorktreeRemove,
	EventStop,
	EventNotification,
}

var validEvents = map[Event]bool{
	EventSessionStart:       true,
	EventUserPromptSubmit:   true,
	EventBeforeTurn:         true,
	EventPreToolUse:         true,
	EventPostToolUse:        true,
	EventPostToolUseFailure: true,
	EventPreCompact:         true,
	EventSubagentStart:      true,
	EventSubagentStop:       true,
	EventWorktreeCreate:     true,
	EventWorktreeRemove:     true,
	EventStop:               true,
	EventNotification:       true,
}

// ValidEvent reports whether ev is one of the 13 supported lifecycle events.
func ValidEvent(ev Event) bool { return validEvents[ev] }

// Scope identifies where a hook is defined.
type Scope string

// Supported hook scopes.
const (
	ScopeUser    Scope = "user"
	ScopeProject Scope = "project"
	ScopeAgent   Scope = "agent"
)

// HandlerType identifies how a hook executes (REQ-HOK-003).
type HandlerType string

// Supported hook handler types.
const (
	HandlerCommand HandlerType = "command"
	HandlerPrompt  HandlerType = "prompt"
	HandlerWasm    HandlerType = "wasm"
)

// FailMode controls behavior on non-zero (non-2) exit codes, timeouts, or runner errors (REQ-HOK-006).
type FailMode string

// Supported hook failure modes.
const (
	FailClosed FailMode = "closed"
	FailOpen   FailMode = "open"
)

// TrustState reports the SHA-256 trust pinning state of a hook (REQ-HOK-004).
type TrustState string

// Supported hook trust states.
const (
	TrustTrusted     TrustState = "trusted"
	TrustHeld        TrustState = "held"
	TrustStaleDigest TrustState = "stale_digest"
)

// Decision is the normalized outcome returned by a hook (REQ-HOK-002).
type Decision string

// Supported hook decisions.
const (
	DecisionAllow Decision = "allow"
	DecisionDeny  Decision = "deny"
	DecisionBlock Decision = "block"
	DecisionAsk   Decision = "ask"
)

// Hook change event actions published on `hook.changed`.
const (
	ActionCreated  = "created"
	ActionUpdated  = "updated"
	ActionEnabled  = "enabled"
	ActionDisabled = "disabled"
	ActionDeleted  = "deleted"
	ActionTrusted  = "trusted"
	ActionHeld     = "held"
	ActionImported = "imported"
)

// Hook bounds (REQ-HOK-006).
const (
	SchemaVersion    = 1
	DefaultTimeoutMs = 10000
	MinTimeoutMs     = 100
	MaxTimeoutMs     = 120000
	MaxOutputBytes   = 64 << 10 // 64 KiB
	MaxNameLen       = 64
)

var validNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// DefaultFailMode returns the default fail_mode for ev (REQ-HOK-006):
// closed for PreToolUse and UserPromptSubmit security gates, open for PostToolUse/Notification/etc.
func DefaultFailMode(ev Event) FailMode {
	switch ev {
	case EventPreToolUse, EventUserPromptSubmit:
		return FailClosed
	default:
		return FailOpen
	}
}

// Hook is one declarative lifecycle hook definition (DD-039, REQ-HOK-001..006).
type Hook struct {
	ID             string      `json:"id"`
	Name           string      `json:"name"`
	Scope          Scope       `json:"scope"`
	RepoRoot       string      `json:"repo_root,omitempty"`
	AgentName      string      `json:"agent_name,omitempty"`
	FilePath       string      `json:"file_path,omitempty"`
	Event          Event       `json:"event"`
	Matcher        string      `json:"matcher"`
	HandlerType    HandlerType `json:"handler_type"`
	Command        string      `json:"command,omitempty"`
	PromptTemplate string      `json:"prompt_template,omitempty"`
	Model          string      `json:"model,omitempty"`
	ModelClass     string      `json:"model_class,omitempty"`
	LocalOnly      bool        `json:"local_only,omitempty"`
	WasmPlugin     string      `json:"wasm_plugin,omitempty"`
	TimeoutMs      int         `json:"timeout_ms"`
	FailMode       FailMode    `json:"fail_mode"`
	SHA256         string      `json:"sha256"`
	Enabled        bool        `json:"enabled"`
	CreatedAt      int64       `json:"created_at"`
	UpdatedAt      int64       `json:"updated_at"`
}

// HookView pairs a Hook with its computed SHA-256 trust state for RPC/CLI/UI presentation.
type HookView struct {
	Hook
	TrustState    TrustState `json:"trust_state"`
	TrustedSHA256 string     `json:"trusted_sha256,omitempty"`
	TrustedAt     int64      `json:"trusted_at,omitempty"`
}

// CreateParams defines inputs for `hook.create`.
type CreateParams struct {
	Scope          Scope
	RepoRoot       string
	AgentName      string
	Name           string
	Event          Event
	Matcher        string
	HandlerType    HandlerType
	Command        string
	PromptTemplate string
	Model          string
	ModelClass     string
	LocalOnly      bool
	WasmPlugin     string
	TimeoutMs      int
	FailMode       FailMode
}

// UpdateParams defines mutable fields for `hook.update`.
type UpdateParams struct {
	ID             string
	Event          *Event
	Matcher        *string
	HandlerType    *HandlerType
	Command        *string
	PromptTemplate *string
	Model          *string
	ModelClass     *string
	LocalOnly      *bool
	WasmPlugin     *string
	TimeoutMs      *int
	FailMode       *FailMode
}

// ListFilter narrows `hook.list`.
type ListFilter struct {
	RepoRoot        string
	Event           Event
	AgentName       string
	IncludeDisabled bool
}

// ImportParams configures read-only import from `.claude/settings.json` or `.gemini/settings.json`.
type ImportParams struct {
	SourcePath string
	RepoRoot   string
}

// ImportResult reports imported hooks (always held until SHA-256 trusted) and warnings.
type ImportResult struct {
	Imported []HookView
	Warnings []string
}

// Payload is the versioned JSON payload delivered to a hook on `stdin` (REQ-HOK-002).
type Payload struct {
	SchemaVersion int             `json:"schema_version"`
	Event         Event           `json:"event"`
	ThreadID      string          `json:"thread_id,omitempty"`
	AgentProfile  string          `json:"agent_profile,omitempty"`
	Model         string          `json:"model,omitempty"`
	Cwd           string          `json:"cwd,omitempty"`
	WorktreePath  string          `json:"worktree_path,omitempty"`
	Tool          string          `json:"tool,omitempty"`
	ToolInput     json.RawMessage `json:"tool_input,omitempty"`
	ToolOutput    string          `json:"tool_output,omitempty"`
	UserPrompt    string          `json:"user_prompt,omitempty"`
	Reason        string          `json:"reason,omitempty"`
	TimestampMs   int64           `json:"timestamp_ms"`
}

// Output is the structured JSON parsed from a hook's `stdout` on exit 0 (REQ-HOK-002).
type Output struct {
	Decision      Decision        `json:"decision,omitempty"`
	Reason        string          `json:"reason,omitempty"`
	SystemMessage string          `json:"system_message,omitempty"`
	UpdatedInput  json.RawMessage `json:"updated_input,omitempty"`
}

// ExecResult is the outcome of running one hook (for both live dispatch and `hook.test`).
type ExecResult struct {
	HookID         string          `json:"hook_id"`
	HookName       string          `json:"hook_name"`
	Event          Event           `json:"event"`
	Decision       Decision        `json:"decision"`
	Reason         string          `json:"reason,omitempty"`
	SystemMessage  string          `json:"system_message,omitempty"`
	UpdatedInput   json.RawMessage `json:"updated_input,omitempty"`
	ExitCode       int             `json:"exit_code"`
	DurationMs     int64           `json:"duration_ms"`
	Blocked        bool            `json:"blocked"`
	HeldUntrusted  bool            `json:"held_untrusted,omitempty"`
	StdoutRedacted string          `json:"stdout_redacted,omitempty"`
	StderrRedacted string          `json:"stderr_redacted,omitempty"`
}

// DispatchResult aggregates outcomes across all matched hooks for one lifecycle event.
type DispatchResult struct {
	Decision       Decision
	Blocked        bool
	Reason         string
	SystemMessages []string
	UpdatedInput   json.RawMessage
	HeldHooks      []string
	Results        []ExecResult
}

// ValidName checks hook slug validity.
func ValidName(name string) error {
	if len(name) == 0 || len(name) > MaxNameLen || !validNameRe.MatchString(name) {
		return fmt.Errorf("%w: name %q must be 1-%d chars of [a-z0-9_-], starting with a-z or 0-9", ErrValidation, name, MaxNameLen)
	}
	return nil
}

// Normalize fills defaults and trims whitespace on a Hook.
func (h *Hook) Normalize() {
	h.Name = strings.ToLower(strings.TrimSpace(h.Name))
	h.Matcher = strings.TrimSpace(h.Matcher)
	if h.Matcher == "" {
		h.Matcher = "*"
	}
	h.Command = strings.TrimSpace(h.Command)
	h.PromptTemplate = strings.TrimSpace(h.PromptTemplate)
	h.Model = strings.TrimSpace(h.Model)
	h.ModelClass = strings.ToLower(strings.TrimSpace(h.ModelClass))
	if h.HandlerType == HandlerPrompt && h.Model == "" && h.ModelClass == "" {
		h.ModelClass = "fast"
	}
	h.WasmPlugin = strings.TrimSpace(h.WasmPlugin)
	if h.TimeoutMs == 0 {
		h.TimeoutMs = DefaultTimeoutMs
	}
	if h.FailMode == "" {
		h.FailMode = DefaultFailMode(h.Event)
	}
}

// Validate checks all domain invariants on a Hook (REQ-HOK-001..006).
func (h Hook) Validate() error {
	if err := ValidName(h.Name); err != nil {
		return err
	}
	switch h.Scope {
	case ScopeUser, ScopeProject, ScopeAgent:
	default:
		return fmt.Errorf("%w: invalid scope %q", ErrValidation, h.Scope)
	}
	if h.Scope == ScopeProject && strings.TrimSpace(h.RepoRoot) == "" {
		return fmt.Errorf("%w: project scope requires repo_root", ErrValidation)
	}
	if h.Scope == ScopeAgent && strings.TrimSpace(h.AgentName) == "" {
		return fmt.Errorf("%w: agent scope requires agent_name", ErrValidation)
	}
	if !ValidEvent(h.Event) {
		return fmt.Errorf("%w: unsupported lifecycle event %q", ErrValidation, h.Event)
	}
	switch h.HandlerType {
	case HandlerCommand:
		if strings.TrimSpace(h.Command) == "" {
			return fmt.Errorf("%w: command handler requires non-empty command", ErrValidation)
		}
	case HandlerPrompt:
		if strings.TrimSpace(h.PromptTemplate) == "" {
			return fmt.Errorf("%w: prompt handler requires non-empty prompt_template", ErrValidation)
		}
		if h.ModelClass != "" && h.ModelClass != "fast" && h.ModelClass != "code" && h.ModelClass != "plan" {
			return fmt.Errorf("%w: invalid model_class %q", ErrValidation, h.ModelClass)
		}
	case HandlerWasm:
		if strings.TrimSpace(h.WasmPlugin) == "" {
			return fmt.Errorf("%w: wasm handler requires non-empty wasm_plugin", ErrValidation)
		}
	default:
		return fmt.Errorf("%w: invalid handler_type %q (expected command, prompt, or wasm)", ErrValidation, h.HandlerType)
	}
	if h.TimeoutMs < MinTimeoutMs || h.TimeoutMs > MaxTimeoutMs {
		return fmt.Errorf("%w: timeout_ms %d must be between %d and %d", ErrValidation, h.TimeoutMs, MinTimeoutMs, MaxTimeoutMs)
	}
	switch h.FailMode {
	case FailOpen, FailClosed:
	default:
		return fmt.Errorf("%w: invalid fail_mode %q (expected open or closed)", ErrValidation, h.FailMode)
	}
	if strings.HasPrefix(h.Matcher, "re:") {
		if _, err := regexp.Compile(strings.TrimPrefix(h.Matcher, "re:")); err != nil {
			return fmt.Errorf("%w: invalid regex matcher %q: %w", ErrValidation, h.Matcher, err)
		}
	}
	return nil
}

// Matches reports whether matcher matches target (tool name, agent profile name, or event subtype).
// Supports `*` (wildcard), `re:<regex>`, regex alternation like `write_file|edit_file`,
// exact match, and path.Match globs (REQ-HOK-001).
func Matches(matcher, target string) bool {
	m := strings.TrimSpace(matcher)
	if m == "" || m == "*" {
		return true
	}
	if strings.HasPrefix(m, "re:") {
		re, err := regexp.Compile(strings.TrimPrefix(m, "re:"))
		return err == nil && re.MatchString(target)
	}
	if strings.ContainsAny(m, "|^$+()") {
		re, err := regexp.Compile("^(?:" + m + ")$")
		if err == nil {
			return re.MatchString(target)
		}
	}
	if m == target {
		return true
	}
	ok, err := path.Match(m, target)
	return err == nil && ok
}

// CanonicalDigest computes the deterministic `sha256:<hex>` digest over a hook's executable
// specification and optional referenced local script bytes (REQ-HOK-004). Any change to event,
// matcher, handler, command, prompt, model, timeout, fail_mode, or script contents changes
// the digest and re-holds the hook until re-pinned.
func CanonicalDigest(h Hook, scriptBytes []byte) string {
	type canonical struct {
		Event          Event       `json:"event"`
		Matcher        string      `json:"matcher"`
		HandlerType    HandlerType `json:"handler_type"`
		Command        string      `json:"command"`
		PromptTemplate string      `json:"prompt_template"`
		Model          string      `json:"model"`
		ModelClass     string      `json:"model_class"`
		LocalOnly      bool        `json:"local_only"`
		WasmPlugin     string      `json:"wasm_plugin"`
		TimeoutMs      int         `json:"timeout_ms"`
		FailMode       FailMode    `json:"fail_mode"`
		ScriptSHA256   string      `json:"script_sha256,omitempty"`
	}
	var scriptHash string
	if len(scriptBytes) > 0 {
		ss := sha256.Sum256(scriptBytes)
		scriptHash = hex.EncodeToString(ss[:])
	}
	b, _ := json.Marshal(canonical{
		Event:          h.Event,
		Matcher:        h.Matcher,
		HandlerType:    h.HandlerType,
		Command:        h.Command,
		PromptTemplate: h.PromptTemplate,
		Model:          h.Model,
		ModelClass:     h.ModelClass,
		LocalOnly:      h.LocalOnly,
		WasmPlugin:     h.WasmPlugin,
		TimeoutMs:      h.TimeoutMs,
		FailMode:       h.FailMode,
		ScriptSHA256:   scriptHash,
	})
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// RequiresTrustPin reports whether a hook's scope requires explicit SHA-256 trust pinning
// before it may execute (REQ-HOK-004). Project hooks and project-resident agent hooks MUST
// be pinned; user-owned hooks in $XDG_CONFIG_HOME/umbral/hooks.toml are trusted by default.
func RequiresTrustPin(h Hook) bool {
	return h.Scope == ScopeProject || (h.Scope == ScopeAgent && strings.TrimSpace(h.RepoRoot) != "")
}

// TrustStateFor returns the hook's effective TrustState given its stored pinned SHA-256.
func TrustStateFor(h Hook, pinnedSHA string) TrustState {
	if !RequiresTrustPin(h) {
		return TrustTrusted
	}
	pinnedSHA = strings.TrimSpace(pinnedSHA)
	if pinnedSHA == "" {
		return TrustHeld
	}
	if pinnedSHA == h.SHA256 {
		return TrustTrusted
	}
	return TrustStaleDigest
}

// CombinePolicyAndHook enforces Art. 5 & REQ-HOK-004 subordination:
// a hook MAY tighten `allow -> ask/deny` or block execution, and SHALL NEVER downgrade
// a `security.Decide()` `deny` or `ask` verdict to `allow`.
func CombinePolicyAndHook(policyVerdict secdomain.Verdict, hookDecision Decision) (effective secdomain.Verdict, blocked bool) {
	if policyVerdict == secdomain.VerdictDeny {
		return secdomain.VerdictDeny, true
	}
	switch hookDecision {
	case DecisionDeny, DecisionBlock:
		return secdomain.VerdictDeny, true
	case DecisionAsk:
		return secdomain.VerdictAsk, false
	default:
		// DecisionAllow or empty can NEVER widen policyVerdict.
		return policyVerdict, false
	}
}
