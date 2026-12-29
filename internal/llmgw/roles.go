package llmgw

import (
	"context"
	"sort"
	"strings"

	"github.com/ecrespo/umbral/internal/llmgw/domain"
)

// ProviderRoleConfig records a configured provider's adapter type and optional explicit
// `[providers.roles]` overrides (`plan`, `code`, `fast`) from `models.toml` (DD-045, REQ-LLM-013).
type ProviderRoleConfig struct {
	Type  string
	Roles map[string]string
}

// SetProviderRoles replaces each provider's role-routing metadata, at start and on config.reload
// (DD-045, REQ-LLM-013).
func (r *Router) SetProviderRoles(cfg map[string]ProviderRoleConfig) {
	copied := make(map[string]ProviderRoleConfig, len(cfg))
	for id, c := range cfg {
		roles := make(map[string]string, len(c.Roles))
		for k, v := range c.Roles {
			rk := strings.ToLower(strings.TrimSpace(k))
			rv := strings.TrimSpace(v)
			if rk != "" && rv != "" {
				roles[rk] = rv
			}
		}
		copied[id] = ProviderRoleConfig{Type: strings.ToLower(strings.TrimSpace(c.Type)), Roles: roles}
	}
	r.mu.Lock()
	r.providerRoles = copied
	r.mu.Unlock()
}

const (
	rolePlan = "plan"
	roleCode = "code"
	roleFast = "fast"

	familyOpenRouter = "openrouter"
	familyOllama     = "ollama"

	patFlash = "flash"
	patMini  = "mini"
	patGrok4 = "grok-4"
	patQwen3 = "qwen3"
)

// ResolveProviderRole selects the best model served by providerID for role (`plan`, `code`,
// `fast`) using: (1) explicit `[providers.roles].<role>` for providerID, then (2) provider-family
// catalog heuristics over providerID's live non-down models (DD-045, REQ-LLM-013).
// Returns "" when providerID has no suitable candidate.
func (r *Router) ResolveProviderRole(ctx context.Context, providerID, role string) string {
	providerID = strings.TrimSpace(providerID)
	role = strings.ToLower(strings.TrimSpace(role))
	if providerID == "" || role == "" {
		return ""
	}
	switch role {
	case rolePlan, roleCode, roleFast:
	default:
		return ""
	}

	r.mu.RLock()
	pcfg, hasCfg := r.providerRoles[providerID]
	globalClassIDs := append([]string(nil), r.classes[role]...)
	r.mu.RUnlock()

	listed, _ := r.catalog.List(ctx, false)
	live := make([]domain.Model, 0, len(listed))
	liveByID := make(map[string]domain.Model, len(listed))
	for _, m := range listed {
		liveByID[m.ID] = m
		if m.Provider == providerID && m.Health != domain.HealthDown {
			live = append(live, m)
		}
	}

	// 0a. Per-project explicit [roles.<provider>].<role> override (DD-047, REQ-CFG-008).
	if pr := domain.ProjectRoutingOf(ctx); pr != nil {
		if raw := strings.TrimSpace(pr.Roles[providerID][role]); raw != "" {
			qualified := qualifyProviderModel(providerID, raw)
			if m, known := liveByID[qualified]; !known || m.Health != domain.HealthDown {
				return qualified
			}
		}
		// 0b. Per-project explicit [classes.<role>] list: honor the project's declared class
		// candidates (same provider first, then any live declared fallback) instead of
		// jumping to provider-family heuristics (e.g. Claude Opus/Sonnet on OpenRouter).
		if classIDs := pr.Classes[role]; len(classIDs) > 0 {
			if picked := pickClassCandidateForProvider(classIDs, providerID, liveByID, true); picked != "" {
				return picked
			}
		}
	}

	// 1a. Global explicit per-provider [providers.roles] override.
	if hasCfg {
		if raw := strings.TrimSpace(pcfg.Roles[role]); raw != "" {
			qualified := qualifyProviderModel(providerID, raw)
			if m, known := liveByID[qualified]; !known || m.Health != domain.HealthDown {
				return qualified
			}
		}
	}

	// 1b. Global [classes.<role>] candidate on the same provider: respect explicit class
	// assignments from ~/.config/umbral/models.toml before falling back to heuristics.
	if len(globalClassIDs) > 0 {
		if picked := pickClassCandidateForProvider(globalClassIDs, providerID, liveByID, false); picked != "" {
			return picked
		}
	}

	// 2. Provider-family catalog heuristics across providerID's live discovered models.
	if len(live) == 0 {
		return ""
	}
	family := pcfg.Type
	if family == "" {
		family = inferProviderFamily(providerID)
	}
	return pickProviderRoleModel(family, role, live)
}

func pickClassCandidateForProvider(ids []string, providerID string, byID map[string]domain.Model, allowCrossProviderFallback bool) string {
	prefix := providerID + "/"
	var crossFallback string
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if m, known := byID[id]; known && m.Health == domain.HealthDown {
			continue
		}
		if strings.HasPrefix(id, prefix) {
			return id
		}
		if allowCrossProviderFallback && crossFallback == "" {
			crossFallback = id
		}
	}
	return crossFallback
}

