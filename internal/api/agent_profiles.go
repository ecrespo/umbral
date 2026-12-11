package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	agentdefsdomain "github.com/ecrespo/umbral/internal/agentdefs/domain"
	agentdefsports "github.com/ecrespo/umbral/internal/agentdefs/ports"
)

const capabilityAgentProfiles = "agent_profiles"

func hasAgentProfiles(cfg Config) bool { return cfg.AgentProfiles != nil }

func agentProfilesSvc(c *conn) (agentdefsports.Service, error) {
	if c.server.cfg.AgentProfiles == nil {
		return nil, fmt.Errorf("%w: agent.profile.*", ErrNotImplemented)
	}
	return c.server.cfg.AgentProfiles, nil
}

func agentProfileMethods() map[string]method {
	return map[string]method{
		"agent.profile.list":        {handle: handleAgentProfileList, kinds: treeClients, params: agentProfileListParams{}, result: agentProfileListResult{}},
		"agent.profile.get":         {handle: handleAgentProfileGet, kinds: treeClients, params: agentProfileGetParams{}, result: agentProfileResult{}},
		"agent.profile.create":      {handle: handleAgentProfileCreate, userOnly: true, kinds: treeClients, params: agentProfileCreateParams{}, result: agentProfileResult{}},
		"agent.profile.update":      {handle: handleAgentProfileUpdate, userOnly: true, kinds: treeClients, params: agentProfileUpdateParams{}, result: agentProfileResult{}},
		"agent.profile.set_enabled": {handle: handleAgentProfileSetEnabled, userOnly: true, kinds: treeClients, params: agentProfileSetEnabledParams{}, result: agentProfileResult{}},
		"agent.profile.delete":      {handle: handleAgentProfileDelete, userOnly: true, kinds: treeClients, params: agentProfileDeleteParams{}, result: agentProfileDeleteResult{}},
		"agent.profile.import":      {handle: handleAgentProfileImport, userOnly: true, kinds: treeClients, params: agentProfileImportParams{}, result: agentProfileImportResult{}},
	}
}

