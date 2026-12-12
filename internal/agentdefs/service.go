// Package agentdefs implements Umbral's declarative multi-agent and subagent profile registry
// (DD-038, REQ-AGP-001, REQ-AGP-003, REQ-AGP-005). It merges embedded built-in profiles,
// user-scoped `$XDG_CONFIG_HOME/umbral/agents/*.md`, project-scoped `.umbral/agents/*.md`,
// and SQLite state with deterministic project > user > built-in precedence.
package agentdefs

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	builtinagents "github.com/ecrespo/umbral/assets/agents"
	"github.com/ecrespo/umbral/internal/agentdefs/domain"
	"github.com/ecrespo/umbral/internal/agentdefs/ports"
)

// Config wires Service via its ports.
type Config struct {
	Store     ports.Store
	Files     ports.FileStore
	Bus       ports.Publisher
	ConfigDir string
	NewID     func(prefix string) string
	Now       func() time.Time
}

// Service implements ports.Service and ports.Registry.
type Service struct {
	cfg      Config
	mu       sync.Mutex
	builtins []domain.Profile
}

var (
	_ ports.Service  = (*Service)(nil)
	_ ports.Registry = (*Service)(nil)
)

// NewService constructs the declarative agent profile service and validates all embedded
// built-in profiles at startup (REQ-AGP-005).
func NewService(cfg Config) (*Service, error) {
	if cfg.Store == nil {
		return nil, errors.New("agentdefs: Store is required")
	}
	if cfg.NewID == nil {
		return nil, errors.New("agentdefs: NewID is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	builtins, err := loadEmbeddedBuiltins()
	if err != nil {
		return nil, err
	}
	return &Service{cfg: cfg, builtins: builtins}, nil
}

func loadEmbeddedBuiltins() ([]domain.Profile, error) {
	out := make([]domain.Profile, 0, len(builtinagents.Names))
	for _, name := range builtinagents.Names {
		raw, err := builtinagents.FS.ReadFile(name + ".md")
		if err != nil {
			return nil, fmt.Errorf("agentdefs: read builtin %q: %w", name, err)
		}
		p, _, err := domain.ParseMarkdown(string(raw), name+".md")
		if err != nil {
			return nil, fmt.Errorf("agentdefs: parse builtin %q: %w", name, err)
		}
		p.ID = "agp_builtin_" + p.Name
		p.Scope = domain.ScopeBuiltin
		p.FilePath = "builtin:umbral/agents/" + name + ".md"
		p.Enabled = true
		if err := p.Validate(); err != nil {
			return nil, fmt.Errorf("agentdefs: validate builtin %q: %w", name, err)
		}
		out = append(out, p)
	}
	return out, nil
}

// SyncBuiltins ensures every embedded built-in profile has a row in SQLite (preserving any
// user-toggled enabled=false state).
func (s *Service) SyncBuiltins(ctx context.Context) error {
	now := s.nowMs()
	for _, bp := range s.builtins {
		existing, err := s.cfg.Store.GetByKey(ctx, domain.ScopeBuiltin, "", bp.Name)
		if err == nil {
			bp.ID = existing.ID
			bp.Enabled = existing.Enabled
			bp.CreatedAt = existing.CreatedAt
			bp.UpdatedAt = now
		} else {
			bp.ID = s.cfg.NewID("agp")
			bp.CreatedAt = now
			bp.UpdatedAt = now
		}
		if err := s.cfg.Store.Upsert(ctx, bp); err != nil {
			return err
		}
	}
	return nil
}

// SyncDisk reconciles on-disk user and project `.umbral/agents/*.md` files into SQLite so
// edits committed in Git or placed in `$XDG_CONFIG_HOME/umbral/agents/` are picked up cleanly.
func (s *Service) SyncDisk(ctx context.Context, repoRoot string) error {
	if s.cfg.Files == nil {
		return nil
	}
	if err := s.syncScopeDir(ctx, domain.ScopeUser, s.cfg.ConfigDir); err != nil {
		return err
	}
	if cleanRepo := strings.TrimSpace(repoRoot); cleanRepo != "" {
		if err := s.syncScopeDir(ctx, domain.ScopeProject, filepath.Clean(cleanRepo)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) syncScopeDir(ctx context.Context, scope domain.Scope, rootDir string) error {
	if strings.TrimSpace(rootDir) == "" {
		return nil
	}
	diskProfiles, err := s.cfg.Files.ScanScope(scope, rootDir)
	if err != nil {
		return err
	}
	now := s.nowMs()
	for _, dp := range diskProfiles {
		repoKey := ""
		if scope == domain.ScopeProject {
			repoKey = filepath.Clean(rootDir)
		}
		existing, err := s.cfg.Store.GetByKey(ctx, scope, repoKey, dp.Name)
		if err == nil {
			dp.ID = existing.ID
			dp.Enabled = existing.Enabled
			dp.CreatedAt = existing.CreatedAt
			dp.UpdatedAt = now
		} else {
			dp.ID = s.cfg.NewID("agp")
			dp.CreatedAt = now
			dp.UpdatedAt = now
		}
		if err := s.cfg.Store.Upsert(ctx, dp); err != nil {
			return err
		}
	}
	return nil
}

// Resolve finds the highest-precedence enabled profile matching name for repoRoot
// (project > user > builtin, REQ-AGP-001, REQ-AGP-005).
func (s *Service) Resolve(ctx context.Context, name, repoRoot string) (domain.Profile, error) {
	name = strings.ToLower(strings.TrimSpace(name))
	if err := domain.ValidName(name); err != nil {
		return domain.Profile{}, err
	}
	s.mu.Lock()
	_ = s.SyncBuiltins(ctx)
	_ = s.SyncDisk(ctx, repoRoot)
	s.mu.Unlock()

	all, err := s.cfg.Store.List(ctx)
	if err != nil {
		return domain.Profile{}, err
	}
	cleanRepo := ""
	if strings.TrimSpace(repoRoot) != "" {
		cleanRepo = filepath.Clean(repoRoot)
	}
	var best *domain.Profile
	bestRank := -1
	for i := range all {
		p := all[i]
		if p.Name != name || !p.Enabled {
			continue
		}
		if p.Scope == domain.ScopeProject && (cleanRepo == "" || filepath.Clean(p.RepoRoot) != cleanRepo) {
			continue
		}
		rank := domain.ScopeRank(p.Scope)
		if rank > bestRank {
			cp := p
			best = &cp
			bestRank = rank
		}
	}
	if best == nil {
		return domain.Profile{}, fmt.Errorf("%w: %s", domain.ErrNotFound, name)
	}
	return *best, nil
}

// List returns profiles matching filter, syncing built-ins and disk directories first.
func (s *Service) List(ctx context.Context, filter domain.ListFilter) ([]domain.Profile, error) {
	s.mu.Lock()
	if err := s.SyncBuiltins(ctx); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if err := s.SyncDisk(ctx, filter.RepoRoot); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	s.mu.Unlock()

	all, err := s.cfg.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	cleanRepo := ""
	if strings.TrimSpace(filter.RepoRoot) != "" {
		cleanRepo = filepath.Clean(filter.RepoRoot)
	}
	out := make([]domain.Profile, 0, len(all))
	for _, p := range all {
		if !filter.IncludeDisabled && !p.Enabled {
			continue
		}
		if filter.Mode != "" && p.Mode != filter.Mode && p.Mode != domain.ModeAll {
			continue
		}
		if p.Scope == domain.ScopeProject && cleanRepo != "" && filepath.Clean(p.RepoRoot) != cleanRepo {
			continue
		}
		if filter.WorkspaceID != "" && p.Scope == domain.ScopeProject && p.WorkspaceID != "" && p.WorkspaceID != filter.WorkspaceID {
			continue
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return domain.ScopeRank(out[i].Scope) > domain.ScopeRank(out[j].Scope)
	})
	return out, nil
}

// Get fetches a profile by ID or resolves by (name, repoRoot).
func (s *Service) Get(ctx context.Context, id, name, repoRoot string) (domain.Profile, error) {
	if strings.TrimSpace(id) != "" {
		return s.cfg.Store.GetByID(ctx, strings.TrimSpace(id))
	}
	return s.Resolve(ctx, name, repoRoot)
}

// Create validates, writes to disk (when FileStore is wired), persists to SQLite, and
// publishes `agent.profile_changed` (REQ-AGP-003).
func (s *Service) Create(ctx context.Context, p domain.CreateParams) (domain.Profile, error) {
	if p.Scope == "" {
		p.Scope = domain.ScopeUser
	}
	if p.Scope == domain.ScopeBuiltin {
		return domain.Profile{}, fmt.Errorf("%w: cannot create builtin scope profiles", domain.ErrValidation)
	}
	repoKey := ""
	writeRoot := s.cfg.ConfigDir
	if p.Scope == domain.ScopeProject {
		if strings.TrimSpace(p.RepoRoot) == "" {
			return domain.Profile{}, fmt.Errorf("%w: repo_root is required for project scope", domain.ErrValidation)
		}
		repoKey = filepath.Clean(p.RepoRoot)
		writeRoot = repoKey
	}

	now := s.nowMs()
	prof := domain.Profile{
		ID:              s.cfg.NewID("agp"),
		Name:            p.Name,
		Scope:           p.Scope,
		WorkspaceID:     p.WorkspaceID,
		RepoRoot:        repoKey,
		Mode:            p.Mode,
		Runtime:         p.Runtime,
		ACPAgent:        p.ACPAgent,
		Description:     p.Description,
		Model:           p.Model,
		ModelClass:      p.ModelClass,
		FallbackModels:  p.FallbackModels,
		LocalOnly:       p.LocalOnly,
		ReasoningEffort: p.ReasoningEffort,
		PermissionMode:  p.PermissionMode,
		Isolation:       p.Isolation,
		Tools:           p.Tools,
		DisallowedTools: p.DisallowedTools,
		Skills:          p.Skills,
		MCPServers:      p.MCPServers,
		Hooks:           p.Hooks,
		MaxSteps:        p.MaxSteps,
		BudgetTokens:    p.BudgetTokens,
		SystemPrompt:    p.SystemPrompt,
		Enabled:         true,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	prof.Normalize()
	if err := prof.Validate(); err != nil {
		return domain.Profile{}, err
	}
	prof.SHA256 = prof.CanonicalSHA256()

	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.cfg.Store.GetByKey(ctx, prof.Scope, prof.RepoRoot, prof.Name); err == nil {
		return domain.Profile{}, fmt.Errorf("%w: profile %q already exists in %s scope", domain.ErrConflict, prof.Name, prof.Scope)
	}
	if s.cfg.Files != nil && writeRoot != "" {
		fp, err := s.cfg.Files.WriteProfile(prof.Scope, writeRoot, prof)
		if err != nil {
			return domain.Profile{}, err
		}
		prof.FilePath = fp
	}
	if err := s.cfg.Store.Upsert(ctx, prof); err != nil {
		return domain.Profile{}, err
	}
	s.publish(ports.ProfileChanged{ID: prof.ID, Name: prof.Name, Scope: prof.Scope, Action: domain.ActionCreated})
	return prof, nil
}

// Update modifies an existing user or project profile atomically on disk and in SQLite.
func (s *Service) Update(ctx context.Context, p domain.UpdateParams) (domain.Profile, error) {
	if strings.TrimSpace(p.ID) == "" {
		return domain.Profile{}, fmt.Errorf("%w: id is required", domain.ErrValidation)
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	cur, err := s.cfg.Store.GetByID(ctx, p.ID)
	if err != nil {
		return domain.Profile{}, err
	}
	if cur.Scope == domain.ScopeBuiltin {
		return domain.Profile{}, domain.ErrBuiltinImmutable
	}

	if p.Mode != nil {
		cur.Mode = *p.Mode
	}
	if p.Runtime != nil {
		cur.Runtime = *p.Runtime
	}
	if p.ACPAgent != nil {
		cur.ACPAgent = *p.ACPAgent
	}
	if p.Description != nil {
		cur.Description = *p.Description
	}
	if p.Model != nil {
		cur.Model = *p.Model
	}
	if p.ModelClass != nil {
		cur.ModelClass = *p.ModelClass
	}
	if p.HasFallbacks {
		cur.FallbackModels = p.FallbackModels
	}
	if p.LocalOnly != nil {
		cur.LocalOnly = *p.LocalOnly
	}
	if p.ReasoningEffort != nil {
		cur.ReasoningEffort = *p.ReasoningEffort
	}
	if p.PermissionMode != nil {
		cur.PermissionMode = *p.PermissionMode
	}
	if p.Isolation != nil {
		cur.Isolation = *p.Isolation
	}
	if p.HasTools {
		cur.Tools = p.Tools
	}
	if p.HasDisallowed {
		cur.DisallowedTools = p.DisallowedTools
	}
	if p.HasSkills {
		cur.Skills = p.Skills
	}
	if p.HasMCPServers {
		cur.MCPServers = p.MCPServers
	}
	if p.HasHooks {
		cur.Hooks = p.Hooks
	}
	if p.MaxSteps != nil {
		cur.MaxSteps = *p.MaxSteps
	}
	if p.BudgetTokens != nil {
		cur.BudgetTokens = *p.BudgetTokens
	}
	if p.SystemPrompt != nil {
		cur.SystemPrompt = *p.SystemPrompt
	}

	cur.Normalize()
	if err := cur.Validate(); err != nil {
		return domain.Profile{}, err
	}
	cur.SHA256 = cur.CanonicalSHA256()
	cur.UpdatedAt = s.nowMs()

	writeRoot := s.cfg.ConfigDir
	if cur.Scope == domain.ScopeProject {
		writeRoot = cur.RepoRoot
	}
	if s.cfg.Files != nil && writeRoot != "" {
		fp, err := s.cfg.Files.WriteProfile(cur.Scope, writeRoot, cur)
		if err != nil {
			return domain.Profile{}, err
		}
		cur.FilePath = fp
	}
	if err := s.cfg.Store.Upsert(ctx, cur); err != nil {
		return domain.Profile{}, err
	}
	s.publish(ports.ProfileChanged{ID: cur.ID, Name: cur.Name, Scope: cur.Scope, Action: domain.ActionUpdated})
	return cur, nil
}

// SetEnabled enables or disables any profile (including built-ins, REQ-AGP-005).
func (s *Service) SetEnabled(ctx context.Context, id string, enabled bool) (domain.Profile, error) {
	if strings.TrimSpace(id) == "" {
		return domain.Profile{}, fmt.Errorf("%w: id is required", domain.ErrValidation)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	updated, err := s.cfg.Store.SetEnabled(ctx, id, enabled, s.nowMs())
	if err != nil {
		return domain.Profile{}, err
	}
	action := domain.ActionDisabled
	if enabled {
		action = domain.ActionEnabled
	}
	s.publish(ports.ProfileChanged{ID: updated.ID, Name: updated.Name, Scope: updated.Scope, Action: action})
	return updated, nil
}

// Delete removes a user or project profile from SQLite and disk; built-in profiles are immutable.
func (s *Service) Delete(ctx context.Context, id string) (bool, error) {
	if strings.TrimSpace(id) == "" {
		return false, fmt.Errorf("%w: id is required", domain.ErrValidation)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.cfg.Store.GetByID(ctx, id)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	if cur.Scope == domain.ScopeBuiltin {
		return false, domain.ErrBuiltinImmutable
	}
	if err := s.cfg.Store.Delete(ctx, id); err != nil {
		return false, err
	}
	if s.cfg.Files != nil && cur.FilePath != "" {
		_ = s.cfg.Files.DeleteProfile(cur.FilePath)
	}
	s.publish(ports.ProfileChanged{ID: cur.ID, Name: cur.Name, Scope: cur.Scope, Action: domain.ActionDeleted})
	return true, nil
}

// Import reads foreign agent files (e.g. `.claude/agents`, `.gemini/agents`, `.opencode/agents`)
// strictly read-only and saves canonical Umbral profiles into target scope (REQ-AGP-001).
func (s *Service) Import(ctx context.Context, p domain.ImportParams) (domain.ImportResult, error) {
	if s.cfg.Files == nil {
		return domain.ImportResult{}, errors.New("agentdefs: file store is not configured")
	}
	if p.Scope == "" {
		p.Scope = domain.ScopeUser
	}
	if p.Scope == domain.ScopeBuiltin {
		return domain.ImportResult{}, fmt.Errorf("%w: cannot import into builtin scope", domain.ErrValidation)
	}
	repoKey := ""
	writeRoot := s.cfg.ConfigDir
	if p.Scope == domain.ScopeProject {
		if strings.TrimSpace(p.RepoRoot) == "" {
			return domain.ImportResult{}, fmt.Errorf("%w: repo_root is required for project scope import", domain.ErrValidation)
		}
		repoKey = filepath.Clean(p.RepoRoot)
		writeRoot = repoKey
	}

	scanned, warnings, err := s.cfg.Files.ScanForeignPath(p.SourcePath)
	if err != nil {
		return domain.ImportResult{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowMs()
	var imported []domain.Profile
	for _, prof := range scanned {
		prof.Scope = p.Scope
		prof.RepoRoot = repoKey
		prof.Enabled = true
		prof.Normalize()
		if err := prof.Validate(); err != nil {
			warnings = append(warnings, fmt.Sprintf("skipped %s: %v", prof.Name, err))
			continue
		}
		prof.SHA256 = prof.CanonicalSHA256()
		existing, existsErr := s.cfg.Store.GetByKey(ctx, prof.Scope, prof.RepoRoot, prof.Name)
		if existsErr == nil && !p.Overwrite {
			warnings = append(warnings, fmt.Sprintf("skipped %s: already exists in %s scope (pass overwrite=true to replace)", prof.Name, prof.Scope))
			continue
		}
		if existsErr == nil {
			prof.ID = existing.ID
			prof.CreatedAt = existing.CreatedAt
		} else {
			prof.ID = s.cfg.NewID("agp")
			prof.CreatedAt = now
		}
		prof.UpdatedAt = now
		if writeRoot != "" {
			fp, err := s.cfg.Files.WriteProfile(prof.Scope, writeRoot, prof)
			if err != nil {
				return domain.ImportResult{}, err
			}
			prof.FilePath = fp
		}
		if err := s.cfg.Store.Upsert(ctx, prof); err != nil {
			return domain.ImportResult{}, err
		}
		s.publish(ports.ProfileChanged{ID: prof.ID, Name: prof.Name, Scope: prof.Scope, Action: domain.ActionImported})
		imported = append(imported, prof)
	}
	return domain.ImportResult{Imported: imported, Warnings: warnings}, nil
}

func (s *Service) nowMs() int64 { return s.cfg.Now().UnixMilli() }

func (s *Service) publish(ev ports.ProfileChanged) {
	if s.cfg.Bus != nil {
		s.cfg.Bus.Publish(ev)
	}
}
