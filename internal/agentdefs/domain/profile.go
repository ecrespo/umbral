// Package domain defines the pure domain types, validation rules, and Markdown+YAML
// frontmatter codec for Umbral's declarative multi-agent and subagent profiles
// (DD-038, REQ-AGP-001..005). It imports nothing outside the standard library and
// other modules' domain layers (Art. 3).
package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// Sentinel errors mapped to JSON-RPC domain error codes by internal/api.
var (
	ErrValidation       = errors.New("agentdefs: validation error")
	ErrNotFound         = errors.New("agentdefs: profile not found")
	ErrConflict         = errors.New("agentdefs: profile conflict")
	ErrBuiltinImmutable = errors.New("agentdefs: built-in profile cannot be edited or deleted directly; override it in user or project scope")
)

// Scope identifies where a profile lives and its resolution precedence (project > user > builtin).
type Scope string

// Supported agent profile scopes ordered by precedence (project > user > builtin).
const (
	ScopeBuiltin Scope = "builtin"
	ScopeUser    Scope = "user"
	ScopeProject Scope = "project"
)

// Mode identifies how a profile can be invoked.
type Mode string

// Supported invocation modes for agent and subagent profiles.
const (
	ModePrimary      Mode = "primary"
	ModeSubagent     Mode = "subagent"
	ModeOrchestrator Mode = "orchestrator"
	ModeAll          Mode = "all"
)

// RuntimeKind selects whether a profile runs on Umbral's native Go agent runtime or a hosted ACP agent.
type RuntimeKind string

// Supported runtime engines for agent profiles.
const (
	RuntimeNative RuntimeKind = "native"
	RuntimeACP    RuntimeKind = "acp"
)

// Isolation selects whether a subagent shares the parent directory or receives a dedicated git worktree.
type Isolation string

// Supported filesystem/git isolation strategies for subagents.
const (
	IsolationInherit  Isolation = "inherit"
	IsolationWorktree Isolation = "worktree"
)

// Profile change event actions published on `agent.profile_changed`.
const (
	ActionCreated  = "created"
	ActionUpdated  = "updated"
	ActionEnabled  = "enabled"
	ActionDisabled = "disabled"
	ActionDeleted  = "deleted"
	ActionImported = "imported"
)

// Profile field size and count bounds.
const (
	MaxNameLen        = 64
	MaxDescriptionLen = 1024
	MaxPromptBytes    = 128 << 10
	MaxFallbackModels = 8
)

var validNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// HookRef is an optional profile-scoped lifecycle hook entry declared in frontmatter.
type HookRef struct {
	Name        string `json:"name"`
	Event       string `json:"event"`
	Matcher     string `json:"matcher,omitempty"`
	HandlerType string `json:"handler_type"`
	Command     string `json:"command,omitempty"`
	Prompt      string `json:"prompt,omitempty"`
	Model       string `json:"model,omitempty"`
	ModelClass  string `json:"model_class,omitempty"`
	LocalOnly   bool   `json:"local_only,omitempty"`
	WasmPlugin  string `json:"wasm_plugin,omitempty"`
	TimeoutMs   int    `json:"timeout_ms,omitempty"`
	FailMode    string `json:"fail_mode,omitempty"`
}

// Profile is one declarative agent or subagent definition (DD-038, REQ-AGP-001..005).
type Profile struct {
	ID              string      `json:"id"`
	Name            string      `json:"name"`
	Scope           Scope       `json:"scope"`
	WorkspaceID     string      `json:"workspace_id,omitempty"`
	RepoRoot        string      `json:"repo_root,omitempty"`
	FilePath        string      `json:"file_path,omitempty"`
	Mode            Mode        `json:"mode"`
	Runtime         RuntimeKind `json:"runtime"`
	ACPAgent        string      `json:"acp_agent,omitempty"`
	Description     string      `json:"description"`
	Model           string      `json:"model,omitempty"`
	ModelClass      string      `json:"model_class,omitempty"`
	FallbackModels  []string    `json:"fallback_models,omitempty"`
	LocalOnly       bool        `json:"local_only,omitempty"`
	ReasoningEffort string      `json:"reasoning_effort,omitempty"`
	PermissionMode  string      `json:"permission_mode,omitempty"`
	Isolation       Isolation   `json:"isolation"`
	Tools           []string    `json:"tools,omitempty"`
	DisallowedTools []string    `json:"disallowed_tools,omitempty"`
	Skills          []string    `json:"skills,omitempty"`
	MCPServers      []string    `json:"mcp_servers,omitempty"`
	Hooks           []HookRef   `json:"hooks,omitempty"`
	MaxSteps        int         `json:"max_steps,omitempty"`
	BudgetTokens    int64       `json:"budget_tokens,omitempty"`
	SystemPrompt    string      `json:"system_prompt,omitempty"`
	SHA256          string      `json:"sha256"`
	Enabled         bool        `json:"enabled"`
	CreatedAt       int64       `json:"created_at"`
	UpdatedAt       int64       `json:"updated_at"`
}

