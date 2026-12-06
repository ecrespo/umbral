package desktop

import (
	"context"
	"strings"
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
		"thread_id": threadID,
		"model":     model,
	}, nil)
}

// SetThreadMode switches the permission mode (`ask`, `normal`, `auto-edit`) on an existing
// thread (`thread.update`, API §5.22).
func (b *Bridge) SetThreadMode(threadID, mode string) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	return b.current().Call(ctx, "thread.update", map[string]any{
		"thread_id": threadID,
		"mode":      mode,
	}, nil)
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
	if err := b.current().Call(ctx, "skill.inspect", map[string]any{"path": path}, &out); err != nil {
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
		"path":            path,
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
