package daemon

import (
	"context"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

const (
	wireFieldScope   = "scope"
	wireFieldEnabled = "enabled"
)

var (
	_ ports.AgentProfileClient = (*Daemon)(nil)
	_ ports.HookClient         = (*Daemon)(nil)
)

type wireAgentProfile struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Scope           string   `json:"scope"`
	RepoRoot        string   `json:"repo_root"`
	FilePath        string   `json:"file_path"`
	Mode            string   `json:"mode"`
	Runtime         string   `json:"runtime"`
	ACPAgent        string   `json:"acp_agent"`
	Description     string   `json:"description"`
	Model           string   `json:"model"`
	ModelClass      string   `json:"model_class"`
	FallbackModels  []string `json:"fallback_models"`
	LocalOnly       bool     `json:"local_only"`
	ReasoningEffort string   `json:"reasoning_effort"`
	PermissionMode  string   `json:"permission_mode"`
	Isolation       string   `json:"isolation"`
	Tools           []string `json:"tools"`
	DisallowedTools []string `json:"disallowed_tools"`
	Skills          []string `json:"skills"`
	MCPServers      []string `json:"mcp_servers"`
	MaxSteps        int      `json:"max_steps"`
	BudgetTokens    int64    `json:"budget_tokens"`
	SystemPrompt    string   `json:"system_prompt"`
	SHA256          string   `json:"sha256"`
	Enabled         bool     `json:"enabled"`
}

func (w wireAgentProfile) toPort() ports.AgentProfile {
	return ports.AgentProfile{
		ID:              w.ID,
		Name:            w.Name,
		Scope:           w.Scope,
		RepoRoot:        w.RepoRoot,
		FilePath:        w.FilePath,
		Mode:            w.Mode,
		Runtime:         w.Runtime,
		ACPAgent:        w.ACPAgent,
		Description:     w.Description,
		Model:           w.Model,
		ModelClass:      w.ModelClass,
		FallbackModels:  w.FallbackModels,
		LocalOnly:       w.LocalOnly,
		ReasoningEffort: w.ReasoningEffort,
		PermissionMode:  w.PermissionMode,
		Isolation:       w.Isolation,
		Tools:           w.Tools,
		DisallowedTools: w.DisallowedTools,
		Skills:          w.Skills,
		MCPServers:      w.MCPServers,
		MaxSteps:        w.MaxSteps,
		BudgetTokens:    w.BudgetTokens,
		SystemPrompt:    w.SystemPrompt,
		SHA256:          w.SHA256,
		Enabled:         w.Enabled,
	}
}

// ListAgentProfiles calls `agent.profile.list` (API §5.61).
func (d *Daemon) ListAgentProfiles(ctx context.Context, repoRoot string, includeDisabled bool) ([]ports.AgentProfile, error) {
	params := map[string]any{"include_disabled": includeDisabled}
	if repoRoot != "" {
		params["repo_root"] = repoRoot
	}
	var out struct {
		Profiles []wireAgentProfile `json:"profiles"`
	}
	if err := d.current().Call(ctx, "agent.profile.list", params, &out); err != nil {
		return nil, err
	}
	res := make([]ports.AgentProfile, 0, len(out.Profiles))
	for _, p := range out.Profiles {
		res = append(res, p.toPort())
	}
	return res, nil
}

// CreateAgentProfile calls `agent.profile.create` (API §5.61).
func (d *Daemon) CreateAgentProfile(ctx context.Context, req ports.AgentProfileCreate) (ports.AgentProfile, error) {
	params := map[string]any{
		wireFieldScope: req.Scope,
		"name":         req.Name,
		"mode":         req.Mode,
		"description":  req.Description,
		"local_only":   req.LocalOnly,
	}
	if req.RepoRoot != "" {
		params["repo_root"] = req.RepoRoot
	}
	if req.Runtime != "" {
		params["runtime"] = req.Runtime
	}
	if req.ACPAgent != "" {
		params["acp_agent"] = req.ACPAgent
	}
	if req.Model != "" {
		params["model"] = req.Model
	}
	if req.ModelClass != "" {
		params["model_class"] = req.ModelClass
	}
	if len(req.FallbackModels) > 0 {
		params["fallback_models"] = req.FallbackModels
	}
	if req.PermissionMode != "" {
		params["permission_mode"] = req.PermissionMode
	}
	if req.Isolation != "" {
		params["isolation"] = req.Isolation
	}
	if len(req.Tools) > 0 {
		params["tools"] = req.Tools
	}
	if req.SystemPrompt != "" {
		params["system_prompt"] = req.SystemPrompt
	}
	var out struct {
		Profile wireAgentProfile `json:"profile"`
	}
	if err := d.current().Call(ctx, "agent.profile.create", params, &out); err != nil {
		return ports.AgentProfile{}, err
	}
	return out.Profile.toPort(), nil
}