// CreateParams defines inputs for creating a new declarative agent or subagent profile.
type CreateParams struct {
	Scope           Scope
	WorkspaceID     string
	RepoRoot        string
	Name            string
	Mode            Mode
	Runtime         RuntimeKind
	ACPAgent        string
	Description     string
	Model           string
	ModelClass      string
	FallbackModels  []string
	LocalOnly       bool
	ReasoningEffort string
	PermissionMode  string
	Isolation       Isolation
	Tools           []string
	DisallowedTools []string
	Skills          []string
	MCPServers      []string
	Hooks           []HookRef
	MaxSteps        int
	BudgetTokens    int64
	SystemPrompt    string
}

// UpdateParams defines mutable fields when updating an existing user or project profile.
type UpdateParams struct {
	ID              string
	Mode            *Mode
	Runtime         *RuntimeKind
	ACPAgent        *string
	Description     *string
	Model           *string
	ModelClass      *string
	FallbackModels  []string
	HasFallbacks    bool
	LocalOnly       *bool
	ReasoningEffort *string
	PermissionMode  *string
	Isolation       *Isolation
	Tools           []string
	HasTools        bool
	DisallowedTools []string
	HasDisallowed   bool
	Skills          []string
	HasSkills       bool
	MCPServers      []string
	HasMCPServers   bool
	Hooks           []HookRef
	HasHooks        bool
	MaxSteps        *int
	BudgetTokens    *int64
	SystemPrompt    *string
}

// ListFilter narrows agent.profile.list results.
type ListFilter struct {
	WorkspaceID     string
	RepoRoot        string
	Mode            Mode
	IncludeDisabled bool
}

// ImportParams configures read-only import from `.claude/agents`, `.gemini/agents`, or `.opencode/agents`.
type ImportParams struct {
	SourcePath string
	Scope      Scope
	RepoRoot   string
	Overwrite  bool
}

// ImportResult reports profiles imported and any non-fatal conversion warnings.
type ImportResult struct {
	Imported []Profile
	Warnings []string
}

// ValidName checks that a profile slug is 1..64 lowercase ASCII letters, digits, or hyphens.
func ValidName(name string) error {
	if len(name) == 0 || len(name) > MaxNameLen || !validNameRe.MatchString(name) {
		return fmt.Errorf("%w: name %q must be 1-%d chars of [a-z0-9-], starting with a-z or 0-9", ErrValidation, name, MaxNameLen)
	}
	return nil
}

// Normalize defaults optional fields and trims whitespace.
func (p *Profile) Normalize() {
	p.Name = strings.ToLower(strings.TrimSpace(p.Name))
	p.Description = strings.TrimSpace(p.Description)
	p.Model = strings.TrimSpace(p.Model)
	p.ModelClass = strings.ToLower(strings.TrimSpace(p.ModelClass))
	p.ACPAgent = strings.TrimSpace(p.ACPAgent)
	p.ReasoningEffort = strings.ToLower(strings.TrimSpace(p.ReasoningEffort))
	p.PermissionMode = strings.ToLower(strings.TrimSpace(p.PermissionMode))
	if p.Mode == "" {
		p.Mode = ModeSubagent
	}
	if p.Runtime == "" {
		p.Runtime = RuntimeNative
	}
	if p.Isolation == "" {
		p.Isolation = IsolationInherit
	}
	p.FallbackModels = cleanStringList(p.FallbackModels)
	p.Tools = cleanStringList(p.Tools)
	p.DisallowedTools = cleanStringList(p.DisallowedTools)
	p.Skills = cleanStringList(p.Skills)
	p.MCPServers = cleanStringList(p.MCPServers)
}

