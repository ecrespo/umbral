package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

const (
	toolConfigHistory = "config_history"
	toolConfigDiff    = "config_diff"
	toolConfigPropose = "config_propose_change"
)

type configHistoryTool struct{ mgr ports.ConfigManager }

type configHistoryInput struct {
	Limit int `json:"limit"`
}

func (configHistoryTool) Spec() domain.Spec {
	return domain.Spec{
		Name:        toolConfigHistory,
		Description: "List recent local Git revisions of Umbral's configuration files (strictly local history, read-only).",
		Risk:        secdomain.RiskReadOnly,
		InputSchema: object(nil, map[string]any{
			"limit": map[string]any{
				kType: tInteger, kMinimum: 1, kMaximum: 50,
				kDescription: "Maximum revisions to return (default 15).",
			},
		}),
	}
}

func (t configHistoryTool) Action(env domain.Env, _ json.RawMessage) (secdomain.Action, error) {
	return secdomain.Action{
		ThreadID: env.ThreadID, Tool: toolConfigHistory, Risk: secdomain.RiskReadOnly,
		Target: realPath(t.mgr.ConfigDir()), Cwd: realPath(env.Cwd), WriteRoot: realPath(env.WriteRoot),
	}, nil
}

func (configHistoryTool) Summary(_ json.RawMessage) string { return "list local config history" }

func (t configHistoryTool) Run(ctx context.Context, _ domain.Env, input json.RawMessage) (domain.Result, error) {
	var in configHistoryInput
	if len(input) > 0 {
		if err := decode(input, &in); err != nil {
			return domain.Result{}, err
		}
	}
	if in.Limit <= 0 {
		in.Limit = 15
	}
	revs, err := t.mgr.History(ctx, in.Limit)
	if err != nil {
		return domain.Result{}, err
	}
	if len(revs) == 0 {
		return domain.Result{Summary: "0 revisions", Text: "No local configuration revisions recorded yet."}, nil
	}
	var b strings.Builder
	for _, r := range revs {
		ts := time.UnixMilli(r.TimestampMs).UTC().Format(time.RFC3339)
		fmt.Fprintf(&b, "%s  %s  %s  [%s]\n", r.ShortHash, ts, r.Message, strings.Join(r.Files, ", "))
	}
	return domain.Result{Summary: fmt.Sprintf("%d revisions", len(revs)), Text: b.String()}, nil
}

type configDiffTool struct{ mgr ports.ConfigManager }

type configDiffInput struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func (configDiffTool) Spec() domain.Spec {
	return domain.Spec{
		Name:        toolConfigDiff,
		Description: "Show a unified diff between two local Umbral configuration revisions (or HEAD vs working tree).",
		Risk:        secdomain.RiskReadOnly,
		InputSchema: object(nil, map[string]any{
			"from": str("Base local revision hash (optional; defaults to previous commit)."),
			"to":   str("Target local revision hash (optional; empty compares against working tree)."),
		}),
	}
}

func (t configDiffTool) Action(env domain.Env, _ json.RawMessage) (secdomain.Action, error) {
	return secdomain.Action{
		ThreadID: env.ThreadID, Tool: toolConfigDiff, Risk: secdomain.RiskReadOnly,
		Target: realPath(t.mgr.ConfigDir()), Cwd: realPath(env.Cwd), WriteRoot: realPath(env.WriteRoot),
	}, nil
}

func (configDiffTool) Summary(input json.RawMessage) string {
	var in configDiffInput
	_ = json.Unmarshal(input, &in)
	if in.From == "" && in.To == "" {
		return "diff local config"
	}
	return fmt.Sprintf("diff local config %s..%s", in.From, in.To)
}

func (t configDiffTool) Run(ctx context.Context, _ domain.Env, input json.RawMessage) (domain.Result, error) {
	var in configDiffInput
	if len(input) > 0 {
		if err := decode(input, &in); err != nil {
			return domain.Result{}, err
		}
	}
	d, err := t.mgr.Diff(ctx, strings.TrimSpace(in.From), strings.TrimSpace(in.To))
	if err != nil {
		return domain.Result{}, err
	}
	if strings.TrimSpace(d.Diff) == "" {
		return domain.Result{Summary: "no differences", Text: "No differences in local configuration."}, nil
	}
	return domain.Result{
		Summary: fmt.Sprintf("diff %s..%s", d.From, d.To),
		Text:    d.Diff,
	}, nil
}

type configProposeTool struct{ mgr ports.ConfigManager }

