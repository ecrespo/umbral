package desktop

import (
	"context"
	"strings"
)

const (
	paramScope     = "scope"
	paramEnabled   = "enabled"
	paramLocalOnly = "local_only"
)

// AgentProfileView is one declarative agent/subagent profile (API §5.61, REQ-DSK-017).
type AgentProfileView struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Scope           string   `json:"scope"`
	RepoRoot        string   `json:"repo_root,omitempty"`
	FilePath        string   `json:"file_path,omitempty"`
	Mode            string   `json:"mode"`
	Runtime         string   `json:"runtime"`
	ACPAgent        string   `json:"acp_agent,omitempty"`
	Description     string   `json:"description"`
	Model           string   `json:"model,omitempty"`
	ModelClass      string   `json:"model_class,omitempty"`
	FallbackModels  []string `json:"fallback_models,omitempty"`
	LocalOnly       bool     `json:"local_only"`
	ReasoningEffort string   `json:"reasoning_effort,omitempty"`
	PermissionMode  string   `json:"permission_mode,omitempty"`
	Isolation       string   `json:"isolation"`
	Tools           []string `json:"tools,omitempty"`
	DisallowedTools []string `json:"disallowed_tools,omitempty"`
	Skills          []string `json:"skills,omitempty"`
	MCPServers      []string `json:"mcp_servers,omitempty"`
	MaxSteps        int      `json:"max_steps,omitempty"`
	BudgetTokens    int64    `json:"budget_tokens,omitempty"`
	SystemPrompt    string   `json:"system_prompt,omitempty"`
	SHA256          string   `json:"sha256,omitempty"`
	Enabled         bool     `json:"enabled"`
}

// AgentProfileCreateParams configures creating a declarative agent/subagent profile.
type AgentProfileCreateParams struct {
	Scope           string
	RepoRoot        string
	Name            string
	Mode            string
	Runtime         string
	ACPAgent        string
	Description     string
	Model           string
	ModelClass      string
	FallbackModels  []string
	LocalOnly       bool
	ReasoningEffort string
	PermissionMode  string
	Isolation       string
	Tools           []string
	DisallowedTools []string
	Skills          []string
	MCPServers      []string
	MaxSteps        int
	BudgetTokens    int64
	SystemPrompt    string
}

// AgentProfileUpdateParams configures updating an existing user/project profile.
type AgentProfileUpdateParams struct {
	ID              string
	Mode            string
	Runtime         string
	ACPAgent        string
	Description     string
	Model           string
	ModelClass      string
	FallbackModels  []string
	LocalOnly       bool
	ReasoningEffort string
	PermissionMode  string
	Isolation       string
	Tools           []string
	SystemPrompt    string
}

// AgentProfileImportResult reports profiles imported from a foreign directory.
type AgentProfileImportResult struct {
	Imported []AgentProfileView `json:"imported"`
	Warnings []string           `json:"warnings"`
}

// HookView is one declarative lifecycle hook with its SHA-256 trust state (API §5.62, REQ-DSK-017).
type HookView struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Scope          string `json:"scope"`
	RepoRoot       string `json:"repo_root,omitempty"`
	AgentName      string `json:"agent_name,omitempty"`
	FilePath       string `json:"file_path,omitempty"`
	Event          string `json:"event"`
	Matcher        string `json:"matcher"`
	HandlerType    string `json:"handler_type"`
	Command        string `json:"command,omitempty"`
	PromptTemplate string `json:"prompt_template,omitempty"`
	Model          string `json:"model,omitempty"`
	ModelClass     string `json:"model_class,omitempty"`
	LocalOnly      bool   `json:"local_only"`
	WasmPlugin     string `json:"wasm_plugin,omitempty"`
	TimeoutMs      int    `json:"timeout_ms,omitempty"`
	FailMode       string `json:"fail_mode,omitempty"`
	SHA256         string `json:"sha256"`
	Enabled        bool   `json:"enabled"`
	TrustState     string `json:"trust_state"`
	TrustedSHA256  string `json:"trusted_sha256,omitempty"`
}

// HookCreateParams configures creating a declarative hook.
type HookCreateParams struct {
	Scope          string
	RepoRoot       string
	Name           string
	Event          string
	Matcher        string
	HandlerType    string
	Command        string
	PromptTemplate string
	Model          string
	ModelClass     string
	LocalOnly      bool
	WasmPlugin     string
	TimeoutMs      int
	FailMode       string
}