func qualifyProviderModel(providerID, model string) string {
	prefix := providerID + "/"
	if strings.HasPrefix(model, prefix) {
		return model
	}
	return prefix + model
}

func inferProviderFamily(providerID string) string {
	low := strings.ToLower(strings.TrimSpace(providerID))
	switch {
	case strings.Contains(low, "gemini") || strings.Contains(low, "google"):
		return "google"
	case strings.Contains(low, "anthropic") || strings.Contains(low, "claude"):
		return "anthropic"
	case strings.Contains(low, familyOpenRouter):
		return familyOpenRouter
	case strings.Contains(low, "openai"):
		return "openai"
	case strings.Contains(low, "xai") || strings.Contains(low, "grok"):
		return "xai"
	case strings.Contains(low, familyOllama) || strings.Contains(low, "lmstudio") || strings.Contains(low, "llama"):
		return familyOllama
	default:
		return "openai-compat"
	}
}

var providerRoleHeuristics = map[string]map[string][]string{
	"google": {
		rolePlan: {"gemini-4-neon", "neon", "gemini-3.1-pro", "gemini-3-pro", "gemini-2.5-pro", "-pro"},
		roleCode: {"gemini-4-hydrogen", "hydrogen", "gemini-4-carbon", "carbon", "gemini-3-flash", "gemini-2.5-flash", patFlash},
		roleFast: {"flash-lite", "gemini-4-helium", "helium", "gemini-2.5-flash", patFlash},
	},
	"anthropic": {
		rolePlan: {"opus"},
		roleCode: {"sonnet"},
		roleFast: {"haiku"},
	},
	"openai": {
		rolePlan: {"gpt-5.2-pro", "gpt-5-pro", "o3", "o4", "gpt-5.2", "gpt-5", "gpt-4.1"},
		roleCode: {"codex", "gpt-5.2-codex", "gpt-5-codex", "gpt-4.1", "gpt-4o"},
		roleFast: {patMini, "nano"},
	},
	"xai": {
		rolePlan: {patGrok4, "grok-3", "reasoning", "grok"},
		roleCode: {"grok-code", roleCode, "grok-3-fast", "grok-4-fast", patGrok4},
		roleFast: {roleFast, patMini},
	},
	familyOpenRouter: {
		rolePlan: {"opus", "gemini-4-neon", "gemini-2.5-pro", "o3", "gpt-5", "deepseek-r1", "kimi-k2", patGrok4, patQwen3},
		roleCode: {"sonnet", "codex", "gemini-4-hydrogen", "qwen3-coder", "qwen2.5-coder", "devstral", "deepseek-coder", "grok-code", "coder"},
		roleFast: {"haiku", "flash-lite", patMini, patFlash, "nano"},
	},
	familyOllama: {
		rolePlan: {"deepseek-r1", "qwq", patQwen3, "gpt-oss", "llama3.3", "llama3", "gemma3", "mistral-large", "command-r"},
		roleCode: {"qwen3-coder", "qwen2.5-coder", "devstral", "codestral", "deepseek-coder", "starcoder", "codellama", "coder", "gpt-oss"},
		roleFast: {"1.5b", "3b", "4b", "7b", "8b", patMini, patFlash, "small"},
	},
}

func pickProviderRoleModel(family, role string, models []domain.Model) string {
	// Filter out embedding-only models; prefer tool-capable models when available.
	usable := make([]domain.Model, 0, len(models))
	toolCapable := make([]domain.Model, 0, len(models))
	for _, m := range models {
		low := strings.ToLower(m.ID)
		if isEmbeddingModelID(low) {
			continue
		}
		usable = append(usable, m)
		if m.Caps.Tools {
			toolCapable = append(toolCapable, m)
		}
	}
	pool := usable
	if len(toolCapable) > 0 {
		pool = toolCapable
	}
	if len(pool) == 0 {
		return ""
	}
	// Deterministic order: descending ID favors newer version numbers (e.g. 4-6 over 4-5).
	sort.Slice(pool, func(i, j int) bool { return pool[i].ID > pool[j].ID })

	familyKey := family
	if familyKey == "lmstudio" || familyKey == "llamacpp" || familyKey == "yzma" {
		familyKey = familyOllama
	}
	if _, ok := providerRoleHeuristics[familyKey]; !ok {
		familyKey = familyOpenRouter
	}
	patterns := providerRoleHeuristics[familyKey][role]
	for _, pat := range patterns {
		for _, m := range pool {
			// Skip flash-lite when picking "code" unless no other flash model exists.
			low := strings.ToLower(m.ID)
			if role == roleCode && pat == patFlash && strings.Contains(low, "lite") {
				continue
			}
			// Skip coder-specific models when picking "plan" on generic patterns like qwen3.
			if role == rolePlan && pat == patQwen3 && strings.Contains(low, "coder") {
				continue
			}
			if strings.Contains(low, pat) {
				return m.ID
			}
		}
	}
	return ""
}

func isEmbeddingModelID(lowID string) bool {
	return strings.Contains(lowID, "embed") || strings.Contains(lowID, "bge-") || strings.Contains(lowID, "e5-")
}
