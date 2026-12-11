package desktop

import (
	"context"
	"strings"
	"time"
)

const (
	paramPath        = "path"
	paramWorkspaceID = "workspace_id"
	paramThreadID    = "thread_id"
)

// ModelView is one discovered model entry returned by `model.list` (API Spec §5.26).
type ModelView struct {
	ID            string `json:"id"`
	Provider      string `json:"provider"`
	Local         bool   `json:"local"`
	Health        string `json:"health"`
	Reason        string `json:"reason"`
	ContextWindow int64  `json:"context_window"`
}

// McpAddParams configures a new untrusted MCP server registered via `mcp.server.add`.
type McpAddParams struct {
	Name      string
	Transport string
	Command   string
	Args      []string
	URL       string
}

// SkillView is one installed skill returned by `skill.list` (API Spec §5.42).
type SkillView struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Version     string `json:"version"`
	Origin      string `json:"origin,omitempty"`
	SHA256      string `json:"sha256"`
	Enabled     bool   `json:"enabled"`
}

// SkillManifestView is what `skill.inspect` returns prior to digest-pinned `skill.install`.
type SkillManifestView struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Version     string   `json:"version"`
	Files       []string `json:"files"`
	SizeBytes   int64    `json:"size_bytes"`
	SHA256      string   `json:"sha256"`
}

// Models returns every model discovered by the daemon (`model.list`, API §5.26).
func (b *Bridge) Models(refresh bool) ([]ModelView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Items []struct {
			ID       string  `json:"id"`
			Provider string  `json:"provider"`
			Local    bool    `json:"local"`
			Health   string  `json:"health"`
			Reason   *string `json:"reason"`
			Caps     struct {
				ContextWindow int64 `json:"context_window"`
			} `json:"caps"`
		} `json:"items"`
	}
	if err := b.current().Call(ctx, "model.list", map[string]any{"refresh": refresh}, &out); err != nil {
		return nil, err
	}
	res := make([]ModelView, 0, len(out.Items))
	for _, it := range out.Items {
		mv := ModelView{
			ID:            printable(it.ID),
			Provider:      printable(it.Provider),
			Local:         it.Local,
			Health:        printable(it.Health),
			ContextWindow: it.Caps.ContextWindow,
		}
		if it.Reason != nil {
			mv.Reason = printable(*it.Reason)
		}
		res = append(res, mv)
	}
	return res, nil
}

// DefaultModel resolves the daemon's primary routed model (`model.route`, API §5.40).
func (b *Bridge) DefaultModel() (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Candidates []struct {
			ModelID string `json:"model_id"`
			Kept    bool   `json:"kept"`
		} `json:"candidates"`
	}
	if err := b.current().Call(ctx, "model.route", map[string]any{"class": "code"}, &out); err != nil {
		return "", err
	}
	for _, c := range out.Candidates {
		if c.Kept && c.ModelID != "" {
			return printable(c.ModelID), nil
		}
	}
	return "", nil
}

// SetThreadModel switches the model on an existing thread (`thread.update`, API §5.22).
func (b *Bridge) SetThreadModel(threadID, model string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.current().Call(ctx, "thread.update", map[string]any{
		paramThreadID: threadID,
		"model":       model,
	}, nil)
}

// SetThreadMode switches the permission mode (`ask`, `normal`, `auto-edit`) on an existing
// thread (`thread.update`, API §5.22).
func (b *Bridge) SetThreadMode(threadID, mode string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.current().Call(ctx, "thread.update", map[string]any{
		paramThreadID: threadID,
		"mode":        mode,
	}, nil)
}

// SetThreadBudget updates the token budget on an existing thread (`thread.update`, API §5.22,
// REQ-AGT-008) so the user can extend a thread that reached BUDGET_EXCEEDED.
func (b *Bridge) SetThreadBudget(threadID string, budgetTokens int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.current().Call(ctx, "thread.update", map[string]any{
		paramThreadID:   threadID,
		"budget_tokens": budgetTokens,
	}, nil)
}