type configProposeInput struct {
	File    string `json:"file"`
	Content string `json:"content"`
	Message string `json:"message"`
}

func (configProposeTool) Spec() domain.Spec {
	return domain.Spec{
		Name: toolConfigPropose,
		Description: "Propose a validated change to an allowlisted Umbral config file (config.toml, models.toml, " +
			"rules/<name>.toml, or agents/<name>.toml). Always requires explicit user approval (never auto-allowed), " +
			"validates TOML and zero-secret rules before writing, and records before/after local Git snapshots for instant rollback.",
		Risk: secdomain.RiskWriteFS,
		InputSchema: object([]string{fFile, fContent, "message"}, map[string]any{
			fFile:     nonEmpty("Allowlisted config path relative to Umbral's config dir (e.g. config.toml, models.toml, rules/custom.toml)."),
			fContent:  nonEmpty("Full validated TOML content to write. Never include plaintext API keys or secrets."),
			"message": nonEmpty("Short local Git commit message describing why this change is proposed."),
		}),
	}
}

func isAllowedConfigToolFile(file string) bool {
	if file == "" || strings.Contains(file, "\\") || strings.Contains(file, "\x00") || strings.HasPrefix(file, "/") {
		return false
	}
	clean := path.Clean(file)
	if clean != file || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}
	if clean == "config.toml" || clean == "models.toml" {
		return true
	}
	dir, name := path.Split(clean)
	return (dir == "rules/" || dir == "agents/") && name != "" && !strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".toml")
}

func (t configProposeTool) Action(env domain.Env, input json.RawMessage) (secdomain.Action, error) {
	var in configProposeInput
	if err := decode(input, &in); err != nil {
		return secdomain.Action{}, err
	}
	if !isAllowedConfigToolFile(in.File) {
		return secdomain.Action{}, fmt.Errorf("%w: %q is not an allowlisted config file", domain.ErrInvalidInput, in.File)
	}
	// Target resolves inside Umbral's configuration directory so the built-in UmbralConfig floor
	// always forces VerdictAsk with AllowAlways=false in every mode (REQ-SEC-010, REQ-SEC-025, REQ-CFG-003).
	dst := realPath(filepath.Join(t.mgr.ConfigDir(), filepath.FromSlash(in.File)))
	return secdomain.Action{
		ThreadID: env.ThreadID, Tool: toolConfigPropose, Risk: secdomain.RiskWriteFS,
		Target: dst, Cwd: realPath(env.Cwd), WriteRoot: realPath(env.WriteRoot),
	}, nil
}

func (configProposeTool) Summary(input json.RawMessage) string {
	var in configProposeInput
	_ = json.Unmarshal(input, &in)
	return fmt.Sprintf("propose config change to %s: %s", in.File, in.Message)
}

func (t configProposeTool) Preview(_ context.Context, _ domain.Env, input json.RawMessage) (string, error) {
	var in configProposeInput
	if err := decode(input, &in); err != nil {
		return "", err
	}
	if !isAllowedConfigToolFile(in.File) {
		return "", fmt.Errorf("%w: %q is not an allowlisted config file", domain.ErrInvalidInput, in.File)
	}
	full := filepath.Join(t.mgr.ConfigDir(), filepath.FromSlash(in.File))
	oldBytes, err := os.ReadFile(full) // #nosec G304 -- allowlisted config file under Umbral's config dir
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return diff(in.File, string(oldBytes), in.Content), nil
}

func (t configProposeTool) Run(ctx context.Context, _ domain.Env, input json.RawMessage) (domain.Result, error) {
	var in configProposeInput
	if err := decode(input, &in); err != nil {
		return domain.Result{}, err
	}
	if !isAllowedConfigToolFile(in.File) {
		return domain.Result{}, fmt.Errorf("%w: %q is not an allowlisted config file", domain.ErrInvalidInput, in.File)
	}
	res, err := t.mgr.ProposeChange(ctx, in.File, in.Content, strings.TrimSpace(in.Message))
	if err != nil {
		return domain.Result{}, err
	}
	summary := fmt.Sprintf("updated %s (%s -> %s)", res.File, res.BeforeRevision, res.AfterRevision)
	text := fmt.Sprintf("Applied validated local config change to %s.\nBefore snapshot: %s\nAfter snapshot:  %s\nTo roll back: umb config rollback %s",
		res.File, res.BeforeRevision, res.AfterRevision, res.BeforeRevision)
	return domain.Result{Summary: summary, Text: text}, nil
}
