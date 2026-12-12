package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	hooksdomain "github.com/ecrespo/umbral/internal/hooks/domain"
	hooksports "github.com/ecrespo/umbral/internal/hooks/ports"
)

const capabilityHooks = "hooks"

func hasHooks(cfg Config) bool { return cfg.Hooks != nil }

func hooksSvc(c *conn) (hooksports.Service, error) {
	if c.server.cfg.Hooks == nil {
		return nil, fmt.Errorf("%w: hook.*", ErrNotImplemented)
	}
	return c.server.cfg.Hooks, nil
}

func hookMethods() map[string]method {
	return map[string]method{
		"hook.list":        {handle: handleHookList, kinds: treeClients, params: hookListParams{}, result: hookListResult{}},
		"hook.get":         {handle: handleHookGet, kinds: treeClients, params: hookIDParams{}, result: hookResult{}},
		"hook.create":      {handle: handleHookCreate, userOnly: true, kinds: treeClients, params: hookCreateParams{}, result: hookResult{}},
		"hook.update":      {handle: handleHookUpdate, userOnly: true, kinds: treeClients, params: hookUpdateParams{}, result: hookResult{}},
		"hook.set_enabled": {handle: handleHookSetEnabled, userOnly: true, kinds: treeClients, params: hookSetEnabledParams{}, result: hookResult{}},
		"hook.trust":       {handle: handleHookTrust, userOnly: true, kinds: treeClients, params: hookTrustParams{}, result: hookResult{}},
		"hook.test":        {handle: handleHookTest, kinds: treeClients, params: hookTestParams{}, result: hookTestResult{}},
		"hook.delete":      {handle: handleHookDelete, userOnly: true, kinds: treeClients, params: hookIDParams{}, result: hookDeleteResult{}},
		"hook.import":      {handle: handleHookImport, userOnly: true, kinds: treeClients, params: hookImportParams{}, result: hookImportResult{}},
	}
}

// HookView is API Spec §5.62's declarative lifecycle hook view with SHA-256 trust state.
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
	LocalOnly      bool   `json:"local_only,omitempty"`
	WasmPlugin     string `json:"wasm_plugin,omitempty"`
	TimeoutMs      int    `json:"timeout_ms"`
	FailMode       string `json:"fail_mode"`
	SHA256         string `json:"sha256"`
	Enabled        bool   `json:"enabled"`
	TrustState     string `json:"trust_state"`
	TrustedSHA256  string `json:"trusted_sha256,omitempty"`
	TrustedAt      int64  `json:"trusted_at,omitempty"`
	CreatedAt      int64  `json:"created_at"`
	UpdatedAt      int64  `json:"updated_at"`
}

func toWireHookView(v hooksdomain.HookView) HookView {
	return HookView{
		ID:             v.ID,
		Name:           v.Name,
		Scope:          string(v.Scope),
		RepoRoot:       v.RepoRoot,
		AgentName:      v.AgentName,
		FilePath:       v.FilePath,
		Event:          string(v.Event),
		Matcher:        v.Matcher,
		HandlerType:    string(v.HandlerType),
		Command:        v.Command,
		PromptTemplate: v.PromptTemplate,
		Model:          v.Model,
		ModelClass:     v.ModelClass,
		LocalOnly:      v.LocalOnly,
		WasmPlugin:     v.WasmPlugin,
		TimeoutMs:      v.TimeoutMs,
		FailMode:       string(v.FailMode),
		SHA256:         v.SHA256,
		Enabled:        v.Enabled,
		TrustState:     string(v.TrustState),
		TrustedSHA256:  v.TrustedSHA256,
		TrustedAt:      v.TrustedAt,
		CreatedAt:      v.CreatedAt,
		UpdatedAt:      v.UpdatedAt,
	}
}

type hookIDParams struct {
	ID string `json:"id"`
}

type hookResult struct {
	Hook HookView `json:"hook"`
}