// SetAgentProfileEnabled calls `agent.profile.set_enabled` (API §5.61).
func (d *Daemon) SetAgentProfileEnabled(ctx context.Context, id string, enabled bool) (ports.AgentProfile, error) {
	var out struct {
		Profile wireAgentProfile `json:"profile"`
	}
	if err := d.current().Call(ctx, "agent.profile.set_enabled", map[string]any{"id": id, wireFieldEnabled: enabled}, &out); err != nil {
		return ports.AgentProfile{}, err
	}
	return out.Profile.toPort(), nil
}

// DeleteAgentProfile calls `agent.profile.delete` (API §5.61).
func (d *Daemon) DeleteAgentProfile(ctx context.Context, id string) (bool, error) {
	var out struct {
		Deleted bool `json:"deleted"`
	}
	if err := d.current().Call(ctx, "agent.profile.delete", map[string]any{"id": id}, &out); err != nil {
		return false, err
	}
	return out.Deleted, nil
}

// ImportAgentProfiles calls `agent.profile.import` (API §5.61).
func (d *Daemon) ImportAgentProfiles(ctx context.Context, sourcePath, scope, repoRoot string) (ports.AgentProfileImportResult, error) {
	params := map[string]any{"source_path": sourcePath, wireFieldScope: scope}
	if repoRoot != "" {
		params["repo_root"] = repoRoot
	}
	var out struct {
		Imported []wireAgentProfile `json:"imported"`
		Warnings []string           `json:"warnings"`
	}
	if err := d.current().Call(ctx, "agent.profile.import", params, &out); err != nil {
		return ports.AgentProfileImportResult{}, err
	}
	res := ports.AgentProfileImportResult{
		Imported: make([]ports.AgentProfile, 0, len(out.Imported)),
		Warnings: out.Warnings,
	}
	for _, p := range out.Imported {
		res.Imported = append(res.Imported, p.toPort())
	}
	return res, nil
}

// SetThreadAgentProfile updates a thread's active declarative agent profile (`thread.update`).
func (d *Daemon) SetThreadAgentProfile(ctx context.Context, threadID, profileName string) error {
	var ignored map[string]any
	return d.current().Call(ctx, "thread.update", map[string]any{
		paramThreadID:   threadID,
		"agent_profile": profileName,
	}, &ignored)
}

type wireHookView struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Scope          string `json:"scope"`
	RepoRoot       string `json:"repo_root"`
	AgentName      string `json:"agent_name"`
	FilePath       string `json:"file_path"`
	Event          string `json:"event"`
	Matcher        string `json:"matcher"`
	HandlerType    string `json:"handler_type"`
	Command        string `json:"command"`
	PromptTemplate string `json:"prompt_template"`
	Model          string `json:"model"`
	ModelClass     string `json:"model_class"`
	LocalOnly      bool   `json:"local_only"`
	WasmPlugin     string `json:"wasm_plugin"`
	TimeoutMs      int    `json:"timeout_ms"`
	FailMode       string `json:"fail_mode"`
	SHA256         string `json:"sha256"`
	Enabled        bool   `json:"enabled"`
	TrustState     string `json:"trust_state"`
	TrustedSHA256  string `json:"trusted_sha256"`
}

func (w wireHookView) toPort() ports.HookView {
	return ports.HookView{
		ID:             w.ID,
		Name:           w.Name,
		Scope:          w.Scope,
		RepoRoot:       w.RepoRoot,
		AgentName:      w.AgentName,
		FilePath:       w.FilePath,
		Event:          w.Event,
		Matcher:        w.Matcher,
		HandlerType:    w.HandlerType,
		Command:        w.Command,
		PromptTemplate: w.PromptTemplate,
		Model:          w.Model,
		ModelClass:     w.ModelClass,
		LocalOnly:      w.LocalOnly,
		WasmPlugin:     w.WasmPlugin,
		TimeoutMs:      w.TimeoutMs,
		FailMode:       w.FailMode,
		SHA256:         w.SHA256,
		Enabled:        w.Enabled,
		TrustState:     w.TrustState,
		TrustedSHA256:  w.TrustedSHA256,
	}
}