// HookTestResultView is `hook.test`'s dry-run response.
type HookTestResultView struct {
	Decision       string `json:"decision"`
	Reason         string `json:"reason,omitempty"`
	SystemMessage  string `json:"system_message,omitempty"`
	ExitCode       int    `json:"exit_code"`
	DurationMs     int64  `json:"duration_ms"`
	Blocked        bool   `json:"blocked"`
	StdoutRedacted string `json:"stdout_redacted,omitempty"`
	StderrRedacted string `json:"stderr_redacted,omitempty"`
}

func sanitizeAgentProfile(p *AgentProfileView) {
	p.ID = printable(p.ID)
	p.Name = printable(p.Name)
	p.Scope = printable(p.Scope)
	p.RepoRoot = printable(p.RepoRoot)
	p.FilePath = printable(p.FilePath)
	p.Mode = printable(p.Mode)
	p.Runtime = printable(p.Runtime)
	p.ACPAgent = printable(p.ACPAgent)
	p.Description = printable(p.Description)
	p.Model = printable(p.Model)
	p.ModelClass = printable(p.ModelClass)
	p.ReasoningEffort = printable(p.ReasoningEffort)
	p.PermissionMode = printable(p.PermissionMode)
	p.Isolation = printable(p.Isolation)
	p.SHA256 = printable(p.SHA256)
	for i := range p.FallbackModels {
		p.FallbackModels[i] = printable(p.FallbackModels[i])
	}
	for i := range p.Tools {
		p.Tools[i] = printable(p.Tools[i])
	}
	for i := range p.DisallowedTools {
		p.DisallowedTools[i] = printable(p.DisallowedTools[i])
	}
}

func sanitizeHookView(h *HookView) {
	h.ID = printable(h.ID)
	h.Name = printable(h.Name)
	h.Scope = printable(h.Scope)
	h.RepoRoot = printable(h.RepoRoot)
	h.AgentName = printable(h.AgentName)
	h.FilePath = printable(h.FilePath)
	h.Event = printable(h.Event)
	h.Matcher = printable(h.Matcher)
	h.HandlerType = printable(h.HandlerType)
	h.Command = printable(h.Command)
	h.Model = printable(h.Model)
	h.ModelClass = printable(h.ModelClass)
	h.WasmPlugin = printable(h.WasmPlugin)
	h.FailMode = printable(h.FailMode)
	h.SHA256 = printable(h.SHA256)
	h.TrustState = printable(h.TrustState)
	h.TrustedSHA256 = printable(h.TrustedSHA256)
}

// SetThreadAgentProfile updates a thread's active agent profile (`thread.update`, API §5.22).
func (b *Bridge) SetThreadAgentProfile(threadID, profileName string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.current().Call(ctx, "thread.update", map[string]any{
		paramThreadID:   threadID,
		"agent_profile": strings.TrimSpace(profileName),
	}, nil)
}

// AgentProfileList lists declarative agent/subagent profiles (`agent.profile.list`, API §5.61).
func (b *Bridge) AgentProfileList(repoRoot string, includeDisabled bool) ([]AgentProfileView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{"include_disabled": includeDisabled}
	if repoRoot != "" {
		params["repo_root"] = repoRoot
	}
	var out struct {
		Profiles []AgentProfileView `json:"profiles"`
	}
	if err := b.current().Call(ctx, "agent.profile.list", params, &out); err != nil {
		return nil, err
	}
	for i := range out.Profiles {
		sanitizeAgentProfile(&out.Profiles[i])
	}
	return out.Profiles, nil
}

// AgentProfileGet returns a single agent profile by ID or name (`agent.profile.get`, API §5.61).
func (b *Bridge) AgentProfileGet(id string) (AgentProfileView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Profile AgentProfileView `json:"profile"`
	}
	if err := b.current().Call(ctx, "agent.profile.get", map[string]any{"id": id}, &out); err != nil {
		return AgentProfileView{}, err
	}
	sanitizeAgentProfile(&out.Profile)
	return out.Profile, nil
}

