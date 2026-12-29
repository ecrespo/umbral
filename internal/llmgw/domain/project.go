package domain

import (
	"context"
	"strings"
)

// ProjectRouting holds per-project provider/model routing overrides loaded from
// `<repo>/.umbral/models.local.toml` and/or `<repo>/.umbral/models.toml` (DD-047, REQ-CFG-008).
// It NEVER carries credentials or endpoints (Art. 4); it only selects routing policies,
// class candidate chains, role overrides, and thread defaults over providers already configured
// in the user's global `models.toml`.
type ProjectRouting struct {
	Root                   string
	SourcePath             string
	Policy                 string
	Offline                *bool
	MaxCostMicroUSD        *int64
	Classes                map[string][]string
	Roles                  map[string]map[string]string
	DefaultModel           string
	DefaultProfile         string
	DefaultSubagentProfile string
}

// EffectiveModel returns the primary model implied by this project override: explicit
// `DefaultModel`, otherwise the first candidate in `Classes["plan"]`, otherwise `Classes["code"]`.
func (p *ProjectRouting) EffectiveModel() string {
	if p == nil {
		return ""
	}
	if m := strings.TrimSpace(p.DefaultModel); m != "" {
		return m
	}
	for _, cls := range []string{"plan", "code"} {
		if cands := p.Classes[cls]; len(cands) > 0 && strings.TrimSpace(cands[0]) != "" {
			return strings.TrimSpace(cands[0])
		}
	}
	return ""
}

// HasOverrides reports whether any routing or default override is active.
func (p *ProjectRouting) HasOverrides() bool {
	if p == nil {
		return false
	}
	return p.Policy != "" ||
		p.Offline != nil ||
		p.MaxCostMicroUSD != nil ||
		len(p.Classes) > 0 ||
		len(p.Roles) > 0 ||
		p.DefaultModel != "" ||
		p.DefaultProfile != "" ||
		p.DefaultSubagentProfile != ""
}

type projectRoutingKey struct{}

// WithProjectRouting attaches per-project routing overrides to ctx for downstream llmgw calls.
func WithProjectRouting(ctx context.Context, pr *ProjectRouting) context.Context {
	if pr == nil || !pr.HasOverrides() {
		return ctx
	}
	return context.WithValue(ctx, projectRoutingKey{}, pr)
}

// ProjectRoutingOf returns any per-project routing override attached to ctx, or nil.
func ProjectRoutingOf(ctx context.Context) *ProjectRouting {
	if ctx == nil {
		return nil
	}
	pr, _ := ctx.Value(projectRoutingKey{}).(*ProjectRouting)
	return pr
}