// ListHooks calls `hook.list` (API §5.62).
func (d *Daemon) ListHooks(ctx context.Context, repoRoot string, includeDisabled bool) ([]ports.HookView, error) {
	params := map[string]any{"include_disabled": includeDisabled}
	if repoRoot != "" {
		params["repo_root"] = repoRoot
	}
	var out struct {
		Hooks []wireHookView `json:"hooks"`
	}
	if err := d.current().Call(ctx, "hook.list", params, &out); err != nil {
		return nil, err
	}
	res := make([]ports.HookView, 0, len(out.Hooks))
	for _, h := range out.Hooks {
		res = append(res, h.toPort())
	}
	return res, nil
}

// CreateHook calls `hook.create` (API §5.62).
func (d *Daemon) CreateHook(ctx context.Context, req ports.HookCreate) (ports.HookView, error) {
	params := map[string]any{
		wireFieldScope: req.Scope,
		"name":         req.Name,
		"event":        req.Event,
		"matcher":      req.Matcher,
		"handler_type": req.HandlerType,
		"local_only":   req.LocalOnly,
	}
	if req.RepoRoot != "" {
		params["repo_root"] = req.RepoRoot
	}
	if req.Command != "" {
		params["command"] = req.Command
	}
	if req.PromptTemplate != "" {
		params["prompt_template"] = req.PromptTemplate
	}
	if req.Model != "" {
		params["model"] = req.Model
	}
	if req.ModelClass != "" {
		params["model_class"] = req.ModelClass
	}
	if req.WasmPlugin != "" {
		params["wasm_plugin"] = req.WasmPlugin
	}
	if req.TimeoutMs > 0 {
		params["timeout_ms"] = req.TimeoutMs
	}
	if req.FailMode != "" {
		params["fail_mode"] = req.FailMode
	}
	var out struct {
		Hook wireHookView `json:"hook"`
	}
	if err := d.current().Call(ctx, "hook.create", params, &out); err != nil {
		return ports.HookView{}, err
	}
	return out.Hook.toPort(), nil
}

// SetHookEnabled calls `hook.set_enabled` (API §5.62).
func (d *Daemon) SetHookEnabled(ctx context.Context, id string, enabled bool) (ports.HookView, error) {
	var out struct {
		Hook wireHookView `json:"hook"`
	}
	if err := d.current().Call(ctx, "hook.set_enabled", map[string]any{"id": id, wireFieldEnabled: enabled}, &out); err != nil {
		return ports.HookView{}, err
	}
	return out.Hook.toPort(), nil
}

// TrustHook calls `hook.trust` with expectedSHA256 (API §5.62).
func (d *Daemon) TrustHook(ctx context.Context, id, expectedSHA256 string) (ports.HookView, error) {
	var out struct {
		Hook wireHookView `json:"hook"`
	}
	if err := d.current().Call(ctx, "hook.trust", map[string]any{"id": id, "expected_sha256": expectedSHA256}, &out); err != nil {
		return ports.HookView{}, err
	}
	return out.Hook.toPort(), nil
}

// TestHook calls `hook.test` dry-run (API §5.62).
func (d *Daemon) TestHook(ctx context.Context, id, tool, threadID, cwd string) (ports.HookTestResult, error) {
	sample := map[string]any{}
	if tool != "" {
		sample["tool"] = tool
	}
	if threadID != "" {
		sample[paramThreadID] = threadID
	}
	if cwd != "" {
		sample["cwd"] = cwd
	}
	var out struct {
		Decision       string `json:"decision"`
		Reason         string `json:"reason"`
		SystemMessage  string `json:"system_message"`
		ExitCode       int    `json:"exit_code"`
		DurationMs     int64  `json:"duration_ms"`
		Blocked        bool   `json:"blocked"`
		StdoutRedacted string `json:"stdout_redacted"`
		StderrRedacted string `json:"stderr_redacted"`
	}
	if err := d.current().Call(ctx, "hook.test", map[string]any{"id": id, "sample_payload": sample}, &out); err != nil {
		return ports.HookTestResult{}, err
	}
	return ports.HookTestResult{
		Decision:       out.Decision,
		Reason:         out.Reason,
		SystemMessage:  out.SystemMessage,
		ExitCode:       out.ExitCode,
		DurationMs:     out.DurationMs,
		Blocked:        out.Blocked,
		StdoutRedacted: out.StdoutRedacted,
		StderrRedacted: out.StderrRedacted,
	}, nil
}

// DeleteHook calls `hook.delete` (API §5.62).
func (d *Daemon) DeleteHook(ctx context.Context, id string) (bool, error) {
	var out struct {
		Deleted bool `json:"deleted"`
	}
	if err := d.current().Call(ctx, "hook.delete", map[string]any{"id": id}, &out); err != nil {
		return false, err
	}
	return out.Deleted, nil
}