// AgentProfileCreate creates a new declarative agent/subagent profile (`agent.profile.create`, API §5.61).
func (b *Bridge) AgentProfileCreate(p AgentProfileCreateParams) (AgentProfileView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{
		paramScope:       p.Scope,
		paramName:        strings.TrimSpace(p.Name),
		"mode":           p.Mode,
		paramDescription: strings.TrimSpace(p.Description),
		paramLocalOnly:   p.LocalOnly,
	}
	if p.RepoRoot != "" {
		params["repo_root"] = p.RepoRoot
	}
	if p.Runtime != "" {
		params["runtime"] = p.Runtime
	}
	if p.ACPAgent != "" {
		params["acp_agent"] = p.ACPAgent
	}
	if p.Model != "" {
		params["model"] = p.Model
	}
	if p.ModelClass != "" {
		params["model_class"] = p.ModelClass
	}
	if len(p.FallbackModels) > 0 {
		params["fallback_models"] = p.FallbackModels
	}
	if p.ReasoningEffort != "" {
		params["reasoning_effort"] = p.ReasoningEffort
	}
	if p.PermissionMode != "" {
		params["permission_mode"] = p.PermissionMode
	}
	if p.Isolation != "" {
		params["isolation"] = p.Isolation
	}
	if len(p.Tools) > 0 {
		params["tools"] = p.Tools
	}
	if len(p.DisallowedTools) > 0 {
		params["disallowed_tools"] = p.DisallowedTools
	}
	if len(p.Skills) > 0 {
		params["skills"] = p.Skills
	}
	if len(p.MCPServers) > 0 {
		params["mcp_servers"] = p.MCPServers
	}
	if p.MaxSteps > 0 {
		params["max_steps"] = p.MaxSteps
	}
	if p.BudgetTokens > 0 {
		params["budget_tokens"] = p.BudgetTokens
	}
	if p.SystemPrompt != "" {
		params["system_prompt"] = p.SystemPrompt
	}
	var out struct {
		Profile AgentProfileView `json:"profile"`
	}
	if err := b.current().Call(ctx, "agent.profile.create", params, &out); err != nil {
		return AgentProfileView{}, err
	}
	sanitizeAgentProfile(&out.Profile)
	return out.Profile, nil
}

// AgentProfileUpdate updates a user or project agent profile (`agent.profile.update`, API §5.61).
func (b *Bridge) AgentProfileUpdate(p AgentProfileUpdateParams) (AgentProfileView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{
		"id":             p.ID,
		paramLocalOnly:   p.LocalOnly,
		paramDescription: strings.TrimSpace(p.Description),
	}
	if p.Mode != "" {
		params["mode"] = p.Mode
	}
	if p.Runtime != "" {
		params["runtime"] = p.Runtime
	}
	if p.ACPAgent != "" {
		params["acp_agent"] = p.ACPAgent
	}
	if p.Model != "" {
		params["model"] = p.Model
	}
	if p.ModelClass != "" {
		params["model_class"] = p.ModelClass
	}
	if len(p.FallbackModels) > 0 {
		params["fallback_models"] = p.FallbackModels
	}
	if p.ReasoningEffort != "" {
		params["reasoning_effort"] = p.ReasoningEffort
	}
	if p.PermissionMode != "" {
		params["permission_mode"] = p.PermissionMode
	}
	if p.Isolation != "" {
		params["isolation"] = p.Isolation
	}
	if len(p.Tools) > 0 {
		params["tools"] = p.Tools
	}
	if p.SystemPrompt != "" {
		params["system_prompt"] = p.SystemPrompt
	}
	var out struct {
		Profile AgentProfileView `json:"profile"`
	}
	if err := b.current().Call(ctx, "agent.profile.update", params, &out); err != nil {
		return AgentProfileView{}, err
	}
	sanitizeAgentProfile(&out.Profile)
	return out.Profile, nil
}

// AgentProfileSetEnabled toggles an agent profile (`agent.profile.set_enabled`, API §5.61).
func (b *Bridge) AgentProfileSetEnabled(id string, enabled bool) (AgentProfileView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Profile AgentProfileView `json:"profile"`
	}
	if err := b.current().Call(ctx, "agent.profile.set_enabled", map[string]any{"id": id, paramEnabled: enabled}, &out); err != nil {
		return AgentProfileView{}, err
	}
	sanitizeAgentProfile(&out.Profile)
	return out.Profile, nil
}

// AgentProfileDelete removes a user or project agent profile (`agent.profile.delete`, API §5.61).
func (b *Bridge) AgentProfileDelete(id string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Deleted bool `json:"deleted"`
	}
	if err := b.current().Call(ctx, "agent.profile.delete", map[string]any{"id": id}, &out); err != nil {
		return false, err
	}
	return out.Deleted, nil
}

// AgentProfileImport imports foreign agent profiles (`agent.profile.import`, API §5.61).
func (b *Bridge) AgentProfileImport(sourcePath, scope, repoRoot string) (AgentProfileImportResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{"source_path": sourcePath, paramScope: scope}
	if repoRoot != "" {
		params["repo_root"] = repoRoot
	}
	var out AgentProfileImportResult
	if err := b.current().Call(ctx, "agent.profile.import", params, &out); err != nil {
		return AgentProfileImportResult{}, err
	}
	for i := range out.Imported {
		sanitizeAgentProfile(&out.Imported[i])
	}
	for i := range out.Warnings {
		out.Warnings[i] = printable(out.Warnings[i])
	}
	return out, nil
}