// ForkThread creates a child thread copying the conversation history with a fresh token budget
// (`thread.fork`, API §5.22/REQ-HRN-008) and returns the new thread ID.
func (b *Bridge) ForkThread(threadID string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		ID string `json:"id"`
	}
	if err := b.current().Call(ctx, "thread.fork", map[string]any{
		paramThreadID: threadID,
	}, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// CompactResultView is what `thread.compact` returns (API §5.58).
type CompactResultView struct {
	BeforeTokens   int64  `json:"before_tokens"`
	AfterTokens    int64  `json:"after_tokens"`
	Compacted      bool   `json:"compacted"`
	SummaryPreview string `json:"summary_preview,omitempty"`
}

// CompactThread proactively compacts an idle thread's context into a persisted system_note
// checkpoint (`thread.compact`, API §5.58, REQ-CTX-004).
func (b *Bridge) CompactThread(threadID, focus string) (CompactResultView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	params := map[string]any{paramThreadID: threadID}
	if f := strings.TrimSpace(focus); f != "" {
		params["focus"] = f
	}
	var out CompactResultView
	if err := b.current().Call(ctx, "thread.compact", params, &out); err != nil {
		return CompactResultView{}, err
	}
	out.SummaryPreview = printable(out.SummaryPreview)
	return out, nil
}

// ContextCategoryView is one token-usage category returned by `thread.context` (API §5.60).
type ContextCategoryView struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	Tokens  int64   `json:"tokens"`
	Percent float64 `json:"percent"`
}

// ContextFileEntryView is one loaded skill, rules file, or workspace item in `thread.context`.
type ContextFileEntryView struct {
	Kind           string `json:"kind"`
	Name           string `json:"name"`
	Path           string `json:"path"`
	Detail         string `json:"detail,omitempty"`
	Tokens         int64  `json:"tokens"`
	Lines          int    `json:"lines,omitempty"`
	TruncatedBytes int64  `json:"truncated_bytes,omitempty"`
}

// ContextSubagentView summarizes one delegated child subagent thread in `thread.context` (REQ-AGP-006).
type ContextSubagentView struct {
	ThreadID     string `json:"thread_id"`
	Title        string `json:"title,omitempty"`
	AgentProfile string `json:"agent_profile"`
	Model        string `json:"model,omitempty"`
	ModelClass   string `json:"model_class,omitempty"`
	WorktreeID   string `json:"worktree_id,omitempty"`
	State        string `json:"state"`
	TokensUsed   int64  `json:"tokens_used"`
	CostMicroUSD int64  `json:"cost_micro_usd,omitempty"`
}

// ContextUsageView is `thread.context`'s read-only breakdown (API §5.60, REQ-CTX-008, REQ-AGP-006).
type ContextUsageView struct {
	ThreadID              string                 `json:"thread_id"`
	AgentProfile          string                 `json:"agent_profile,omitempty"`
	Model                 string                 `json:"model"`
	ModelClass            string                 `json:"model_class"`
	WindowTokens          int64                  `json:"window_tokens"`
	UsedTokens            int64                  `json:"used_tokens"`
	FreeTokens            int64                  `json:"free_tokens"`
	UsedPercent           float64                `json:"used_percent"`
	ReserveTokens         int64                  `json:"reserve_tokens"`
	AutoCompactTokens     int64                  `json:"auto_compact_tokens"`
	AutoCompactPercent    float64                `json:"auto_compact_percent"`
	AutoCompactConfigured bool                   `json:"auto_compact_configured"`
	ThreadBudgetTokens    int64                  `json:"thread_budget_tokens"`
	ThreadTokensUsed      int64                  `json:"thread_tokens_used"`
	Categories            []ContextCategoryView  `json:"categories"`
	SkillFiles            []ContextFileEntryView `json:"skill_files"`
	SystemFiles           []ContextFileEntryView `json:"system_files"`
	WorkspaceFiles        []ContextFileEntryView `json:"workspace_files"`
	Subagents             []ContextSubagentView  `json:"subagents,omitempty"`
}

