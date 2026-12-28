package agents

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	agentdefsdomain "github.com/ecrespo/umbral/internal/agentdefs/domain"
	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	ctxdomain "github.com/ecrespo/umbral/internal/context/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

func providerOfModel(modelID string) string {
	prov, _, ok := strings.Cut(strings.TrimSpace(modelID), "/")
	if !ok {
		return ""
	}
	return strings.TrimSpace(prov)
}

func (r *Runtime) resolveProviderRole(ctx context.Context, providerID, role string) string {
	resolver, ok := r.cfg.Models.(ports.ProviderRoleResolver)
	if !ok || providerID == "" || role == "" {
		return ""
	}
	return strings.TrimSpace(resolver.ResolveProviderRole(ctx, providerID, role))
}

type modelCandidate struct {
	Class string
	Model string
}

// resolveProfile resolves a named declarative profile (project > user > builtin).
// Returns (nil, nil) when name is empty or no profile registry is configured.
func (r *Runtime) resolveProfile(ctx context.Context, name, cwd string) (*agentdefsdomain.Profile, error) {
	name = strings.TrimSpace(name)
	if name == "" || r.cfg.Profiles == nil {
		return nil, nil
	}
	prof, err := r.cfg.Profiles.Resolve(ctx, name, cwd)
	if err != nil {
		if errors.Is(err, agentdefsdomain.ErrNotFound) {
			return nil, fmt.Errorf("%w: agent profile %q not found", domain.ErrNotFound, name)
		}
		return nil, fmt.Errorf("%w: agent profile %q: %w", domain.ErrValidation, name, err)
	}
	return &prof, nil
}

// applyProfileDefaults populates unset CreateParams fields from a declarative profile
// without overwriting explicit caller overrides (DD-038, REQ-AGP-001, REQ-AGP-002).
func applyProfileDefaults(p domain.CreateParams, prof *agentdefsdomain.Profile) domain.CreateParams {
	if prof == nil {
		return p
	}
	p.AgentProfile = prof.Name
	if prof.Runtime == agentdefsdomain.RuntimeACP && p.Model == "" && p.ModelClass == "" {
		if p.Agent == "" {
			p.Agent = prof.ACPAgent
		}
	} else if p.Agent == "" {
		if p.Model == "" && p.ModelClass == "" {
			p.Model = prof.Model
			p.ModelClass = prof.ModelClass
		}
	}
	if p.Mode == "" && prof.PermissionMode != "" {
		// Never enter full-auto at thread.create (must enter via thread.update once worktree active).
		if secdomain.Mode(prof.PermissionMode) != secdomain.ModeFullAuto {
			p.Mode = secdomain.Mode(prof.PermissionMode)
		}
	}
	if p.MaxSteps == 0 && prof.MaxSteps > 0 {
		p.MaxSteps = prof.MaxSteps
	}
	if p.BudgetTokens == 0 && prof.BudgetTokens > 0 {
		p.BudgetTokens = prof.BudgetTokens
	}
	if strings.TrimSpace(p.Isolation) == "" && prof.Isolation != "" {
		p.Isolation = string(prof.Isolation)
	}
	if !p.Worktree && strings.EqualFold(strings.TrimSpace(p.Isolation), string(agentdefsdomain.IsolationWorktree)) {
		p.Worktree = true
	}
	return p
}

// modelCandidates builds the ordered heterogeneous provider/model candidate chain for a thread
// and its active profile: primary model/class first, then cross-provider fallback_models[] (REQ-AGP-002).
func (r *Runtime) modelCandidates(th domain.Thread, prof *agentdefsdomain.Profile) []modelCandidate {
	class := th.ModelClass
	if class == "" {
		class = domain.DefaultModelClass
	}
	primary := modelCandidate{Class: class, Model: strings.TrimSpace(th.Model)}
	out := []modelCandidate{primary}
	if prof == nil || len(prof.FallbackModels) == 0 {
		return out
	}
	seen := map[string]bool{}
	if primary.Model != "" {
		seen[primary.Model] = true
	}
	for _, fb := range prof.FallbackModels {
		fb = strings.TrimSpace(fb)
		if fb == "" || seen[fb] {
			continue
		}
		seen[fb] = true
		out = append(out, modelCandidate{Class: class, Model: fb})
	}
	return out
}