type hookListParams struct {
	RepoRoot        string `json:"repo_root" api:"optional"`
	Event           string `json:"event" api:"optional"`
	AgentName       string `json:"agent_name" api:"optional"`
	IncludeDisabled bool   `json:"include_disabled" api:"optional"`
}

type hookListResult struct {
	Hooks []HookView `json:"hooks"`
}

func handleHookList(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := hooksSvc(c)
	if err != nil {
		return nil, err
	}
	var p hookListParams
	if len(raw) > 0 && string(raw) != jsonNull {
		if err := decode(raw, &p, "hook.list"); err != nil {
			return nil, err
		}
	}
	list, err := svc.List(ctx, hooksdomain.ListFilter{
		RepoRoot:        p.RepoRoot,
		Event:           hooksdomain.Event(strings.TrimSpace(p.Event)),
		AgentName:       p.AgentName,
		IncludeDisabled: p.IncludeDisabled,
	})
	if err != nil {
		return nil, err
	}
	out := make([]HookView, 0, len(list))
	for _, item := range list {
		out = append(out, toWireHookView(item))
	}
	return hookListResult{Hooks: out}, nil
}

func handleHookGet(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := hooksSvc(c)
	if err != nil {
		return nil, err
	}
	var p hookIDParams
	if err := decode(raw, &p, "hook.get"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	v, err := svc.Get(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	return hookResult{Hook: toWireHookView(v)}, nil
}

type hookCreateParams struct {
	Scope          string `json:"scope"`
	RepoRoot       string `json:"repo_root" api:"optional"`
	AgentName      string `json:"agent_name" api:"optional"`
	Name           string `json:"name"`
	Event          string `json:"event"`
	Matcher        string `json:"matcher" api:"optional"`
	HandlerType    string `json:"handler_type"`
	Command        string `json:"command" api:"optional"`
	PromptTemplate string `json:"prompt_template" api:"optional"`
	Model          string `json:"model" api:"optional"`
	ModelClass     string `json:"model_class" api:"optional"`
	LocalOnly      bool   `json:"local_only" api:"optional"`
	WasmPlugin     string `json:"wasm_plugin" api:"optional"`
	TimeoutMs      int    `json:"timeout_ms" api:"optional"`
	FailMode       string `json:"fail_mode" api:"optional"`
}

func handleHookCreate(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := hooksSvc(c)
	if err != nil {
		return nil, err
	}
	var p hookCreateParams
	if err := decode(raw, &p, "hook.create"); err != nil {
		return nil, err
	}
	v, err := svc.Create(ctx, hooksdomain.CreateParams{
		Scope:          hooksdomain.Scope(strings.TrimSpace(p.Scope)),
		RepoRoot:       p.RepoRoot,
		AgentName:      p.AgentName,
		Name:           p.Name,
		Event:          hooksdomain.Event(strings.TrimSpace(p.Event)),
		Matcher:        p.Matcher,
		HandlerType:    hooksdomain.HandlerType(strings.TrimSpace(p.HandlerType)),
		Command:        p.Command,
		PromptTemplate: p.PromptTemplate,
		Model:          p.Model,
		ModelClass:     p.ModelClass,
		LocalOnly:      p.LocalOnly,
		WasmPlugin:     p.WasmPlugin,
		TimeoutMs:      p.TimeoutMs,
		FailMode:       hooksdomain.FailMode(strings.TrimSpace(p.FailMode)),
	})
	if err != nil {
		return nil, err
	}
	return hookResult{Hook: toWireHookView(v)}, nil
}

type hookUpdateParams struct {
	ID             string  `json:"id"`
	Event          *string `json:"event" api:"optional"`
	Matcher        *string `json:"matcher" api:"optional"`
	HandlerType    *string `json:"handler_type" api:"optional"`
	Command        *string `json:"command" api:"optional"`
	PromptTemplate *string `json:"prompt_template" api:"optional"`
	Model          *string `json:"model" api:"optional"`
	ModelClass     *string `json:"model_class" api:"optional"`
	LocalOnly      *bool   `json:"local_only" api:"optional"`
	WasmPlugin     *string `json:"wasm_plugin" api:"optional"`
	TimeoutMs      *int    `json:"timeout_ms" api:"optional"`
	FailMode       *string `json:"fail_mode" api:"optional"`
}

func handleHookUpdate(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := hooksSvc(c)
	if err != nil {
		return nil, err
	}
	var p hookUpdateParams
	if err := decode(raw, &p, "hook.update"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	up := hooksdomain.UpdateParams{
		ID:             p.ID,
		Matcher:        p.Matcher,
		Command:        p.Command,
		PromptTemplate: p.PromptTemplate,
		Model:          p.Model,
		ModelClass:     p.ModelClass,
		LocalOnly:      p.LocalOnly,
		WasmPlugin:     p.WasmPlugin,
		TimeoutMs:      p.TimeoutMs,
	}
	if p.Event != nil {
		ev := hooksdomain.Event(strings.TrimSpace(*p.Event))
		up.Event = &ev
	}
	if p.HandlerType != nil {
		ht := hooksdomain.HandlerType(strings.TrimSpace(*p.HandlerType))
		up.HandlerType = &ht
	}
	if p.FailMode != nil {
		fm := hooksdomain.FailMode(strings.TrimSpace(*p.FailMode))
		up.FailMode = &fm
	}
	v, err := svc.Update(ctx, up)
	if err != nil {
		return nil, err
	}
	return hookResult{Hook: toWireHookView(v)}, nil
}

type hookSetEnabledParams struct {
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

func handleHookSetEnabled(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := hooksSvc(c)
	if err != nil {
		return nil, err
	}
	var p hookSetEnabledParams
	if err := decode(raw, &p, "hook.set_enabled"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	v, err := svc.SetEnabled(ctx, p.ID, p.Enabled)
	if err != nil {
		return nil, err
	}
	return hookResult{Hook: toWireHookView(v)}, nil
}

type hookTrustParams struct {
	ID             string `json:"id"`
	ExpectedSHA256 string `json:"expected_sha256"`
}

func handleHookTrust(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := hooksSvc(c)
	if err != nil {
		return nil, err
	}
	var p hookTrustParams
	if err := decode(raw, &p, "hook.trust"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	if strings.TrimSpace(p.ExpectedSHA256) == "" {
		return nil, ValidationError("expected_sha256 is required", ErrorField{Field: "expected_sha256", Issue: requiredTag})
	}
	v, err := svc.Trust(ctx, p.ID, p.ExpectedSHA256)
	if err != nil {
		return nil, err
	}
	return hookResult{Hook: toWireHookView(v)}, nil
}

type hookSamplePayload struct {
	Event        string          `json:"event" api:"optional"`
	ThreadID     string          `json:"thread_id" api:"optional"`
	AgentProfile string          `json:"agent_profile" api:"optional"`
	Model        string          `json:"model" api:"optional"`
	Cwd          string          `json:"cwd" api:"optional"`
	WorktreePath string          `json:"worktree_path" api:"optional"`
	Tool         string          `json:"tool" api:"optional"`
	ToolInput    json.RawMessage `json:"tool_input,omitempty"`
	ToolOutput   string          `json:"tool_output" api:"optional"`
	UserPrompt   string          `json:"user_prompt" api:"optional"`
}

type hookTestParams struct {
	ID            string             `json:"id"`
	SamplePayload *hookSamplePayload `json:"sample_payload" api:"optional"`
}

type hookTestResult struct {
	Decision       string `json:"decision"`
	Reason         string `json:"reason,omitempty"`
	SystemMessage  string `json:"system_message,omitempty"`
	ExitCode       int    `json:"exit_code"`
	DurationMs     int64  `json:"duration_ms"`
	Blocked        bool   `json:"blocked"`
	StdoutRedacted string `json:"stdout_redacted,omitempty"`
	StderrRedacted string `json:"stderr_redacted,omitempty"`
}

func handleHookTest(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := hooksSvc(c)
	if err != nil {
		return nil, err
	}
	var p hookTestParams
	if err := decode(raw, &p, "hook.test"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	payload := hooksdomain.Payload{SchemaVersion: hooksdomain.SchemaVersion}
	if p.SamplePayload != nil {
		payload.Event = hooksdomain.Event(strings.TrimSpace(p.SamplePayload.Event))
		payload.ThreadID = p.SamplePayload.ThreadID
		payload.AgentProfile = p.SamplePayload.AgentProfile
		payload.Model = p.SamplePayload.Model
		payload.Cwd = p.SamplePayload.Cwd
		payload.WorktreePath = p.SamplePayload.WorktreePath
		payload.Tool = p.SamplePayload.Tool
		payload.ToolInput = p.SamplePayload.ToolInput
		payload.ToolOutput = p.SamplePayload.ToolOutput
		payload.UserPrompt = p.SamplePayload.UserPrompt
	}
	res, err := svc.TestHook(ctx, p.ID, payload)
	if err != nil {
		return nil, err
	}
	return hookTestResult{
		Decision:       string(res.Decision),
		Reason:         res.Reason,
		SystemMessage:  res.SystemMessage,
		ExitCode:       res.ExitCode,
		DurationMs:     res.DurationMs,
		Blocked:        res.Blocked,
		StdoutRedacted: res.StdoutRedacted,
		StderrRedacted: res.StderrRedacted,
	}, nil
}

type hookDeleteResult struct {
	Deleted bool `json:"deleted"`
}

func handleHookDelete(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := hooksSvc(c)
	if err != nil {
		return nil, err
	}
	var p hookIDParams
	if err := decode(raw, &p, "hook.delete"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	deleted, err := svc.Delete(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	return hookDeleteResult{Deleted: deleted}, nil
}

type hookImportParams struct {
	SourcePath string `json:"source_path"`
	RepoRoot   string `json:"repo_root"`
}

type hookImportResult struct {
	Imported []HookView `json:"imported"`
	Warnings []string   `json:"warnings"`
}

func handleHookImport(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := hooksSvc(c)
	if err != nil {
		return nil, err
	}
	var p hookImportParams
	if err := decode(raw, &p, "hook.import"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.SourcePath) == "" {
		return nil, ValidationError("source_path is required", ErrorField{Field: "source_path", Issue: requiredTag})
	}
	if strings.TrimSpace(p.RepoRoot) == "" {
		return nil, ValidationError("repo_root is required", ErrorField{Field: "repo_root", Issue: requiredTag})
	}
	res, err := svc.Import(ctx, hooksdomain.ImportParams{
		SourcePath: p.SourcePath,
		RepoRoot:   p.RepoRoot,
	})
	if err != nil {
		return nil, err
	}
	imported := make([]HookView, 0, len(res.Imported))
	for _, item := range res.Imported {
		imported = append(imported, toWireHookView(item))
	}
	warnings := res.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return hookImportResult{Imported: imported, Warnings: warnings}, nil
}

type hookChangedPayload struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Scope      string `json:"scope"`
	Action     string `json:"action"`
	TrustState string `json:"trust_state"`
}

type hookExecutedPayload struct {
	HookID     string `json:"hook_id"`
	Name       string `json:"name"`
	Event      string `json:"event"`
	ThreadID   string `json:"thread_id"`
	Decision   string `json:"decision"`
	DurationMs int64  `json:"duration_ms"`
	Blocked    bool   `json:"blocked"`
}

func hooksDomainError(err error) (int, string, bool) {
	switch {
	case errors.Is(err, hooksdomain.ErrNotFound):
		return codeNotFound, domainNotFound, true
	case errors.Is(err, hooksdomain.ErrValidation):
		return codeValidationError, domainValidationError, true
	case errors.Is(err, hooksdomain.ErrConflict):
		return codeConflict, domainConflict, true
	case errors.Is(err, hooksdomain.ErrUntrusted):
		return codePermissionDenied, domainPermissionDenied, true
	default:
		return 0, "", false
	}
}