// ThreadContext reads a live, read-only token breakdown of a thread's context window
// (`thread.context`, API §5.60, REQ-CTX-008).
func (b *Bridge) ThreadContext(threadID string) (ContextUsageView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out ContextUsageView
	if err := b.current().Call(ctx, "thread.context", map[string]any{paramThreadID: threadID}, &out); err != nil {
		return ContextUsageView{}, err
	}
	out.AgentProfile = printable(out.AgentProfile)
	out.Model = printable(out.Model)
	out.ModelClass = printable(out.ModelClass)
	for i := range out.Categories {
		out.Categories[i].Label = printable(out.Categories[i].Label)
	}
	sanitizeContextFiles(out.SkillFiles)
	sanitizeContextFiles(out.SystemFiles)
	sanitizeContextFiles(out.WorkspaceFiles)
	for i := range out.Subagents {
		out.Subagents[i].Title = printable(out.Subagents[i].Title)
		out.Subagents[i].AgentProfile = printable(out.Subagents[i].AgentProfile)
		out.Subagents[i].Model = printable(out.Subagents[i].Model)
		out.Subagents[i].ModelClass = printable(out.Subagents[i].ModelClass)
		out.Subagents[i].WorktreeID = printable(out.Subagents[i].WorktreeID)
		out.Subagents[i].State = printable(out.Subagents[i].State)
	}
	return out, nil
}

func sanitizeContextFiles(in []ContextFileEntryView) {
	for i := range in {
		in[i].Name = printable(in[i].Name)
		in[i].Path = printable(in[i].Path)
		in[i].Detail = printable(in[i].Detail)
	}
}

// AddMcpServer registers a new untrusted MCP server (`mcp.server.add`, API §5.27).
func (b *Bridge) AddMcpServer(p McpAddParams) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{
		paramName:   strings.TrimSpace(p.Name),
		"transport": p.Transport,
		"trust":     "untrusted",
	}
	if p.Command != "" {
		params["command"] = p.Command
	}
	if len(p.Args) > 0 {
		params["args"] = p.Args
	}
	if p.URL != "" {
		params["url"] = p.URL
	}
	return b.current().Call(ctx, "mcp.server.add", params, nil)
}

// RemoveMcpServer removes a configured MCP server (`mcp.server.remove`, API §5.27).
func (b *Bridge) RemoveMcpServer(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.current().Call(ctx, "mcp.server.remove", map[string]any{paramName: name}, nil)
}

// Skills lists all installed skills (`skill.list`, API §5.42).
func (b *Bridge) Skills() ([]SkillView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Items []struct {
			Name        string  `json:"name"`
			Description string  `json:"description"`
			Version     *string `json:"version"`
			Origin      string  `json:"origin"`
			SHA256      string  `json:"sha256"`
			Enabled     bool    `json:"enabled"`
		} `json:"items"`
	}
	if err := b.current().Call(ctx, "skill.list", map[string]any{}, &out); err != nil {
		return nil, err
	}
	res := make([]SkillView, 0, len(out.Items))
	for _, s := range out.Items {
		sv := SkillView{
			Name:        printable(s.Name),
			Description: printable(s.Description),
			Origin:      printable(s.Origin),
			SHA256:      printable(s.SHA256),
			Enabled:     s.Enabled,
		}
		if s.Version != nil {
			sv.Version = printable(*s.Version)
		}
		res = append(res, sv)
	}
	return res, nil
}

// InspectSkill inspects a local skill package before installation (`skill.inspect`, API §5.42).
func (b *Bridge) InspectSkill(path string) (SkillManifestView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Name        string  `json:"name"`
		Description string  `json:"description"`
		Version     *string `json:"version"`
		SizeBytes   int64   `json:"size_bytes"`
		SHA256      string  `json:"sha256"`
		Files       []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if err := b.current().Call(ctx, "skill.inspect", map[string]any{paramPath: path}, &out); err != nil {
		return SkillManifestView{}, err
	}
	files := make([]string, 0, len(out.Files))
	for _, f := range out.Files {
		files = append(files, printable(f.Path))
	}
	mv := SkillManifestView{
		Name:        printable(out.Name),
		Description: printable(out.Description),
		Files:       files,
		SizeBytes:   out.SizeBytes,
		SHA256:      printable(out.SHA256),
	}
	if out.Version != nil {
		mv.Version = printable(*out.Version)
	}
	return mv, nil
}

// InstallSkill installs an inspected skill pinned to expectedSHA256 (`skill.install`, API §5.42).
func (b *Bridge) InstallSkill(path, expectedSHA256 string, replace bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{
		paramPath:         path,
		"expected_sha256": expectedSHA256,
	}
	if replace {
		params["replace"] = true
	}
	return b.current().Call(ctx, "skill.install", params, nil)
}