// HookList lists declarative lifecycle hooks with trust state (`hook.list`, API §5.62).
func (b *Bridge) HookList(repoRoot string, includeDisabled bool) ([]HookView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{"include_disabled": includeDisabled}
	if repoRoot != "" {
		params["repo_root"] = repoRoot
	}
	var out struct {
		Hooks []HookView `json:"hooks"`
	}
	if err := b.current().Call(ctx, "hook.list", params, &out); err != nil {
		return nil, err
	}
	for i := range out.Hooks {
		sanitizeHookView(&out.Hooks[i])
	}
	return out.Hooks, nil
}

// HookCreate creates a declarative lifecycle hook (`hook.create`, API §5.62).
func (b *Bridge) HookCreate(p HookCreateParams) (HookView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{
		paramScope:     p.Scope,
		paramName:      strings.TrimSpace(p.Name),
		"event":        p.Event,
		"matcher":      p.Matcher,
		"handler_type": p.HandlerType,
		paramLocalOnly: p.LocalOnly,
	}
	if p.RepoRoot != "" {
		params["repo_root"] = p.RepoRoot
	}
	if p.Command != "" {
		params["command"] = p.Command
	}
	if p.PromptTemplate != "" {
		params["prompt_template"] = p.PromptTemplate
	}
	if p.Model != "" {
		params["model"] = p.Model
	}
	if p.ModelClass != "" {
		params["model_class"] = p.ModelClass
	}
	if p.WasmPlugin != "" {
		params["wasm_plugin"] = p.WasmPlugin
	}
	if p.TimeoutMs > 0 {
		params["timeout_ms"] = p.TimeoutMs
	}
	if p.FailMode != "" {
		params["fail_mode"] = p.FailMode
	}
	var out struct {
		Hook HookView `json:"hook"`
	}
	if err := b.current().Call(ctx, "hook.create", params, &out); err != nil {
		return HookView{}, err
	}
	sanitizeHookView(&out.Hook)
	return out.Hook, nil
}

// HookSetEnabled enables or disables a hook (`hook.set_enabled`, API §5.62).
func (b *Bridge) HookSetEnabled(id string, enabled bool) (HookView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Hook HookView `json:"hook"`
	}
	if err := b.current().Call(ctx, "hook.set_enabled", map[string]any{"id": id, paramEnabled: enabled}, &out); err != nil {
		return HookView{}, err
	}
	sanitizeHookView(&out.Hook)
	return out.Hook, nil
}

// HookTrust pins a project hook's exact SHA-256 digest (`hook.trust`, API §5.62).
func (b *Bridge) HookTrust(id, expectedSHA256 string) (HookView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Hook HookView `json:"hook"`
	}
	if err := b.current().Call(ctx, "hook.trust", map[string]any{"id": id, "expected_sha256": expectedSHA256}, &out); err != nil {
		return HookView{}, err
	}
	sanitizeHookView(&out.Hook)
	return out.Hook, nil
}

// HookTest runs a dry-run hook invocation (`hook.test`, API §5.62).
func (b *Bridge) HookTest(id, tool, threadID, cwd string) (HookTestResultView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	sample := map[string]any{}
	if tool != "" {
		sample["tool"] = tool
	}
	if threadID != "" {
		sample["thread_id"] = threadID
	}
	if cwd != "" {
		sample["cwd"] = cwd
	}
	var out HookTestResultView
	if err := b.current().Call(ctx, "hook.test", map[string]any{"id": id, "sample_payload": sample}, &out); err != nil {
		return HookTestResultView{}, err
	}
	out.Decision = printable(out.Decision)
	out.Reason = printable(out.Reason)
	out.SystemMessage = printable(out.SystemMessage)
	out.StdoutRedacted = printable(out.StdoutRedacted)
	out.StderrRedacted = printable(out.StderrRedacted)
	return out, nil
}

// HookDelete deletes a hook (`hook.delete`, API §5.62).
func (b *Bridge) HookDelete(id string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Deleted bool `json:"deleted"`
	}
	if err := b.current().Call(ctx, "hook.delete", map[string]any{"id": id}, &out); err != nil {
		return false, err
	}
	return out.Deleted, nil
}