// AgentProfileHookRef is an optional profile-scoped hook entry on the wire (API §5.61).
type AgentProfileHookRef struct {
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

// AgentProfile is API Spec §5.61's declarative multi-agent profile view.
type AgentProfile struct {
	ID              string                `json:"id"`
	Name            string                `json:"name"`
	Scope           string                `json:"scope"`
	WorkspaceID     string                `json:"workspace_id,omitempty"`
	RepoRoot        string                `json:"repo_root,omitempty"`
	FilePath        string                `json:"file_path,omitempty"`
	Mode            string                `json:"mode"`
	Runtime         string                `json:"runtime"`
	ACPAgent        string                `json:"acp_agent,omitempty"`
	Description     string                `json:"description"`
	Model           string                `json:"model,omitempty"`
	ModelClass      string                `json:"model_class,omitempty"`
	FallbackModels  []string              `json:"fallback_models,omitempty"`
	LocalOnly       bool                  `json:"local_only,omitempty"`
	ReasoningEffort string                `json:"reasoning_effort,omitempty"`
	PermissionMode  string                `json:"permission_mode,omitempty"`
	Isolation       string                `json:"isolation"`
	Tools           []string              `json:"tools,omitempty"`
	DisallowedTools []string              `json:"disallowed_tools,omitempty"`
	Skills          []string              `json:"skills,omitempty"`
	MCPServers      []string              `json:"mcp_servers,omitempty"`
	Hooks           []AgentProfileHookRef `json:"hooks,omitempty"`
	MaxSteps        int                   `json:"max_steps,omitempty"`
	BudgetTokens    int64                 `json:"budget_tokens,omitempty"`
	SystemPrompt    string                `json:"system_prompt,omitempty"`
	SHA256          string                `json:"sha256"`
	Enabled         bool                  `json:"enabled"`
	CreatedAt       int64                 `json:"created_at"`
	UpdatedAt       int64                 `json:"updated_at"`
}

func toWireAgentProfile(p agentdefsdomain.Profile) AgentProfile {
	hooks := make([]AgentProfileHookRef, 0, len(p.Hooks))
	for _, h := range p.Hooks {
		hooks = append(hooks, AgentProfileHookRef{
			Name:        h.Name,
			Event:       h.Event,
			Matcher:     h.Matcher,
			HandlerType: h.HandlerType,
			Command:     h.Command,
			Prompt:      h.Prompt,
			Model:       h.Model,
			ModelClass:  h.ModelClass,
			LocalOnly:   h.LocalOnly,
			WasmPlugin:  h.WasmPlugin,
			TimeoutMs:   h.TimeoutMs,
			FailMode:    h.FailMode,
		})
	}
	return AgentProfile{
		ID:              p.ID,
		Name:            p.Name,
		Scope:           string(p.Scope),
		WorkspaceID:     p.WorkspaceID,
		RepoRoot:        p.RepoRoot,
		FilePath:        p.FilePath,
		Mode:            string(p.Mode),
		Runtime:         string(p.Runtime),
		ACPAgent:        p.ACPAgent,
		Description:     p.Description,
		Model:           p.Model,
		ModelClass:      p.ModelClass,
		FallbackModels:  p.FallbackModels,
		LocalOnly:       p.LocalOnly,
		ReasoningEffort: p.ReasoningEffort,
		PermissionMode:  p.PermissionMode,
		Isolation:       string(p.Isolation),
		Tools:           p.Tools,
		DisallowedTools: p.DisallowedTools,
		Skills:          p.Skills,
		MCPServers:      p.MCPServers,
		Hooks:           hooks,
		MaxSteps:        p.MaxSteps,
		BudgetTokens:    p.BudgetTokens,
		SystemPrompt:    p.SystemPrompt,
		SHA256:          p.SHA256,
		Enabled:         p.Enabled,
		CreatedAt:       p.CreatedAt,
		UpdatedAt:       p.UpdatedAt,
	}
}

func fromWireHookRefs(in []AgentProfileHookRef) []agentdefsdomain.HookRef {
	if len(in) == 0 {
		return nil
	}
	out := make([]agentdefsdomain.HookRef, 0, len(in))
	for _, h := range in {
		out = append(out, agentdefsdomain.HookRef{
			Name:        h.Name,
			Event:       h.Event,
			Matcher:     h.Matcher,
			HandlerType: h.HandlerType,
			Command:     h.Command,
			Prompt:      h.Prompt,
			Model:       h.Model,
			ModelClass:  h.ModelClass,
			LocalOnly:   h.LocalOnly,
			WasmPlugin:  h.WasmPlugin,
			TimeoutMs:   h.TimeoutMs,
			FailMode:    h.FailMode,
		})
	}
	return out
}

type agentProfileListParams struct {
	WorkspaceID     string `json:"workspace_id" api:"optional"`
	RepoRoot        string `json:"repo_root" api:"optional"`
	Mode            string `json:"mode" api:"optional"`
	IncludeDisabled bool   `json:"include_disabled" api:"optional"`
}

type agentProfileListResult struct {
	Profiles []AgentProfile `json:"profiles"`
}

func handleAgentProfileList(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := agentProfilesSvc(c)
	if err != nil {
		return nil, err
	}
	var p agentProfileListParams
	if len(raw) > 0 && string(raw) != jsonNull {
		if err := decode(raw, &p, "agent.profile.list"); err != nil {
			return nil, err
		}
	}
	list, err := svc.List(ctx, agentdefsdomain.ListFilter{
		WorkspaceID:     p.WorkspaceID,
		RepoRoot:        p.RepoRoot,
		Mode:            agentdefsdomain.Mode(strings.TrimSpace(p.Mode)),
		IncludeDisabled: p.IncludeDisabled,
	})
	if err != nil {
		return nil, err
	}
	out := make([]AgentProfile, 0, len(list))
	for _, item := range list {
		out = append(out, toWireAgentProfile(item))
	}
	return agentProfileListResult{Profiles: out}, nil
}

type agentProfileGetParams struct {
	ID       string `json:"id" api:"optional"`
	Name     string `json:"name" api:"optional"`
	RepoRoot string `json:"repo_root" api:"optional"`
}

type agentProfileResult struct {
	Profile AgentProfile `json:"profile"`
}

func handleAgentProfileGet(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := agentProfilesSvc(c)
	if err != nil {
		return nil, err
	}
	var p agentProfileGetParams
	if err := decode(raw, &p, "agent.profile.get"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" && strings.TrimSpace(p.Name) == "" {
		return nil, ValidationError("id or name is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	prof, err := svc.Get(ctx, p.ID, p.Name, p.RepoRoot)
	if err != nil {
		return nil, err
	}
	return agentProfileResult{Profile: toWireAgentProfile(prof)}, nil
}

type agentProfileCreateParams struct {
	Scope           string                `json:"scope"`
	WorkspaceID     string                `json:"workspace_id" api:"optional"`
	RepoRoot        string                `json:"repo_root" api:"optional"`
	Name            string                `json:"name"`
	Mode            string                `json:"mode"`
	Runtime         string                `json:"runtime" api:"optional"`
	ACPAgent        string                `json:"acp_agent" api:"optional"`
	Description     string                `json:"description"`
	Model           string                `json:"model" api:"optional"`
	ModelClass      string                `json:"model_class" api:"optional"`
	FallbackModels  []string              `json:"fallback_models,omitempty"`
	LocalOnly       bool                  `json:"local_only" api:"optional"`
	ReasoningEffort string                `json:"reasoning_effort" api:"optional"`
	PermissionMode  string                `json:"permission_mode" api:"optional"`
	Isolation       string                `json:"isolation" api:"optional"`
	Tools           []string              `json:"tools,omitempty"`
	DisallowedTools []string              `json:"disallowed_tools,omitempty"`
	Skills          []string              `json:"skills,omitempty"`
	MCPServers      []string              `json:"mcp_servers,omitempty"`
	Hooks           []AgentProfileHookRef `json:"hooks,omitempty"`
	MaxSteps        int                   `json:"max_steps" api:"optional"`
	BudgetTokens    int64                 `json:"budget_tokens" api:"optional"`
	SystemPrompt    string                `json:"system_prompt" api:"optional"`
}

func handleAgentProfileCreate(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := agentProfilesSvc(c)
	if err != nil {
		return nil, err
	}
	var p agentProfileCreateParams
	if err := decode(raw, &p, "agent.profile.create"); err != nil {
		return nil, err
	}
	prof, err := svc.Create(ctx, agentdefsdomain.CreateParams{
		Scope:           agentdefsdomain.Scope(strings.TrimSpace(p.Scope)),
		WorkspaceID:     p.WorkspaceID,
		RepoRoot:        p.RepoRoot,
		Name:            p.Name,
		Mode:            agentdefsdomain.Mode(strings.TrimSpace(p.Mode)),
		Runtime:         agentdefsdomain.RuntimeKind(strings.TrimSpace(p.Runtime)),
		ACPAgent:        p.ACPAgent,
		Description:     p.Description,
		Model:           p.Model,
		ModelClass:      p.ModelClass,
		FallbackModels:  p.FallbackModels,
		LocalOnly:       p.LocalOnly,
		ReasoningEffort: p.ReasoningEffort,
		PermissionMode:  p.PermissionMode,
		Isolation:       agentdefsdomain.Isolation(strings.TrimSpace(p.Isolation)),
		Tools:           p.Tools,
		DisallowedTools: p.DisallowedTools,
		Skills:          p.Skills,
		MCPServers:      p.MCPServers,
		Hooks:           fromWireHookRefs(p.Hooks),
		MaxSteps:        p.MaxSteps,
		BudgetTokens:    p.BudgetTokens,
		SystemPrompt:    p.SystemPrompt,
	})
	if err != nil {
		return nil, err
	}
	return agentProfileResult{Profile: toWireAgentProfile(prof)}, nil
}

type agentProfileUpdateParams struct {
	ID              string                 `json:"id"`
	Mode            *string                `json:"mode" api:"optional"`
	Runtime         *string                `json:"runtime" api:"optional"`
	ACPAgent        *string                `json:"acp_agent" api:"optional"`
	Description     *string                `json:"description" api:"optional"`
	Model           *string                `json:"model" api:"optional"`
	ModelClass      *string                `json:"model_class" api:"optional"`
	FallbackModels  *[]string              `json:"fallback_models" api:"optional"`
	LocalOnly       *bool                  `json:"local_only" api:"optional"`
	ReasoningEffort *string                `json:"reasoning_effort" api:"optional"`
	PermissionMode  *string                `json:"permission_mode" api:"optional"`
	Isolation       *string                `json:"isolation" api:"optional"`
	Tools           *[]string              `json:"tools" api:"optional"`
	DisallowedTools *[]string              `json:"disallowed_tools" api:"optional"`
	Skills          *[]string              `json:"skills" api:"optional"`
	MCPServers      *[]string              `json:"mcp_servers" api:"optional"`
	Hooks           *[]AgentProfileHookRef `json:"hooks" api:"optional"`
	MaxSteps        *int                   `json:"max_steps" api:"optional"`
	BudgetTokens    *int64                 `json:"budget_tokens" api:"optional"`
	SystemPrompt    *string                `json:"system_prompt" api:"optional"`
}

func handleAgentProfileUpdate(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := agentProfilesSvc(c)
	if err != nil {
		return nil, err
	}
	var p agentProfileUpdateParams
	if err := decode(raw, &p, "agent.profile.update"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	up := agentdefsdomain.UpdateParams{
		ID:              p.ID,
		ACPAgent:        p.ACPAgent,
		Description:     p.Description,
		Model:           p.Model,
		ModelClass:      p.ModelClass,
		LocalOnly:       p.LocalOnly,
		ReasoningEffort: p.ReasoningEffort,
		PermissionMode:  p.PermissionMode,
		MaxSteps:        p.MaxSteps,
		BudgetTokens:    p.BudgetTokens,
		SystemPrompt:    p.SystemPrompt,
	}
	if p.Mode != nil {
		m := agentdefsdomain.Mode(strings.TrimSpace(*p.Mode))
		up.Mode = &m
	}
	if p.Runtime != nil {
		rt := agentdefsdomain.RuntimeKind(strings.TrimSpace(*p.Runtime))
		up.Runtime = &rt
	}
	if p.Isolation != nil {
		iso := agentdefsdomain.Isolation(strings.TrimSpace(*p.Isolation))
		up.Isolation = &iso
	}
	if p.FallbackModels != nil {
		up.FallbackModels = *p.FallbackModels
		up.HasFallbacks = true
	}
	if p.Tools != nil {
		up.Tools = *p.Tools
		up.HasTools = true
	}
	if p.DisallowedTools != nil {
		up.DisallowedTools = *p.DisallowedTools
		up.HasDisallowed = true
	}
	if p.Skills != nil {
		up.Skills = *p.Skills
		up.HasSkills = true
	}
	if p.MCPServers != nil {
		up.MCPServers = *p.MCPServers
		up.HasMCPServers = true
	}
	if p.Hooks != nil {
		up.Hooks = fromWireHookRefs(*p.Hooks)
		up.HasHooks = true
	}
	prof, err := svc.Update(ctx, up)
	if err != nil {
		return nil, err
	}
	return agentProfileResult{Profile: toWireAgentProfile(prof)}, nil
}

type agentProfileSetEnabledParams struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

func handleAgentProfileSetEnabled(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := agentProfilesSvc(c)
	if err != nil {
		return nil, err
	}
	var p agentProfileSetEnabledParams
	if err := decode(raw, &p, "agent.profile.set_enabled"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	prof, err := svc.SetEnabled(ctx, p.ID, p.Enabled)
	if err != nil {
		return nil, err
	}
	return agentProfileResult{Profile: toWireAgentProfile(prof)}, nil
}

type agentProfileDeleteParams struct {
	ID string `json:"id"`
}

type agentProfileDeleteResult struct {
	Deleted bool `json:"deleted"`
}

func handleAgentProfileDelete(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := agentProfilesSvc(c)
	if err != nil {
		return nil, err
	}
	var p agentProfileDeleteParams
	if err := decode(raw, &p, "agent.profile.delete"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	deleted, err := svc.Delete(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	return agentProfileDeleteResult{Deleted: deleted}, nil
}

type agentProfileImportParams struct {
	SourcePath string `json:"source_path"`
	Scope      string `json:"scope"`
	RepoRoot   string `json:"repo_root" api:"optional"`
	Overwrite  bool   `json:"overwrite" api:"optional"`
}

type agentProfileImportResult struct {
	Imported []AgentProfile `json:"imported"`
	Warnings []string       `json:"warnings"`
}

func handleAgentProfileImport(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := agentProfilesSvc(c)
	if err != nil {
		return nil, err
	}
	var p agentProfileImportParams
	if err := decode(raw, &p, "agent.profile.import"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.SourcePath) == "" {
		return nil, ValidationError("source_path is required", ErrorField{Field: "source_path", Issue: requiredTag})
	}
	res, err := svc.Import(ctx, agentdefsdomain.ImportParams{
		SourcePath: p.SourcePath,
		Scope:      agentdefsdomain.Scope(strings.TrimSpace(p.Scope)),
		RepoRoot:   p.RepoRoot,
		Overwrite:  p.Overwrite,
	})
	if err != nil {
		return nil, err
	}
	imported := make([]AgentProfile, 0, len(res.Imported))
	for _, item := range res.Imported {
		imported = append(imported, toWireAgentProfile(item))
	}
	warnings := res.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return agentProfileImportResult{Imported: imported, Warnings: warnings}, nil
}

type agentProfileChangedPayload struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Scope  string `json:"scope"`
	Action string `json:"action"`
}

func agentdefsDomainError(err error) (int, string, bool) {
	switch {
	case errors.Is(err, agentdefsdomain.ErrNotFound):
		return codeNotFound, domainNotFound, true
	case errors.Is(err, agentdefsdomain.ErrValidation), errors.Is(err, agentdefsdomain.ErrBuiltinImmutable):
		return codeValidationError, domainValidationError, true
	case errors.Is(err, agentdefsdomain.ErrConflict):
		return codeConflict, domainConflict, true
	default:
		return 0, "", false
	}
}