// SetSkillEnabled enables or disables an installed skill (`skill.set_enabled`, API §5.42).
func (b *Bridge) SetSkillEnabled(name string, enabled bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.current().Call(ctx, "skill.set_enabled", map[string]any{
		paramName: name,
		"enabled": enabled,
	}, nil)
}

// RemoveSkill removes an installed skill (`skill.remove`, API §5.42).
func (b *Bridge) RemoveSkill(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.current().Call(ctx, "skill.remove", map[string]any{paramName: name}, nil)
}

// UsageTotalsView holds aggregated token/cost counts returned by `usage.summary` (API §5.53).
type UsageTotalsView struct {
	Calls        int64 `json:"calls"`
	OKCalls      int64 `json:"ok_calls"`
	ErrorCalls   int64 `json:"error_calls"`
	InTokens     int64 `json:"in_tokens"`
	OutTokens    int64 `json:"out_tokens"`
	CostMicroUSD int64 `json:"cost_micro_usd"`
}

// ProviderUsageView is one provider's aggregated usage row.
type ProviderUsageView struct {
	Provider string `json:"provider"`
	UsageTotalsView
}

// ModelUsageView is one (provider, model_id) aggregated usage row.
type ModelUsageView struct {
	Provider string `json:"provider"`
	ModelID  string `json:"model_id"`
	UsageTotalsView
}

// UsageSummaryView is the sanitized response of `usage.summary` (REQ-OBS-006).
type UsageSummaryView struct {
	Period     string              `json:"period"`
	SinceMS    int64               `json:"since_ms"`
	Total      UsageTotalsView     `json:"total"`
	ByProvider []ProviderUsageView `json:"by_provider"`
	ByModel    []ModelUsageView    `json:"by_model"`
}

// UsageSummary fetches aggregated token usage and cost per provider and model (`usage.summary`, API §5.53).
func (b *Bridge) UsageSummary(period string) (UsageSummaryView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out UsageSummaryView
	if err := b.current().Call(ctx, "usage.summary", map[string]any{"period": period}, &out); err != nil {
		return UsageSummaryView{}, err
	}
	out.Period = printable(out.Period)
	for i := range out.ByProvider {
		out.ByProvider[i].Provider = printable(out.ByProvider[i].Provider)
	}
	for i := range out.ByModel {
		out.ByModel[i].Provider = printable(out.ByModel[i].Provider)
		out.ByModel[i].ModelID = printable(out.ByModel[i].ModelID)
	}
	return out, nil
}

// ConfigRevisionView describes one local Git configuration revision (`config.history`, API §5.54).
type ConfigRevisionView struct {
	Hash        string   `json:"hash"`
	ShortHash   string   `json:"short_hash"`
	Message     string   `json:"message"`
	Author      string   `json:"author"`
	TimestampMs int64    `json:"timestamp_ms"`
	Files       []string `json:"files"`
}

// ConfigHistory fetches local Git configuration revisions (`config.history`, REQ-CFG-002).
func (b *Bridge) ConfigHistory(limit int) ([]ConfigRevisionView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Revisions []ConfigRevisionView `json:"revisions"`
	}
	if err := b.current().Call(ctx, "config.history", struct {
		Limit int `json:"limit"`
	}{Limit: limit}, &out); err != nil {
		return nil, err
	}
	for i := range out.Revisions {
		out.Revisions[i].Hash = printable(out.Revisions[i].Hash)
		out.Revisions[i].ShortHash = printable(out.Revisions[i].ShortHash)
		out.Revisions[i].Message = printable(out.Revisions[i].Message)
		out.Revisions[i].Author = printable(out.Revisions[i].Author)
		for j := range out.Revisions[i].Files {
			out.Revisions[i].Files[j] = printable(out.Revisions[i].Files[j])
		}
	}
	return out.Revisions, nil
}

// ConfigSnapshot creates a local Git snapshot of allowlisted Umbral config files (`config.snapshot`).
func (b *Bridge) ConfigSnapshot(message string) (ConfigRevisionView, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Revision ConfigRevisionView `json:"revision"`
		Created  bool               `json:"created"`
	}
	if err := b.current().Call(ctx, "config.snapshot", map[string]any{"message": message}, &out); err != nil {
		return ConfigRevisionView{}, false, err
	}
	out.Revision.Hash = printable(out.Revision.Hash)
	out.Revision.ShortHash = printable(out.Revision.ShortHash)
	out.Revision.Message = printable(out.Revision.Message)
	return out.Revision, out.Created, nil
}