// Validate enforces all domain invariants (REQ-AGP-001, REQ-AGP-002, REQ-AGP-003, Art. 5).
func (p Profile) Validate() error {
	if err := ValidName(p.Name); err != nil {
		return err
	}
	switch p.Scope {
	case ScopeBuiltin, ScopeUser, ScopeProject:
	default:
		return fmt.Errorf("%w: invalid scope %q", ErrValidation, p.Scope)
	}
	if p.Scope == ScopeProject && strings.TrimSpace(p.RepoRoot) == "" {
		return fmt.Errorf("%w: project scope requires repo_root", ErrValidation)
	}
	switch p.Mode {
	case ModePrimary, ModeSubagent, ModeOrchestrator, ModeAll:
	default:
		return fmt.Errorf("%w: invalid mode %q", ErrValidation, p.Mode)
	}
	switch p.Runtime {
	case RuntimeNative:
	case RuntimeACP:
		if p.ACPAgent == "" {
			return fmt.Errorf("%w: runtime=acp requires acp_agent", ErrValidation)
		}
	default:
		return fmt.Errorf("%w: invalid runtime %q", ErrValidation, p.Runtime)
	}
	if p.Description == "" || len(p.Description) > MaxDescriptionLen {
		return fmt.Errorf("%w: description must be 1-%d bytes", ErrValidation, MaxDescriptionLen)
	}
	if p.ModelClass != "" && p.ModelClass != "fast" && p.ModelClass != "code" && p.ModelClass != "plan" {
		return fmt.Errorf("%w: invalid model_class %q (want fast, code, or plan)", ErrValidation, p.ModelClass)
	}
	if len(p.FallbackModels) > MaxFallbackModels {
		return fmt.Errorf("%w: fallback_models exceeds limit of %d", ErrValidation, MaxFallbackModels)
	}
	if p.ReasoningEffort != "" && p.ReasoningEffort != "low" && p.ReasoningEffort != "medium" && p.ReasoningEffort != "high" {
		return fmt.Errorf("%w: invalid reasoning_effort %q (want low, medium, or high)", ErrValidation, p.ReasoningEffort)
	}
	switch p.Isolation {
	case IsolationInherit, IsolationWorktree:
	default:
		return fmt.Errorf("%w: invalid isolation %q (want inherit or worktree)", ErrValidation, p.Isolation)
	}
	if p.PermissionMode != "" {
		switch secdomain.Mode(p.PermissionMode) {
		case secdomain.ModeAsk, secdomain.ModeNormal, secdomain.ModeAutoEdit:
		case secdomain.ModeFullAuto:
			// Art. 5: full-auto profile requires worktree isolation (never unconfined default).
			if p.Isolation != IsolationWorktree {
				return fmt.Errorf("%w: permission_mode=full-auto requires isolation=worktree (Art. 5)", ErrValidation)
			}
		default:
			return fmt.Errorf("%w: invalid permission_mode %q", ErrValidation, p.PermissionMode)
		}
	}
	if p.MaxSteps < 0 || p.MaxSteps > 200 {
		return fmt.Errorf("%w: max_steps must be between 0 and 200", ErrValidation)
	}
	if p.BudgetTokens < 0 {
		return fmt.Errorf("%w: budget_tokens must be >= 0", ErrValidation)
	}
	if len(p.SystemPrompt) > MaxPromptBytes {
		return fmt.Errorf("%w: system_prompt exceeds %d bytes", ErrValidation, MaxPromptBytes)
	}
	return nil
}

// CanonicalSHA256 computes a deterministic hex SHA-256 digest over the profile's semantic fields.
func (p Profile) CanonicalSHA256() string {
	payload := struct {
		Name            string      `json:"name"`
		Mode            Mode        `json:"mode"`
		Runtime         RuntimeKind `json:"runtime"`
		ACPAgent        string      `json:"acp_agent"`
		Description     string      `json:"description"`
		Model           string      `json:"model"`
		ModelClass      string      `json:"model_class"`
		FallbackModels  []string    `json:"fallback_models"`
		LocalOnly       bool        `json:"local_only"`
		ReasoningEffort string      `json:"reasoning_effort"`
		PermissionMode  string      `json:"permission_mode"`
		Isolation       Isolation   `json:"isolation"`
		Tools           []string    `json:"tools"`
		DisallowedTools []string    `json:"disallowed_tools"`
		Skills          []string    `json:"skills"`
		MCPServers      []string    `json:"mcp_servers"`
		Hooks           []HookRef   `json:"hooks"`
		MaxSteps        int         `json:"max_steps"`
		BudgetTokens    int64       `json:"budget_tokens"`
		SystemPrompt    string      `json:"system_prompt"`
	}{
		Name:            p.Name,
		Mode:            p.Mode,
		Runtime:         p.Runtime,
		ACPAgent:        p.ACPAgent,
		Description:     p.Description,
		Model:           p.Model,
		ModelClass:      p.ModelClass,
		FallbackModels:  p.FallbackModels,
		LocalOnly:       p.LocalOnly,
		ReasoningEffort: p.ReasoningEffort,
		PermissionMode:  p.PermissionMode,
		Isolation:       p.Isolation,
		Tools:           p.Tools,
		DisallowedTools: p.DisallowedTools,
		Skills:          p.Skills,
		MCPServers:      p.MCPServers,
		Hooks:           p.Hooks,
		MaxSteps:        p.MaxSteps,
		BudgetTokens:    p.BudgetTokens,
		SystemPrompt:    p.SystemPrompt,
	}
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// ScopeRank orders precedence: project (2) > user (1) > builtin (0).
func ScopeRank(s Scope) int {
	switch s {
	case ScopeProject:
		return 2
	case ScopeUser:
		return 1
	default:
		return 0
	}
}

func cleanStringList(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