// filterLocalCandidates enforces `local_only: true` (Art. 4, REQ-AGP-002) by keeping only
// candidates served by local providers.
func (r *Runtime) filterLocalCandidates(ctx context.Context, candidates []modelCandidate, prof *agentdefsdomain.Profile) ([]modelCandidate, bool) {
	if prof == nil || !prof.LocalOnly {
		return candidates, false
	}
	var kept []modelCandidate
	for _, c := range candidates {
		if r.cfg.Models.Local(ctx, c.Class, c.Model) {
			kept = append(kept, c)
		}
	}
	return kept, true
}

// hasAvailableCandidate checks whether at least one candidate in the thread/profile chain is
// available and satisfies local_only constraints (REQ-AGP-002, Art. 4).
func (r *Runtime) hasAvailableCandidate(ctx context.Context, th domain.Thread, prof *agentdefsdomain.Profile) (bool, string) {
	all := r.modelCandidates(th, prof)
	candidates, localOnly := r.filterLocalCandidates(ctx, all, prof)
	if localOnly && len(candidates) == 0 {
		return false, fmt.Sprintf("agent profile %q requires local_only provider (Art. 4)", prof.Name)
	}
	for _, c := range candidates {
		if r.cfg.Models.Available(ctx, c.Class, c.Model) {
			return true, ""
		}
	}
	if localOnly {
		return false, fmt.Sprintf("agent profile %q has no available local_only model", prof.Name)
	}
	return false, fmt.Sprintf("class %q, model %q", th.ModelClass, th.Model)
}

// profileAllowsTool checks whether a profile's tools allowlist, disallowed_tools denylist,
// and mcp_servers filter permit toolName (REQ-AGP-004). Deny always wins over allow.
func profileAllowsTool(prof *agentdefsdomain.Profile, toolName string) bool {
	if prof == nil {
		return true
	}
	if matchesAnyToolPattern(toolName, prof.DisallowedTools) {
		return false
	}
	if len(prof.Tools) > 0 && !matchesAnyToolPattern(toolName, prof.Tools) {
		return false
	}
	if len(prof.MCPServers) > 0 && strings.HasPrefix(toolName, "mcp_") {
		allowed := false
		for _, srv := range prof.MCPServers {
			srv = strings.TrimSpace(srv)
			if srv == "*" || strings.HasPrefix(toolName, "mcp_"+srv+"_") {
				allowed = true
				break
			}
		}
		if !allowed {
			return false
		}
	}
	return true
}

func matchesAnyToolPattern(name string, patterns []string) bool {
	for _, p := range patterns {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if p == "*" || p == name {
			return true
		}
		if ok, err := path.Match(p, name); err == nil && ok {
			return true
		}
	}
	return false
}

// filterSkillsForProfile restricts the skill catalog to skills declared by prof when non-empty.
func filterSkillsForProfile(prof *agentdefsdomain.Profile, catalog []ctxdomain.CatalogEntry) []ctxdomain.CatalogEntry {
	if prof == nil || len(prof.Skills) == 0 {
		return catalog
	}
	out := make([]ctxdomain.CatalogEntry, 0, len(catalog))
	for _, sk := range catalog {
		if matchesAnyToolPattern(sk.Name, prof.Skills) {
			out = append(out, sk)
		}
	}
	return out
}

// appendProfileSystemPrompt appends the declarative profile's Markdown system prompt body
// to the base system prompt (REQ-AGP-001, REQ-AGP-004).
func appendProfileSystemPrompt(base string, prof *agentdefsdomain.Profile) string {
	if prof == nil || strings.TrimSpace(prof.SystemPrompt) == "" {
		return base
	}
	section := fmt.Sprintf("\n\n## Agent Profile: %s\n\n%s", prof.Name, strings.TrimSpace(prof.SystemPrompt))
	return base + section
}