// ConfigRollback restores a prior local Git config revision (`config.rollback`, userOnly).
func (b *Bridge) ConfigRollback(revision string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.current().Call(ctx, "config.rollback", map[string]any{"revision": revision}, nil)
}

// WorkspaceContextItemView is one persistent folder, file, or image attached to a workspace
// (`workspace.context.*`, API §5.55, REQ-WS-009, REQ-DSK-009).
type WorkspaceContextItemView struct {
	ID            string `json:"id"`
	WorkspaceID   string `json:"workspace_id"`
	Kind          string `json:"kind"`
	Path          string `json:"path"`
	Label         string `json:"label"`
	MimeType      string `json:"mime_type,omitempty"`
	SizeBytes     int64  `json:"size_bytes"`
	WriteApproved bool   `json:"write_approved"`
	CreatedAt     int64  `json:"created_at"`
}

func sanitizeWorkspaceContextItem(it WorkspaceContextItemView) WorkspaceContextItemView {
	it.ID = printable(it.ID)
	it.WorkspaceID = printable(it.WorkspaceID)
	it.Kind = printable(it.Kind)
	it.Path = printable(it.Path)
	it.Label = printable(it.Label)
	it.MimeType = printable(it.MimeType)
	return it
}

// WorkspaceContextList lists persistent folders, files, and images attached to workspaceID.
func (b *Bridge) WorkspaceContextList(workspaceID string) ([]WorkspaceContextItemView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Items []WorkspaceContextItemView `json:"items"`
	}
	if err := b.current().Call(ctx, "workspace.context.list", map[string]any{paramWorkspaceID: workspaceID}, &out); err != nil {
		return nil, err
	}
	for i := range out.Items {
		out.Items[i] = sanitizeWorkspaceContextItem(out.Items[i])
	}
	return out.Items, nil
}

// WorkspaceContextAdd attaches a folder, file, or image to workspaceID (folders default to read-only).
func (b *Bridge) WorkspaceContextAdd(workspaceID, kind, path, label string, writeApproved bool) (WorkspaceContextItemView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{
		paramWorkspaceID: workspaceID,
		"kind":           kind,
		paramPath:        path,
	}
	if label != "" {
		params["label"] = label
	}
	if writeApproved {
		params["write_approved"] = true
	}
	var out struct {
		Item WorkspaceContextItemView `json:"item"`
	}
	if err := b.current().Call(ctx, "workspace.context.add", params, &out); err != nil {
		return WorkspaceContextItemView{}, err
	}
	return sanitizeWorkspaceContextItem(out.Item), nil
}

// WorkspaceContextRemove removes one persistent context item from workspaceID.
func (b *Bridge) WorkspaceContextRemove(workspaceID, id string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Removed bool `json:"removed"`
	}
	if err := b.current().Call(ctx, "workspace.context.remove", map[string]any{
		paramWorkspaceID: workspaceID,
		"id":             id,
	}, &out); err != nil {
		return false, err
	}
	return out.Removed, nil
}

// WorkspaceContextClear clears persistent context items of workspaceID (optionally filtered by kind).
func (b *Bridge) WorkspaceContextClear(workspaceID, kind string) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	params := map[string]any{paramWorkspaceID: workspaceID}
	if kind != "" {
		params["kind"] = kind
	}
	var out struct {
		RemovedCount int `json:"removed_count"`
	}
	if err := b.current().Call(ctx, "workspace.context.clear", params, &out); err != nil {
		return 0, err
	}
	return out.RemovedCount, nil
}

// WorkspaceContextSetWriteApproved toggles explicit 1-by-1 write approval on an attached folder.
func (b *Bridge) WorkspaceContextSetWriteApproved(workspaceID, id string, approved bool) (WorkspaceContextItemView, error) {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	var out struct {
		Item WorkspaceContextItemView `json:"item"`
	}
	if err := b.current().Call(ctx, "workspace.context.set_write_approved", map[string]any{
		paramWorkspaceID: workspaceID,
		"id":             id,
		"write_approved": approved,
	}, &out); err != nil {
		return WorkspaceContextItemView{}, err
	}
	return sanitizeWorkspaceContextItem(out.Item), nil
}
