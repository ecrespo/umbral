// Package hooks implements Umbral's declarative lifecycle hooks engine with canonical SHA-256
// trust pinning (DD-039, REQ-HOK-001..006). Project-scoped and imported hooks are strictly
// held in `held` / `stale_digest` state until explicitly pinned by the user via `Trust`.
package hooks

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ecrespo/umbral/internal/hooks/domain"
	"github.com/ecrespo/umbral/internal/hooks/ports"
)

const prefixHook = "hok"

// Config wires Service via its ports.
type Config struct {
	Store     ports.Store
	Loader    ports.ConfigLoader
	Runner    ports.Runner
	Bus       ports.Publisher
	Tracer    ports.Tracer
	ConfigDir string
	NewID     func(prefix string) string
	Now       func() time.Time
}

// Service implements ports.Service and ports.Dispatcher.
type Service struct {
	cfg Config
	mu  sync.Mutex
}

var (
	_ ports.Service    = (*Service)(nil)
	_ ports.Dispatcher = (*Service)(nil)
)

// NewService builds the declarative lifecycle hooks service.
func NewService(cfg Config) (*Service, error) {
	if cfg.Store == nil {
		return nil, errors.New("hooks: Store is required")
	}
	if cfg.NewID == nil {
		return nil, errors.New("hooks: NewID is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Service{cfg: cfg}, nil
}

func (s *Service) now() int64 { return s.cfg.Now().UnixMilli() }

func (s *Service) publishChanged(h domain.Hook, action string, trust domain.TrustState) {
	if s.cfg.Bus == nil {
		return
	}
	s.cfg.Bus.Publish(ports.HookChanged{
		ID:         h.ID,
		Name:       h.Name,
		Scope:      h.Scope,
		Action:     action,
		TrustState: trust,
	})
}

func (s *Service) publishExecuted(h domain.Hook, threadID string, res domain.ExecResult) {
	if s.cfg.Bus == nil {
		return
	}
	s.cfg.Bus.Publish(ports.HookExecuted{
		HookID:     h.ID,
		Name:       h.Name,
		Event:      h.Event,
		ThreadID:   threadID,
		Decision:   res.Decision,
		DurationMs: res.DurationMs,
		Blocked:    res.Blocked,
	})
}

// syncFromDisk refreshes hooks from user `$XDG_CONFIG_HOME/umbral/hooks.toml` and (when
// repoRoot is non-empty) project `<repoRoot>/.umbral/hooks.toml`, recomputing canonical
// SHA-256 digests over both definitions and referenced local scripts (REQ-HOK-001, REQ-HOK-004).
func (s *Service) syncFromDisk(ctx context.Context, repoRoot string) error {
	if s.cfg.Loader == nil {
		return nil
	}
	syncScope := func(scope domain.Scope, dir string) error {
		if strings.TrimSpace(dir) == "" {
			return nil
		}
		found, err := s.cfg.Loader.LoadScope(scope, dir)
		if err != nil {
			return err
		}
		now := s.now()
		for _, h := range found {
			if err := h.Validate(); err != nil {
				continue
			}
			existing, getErr := s.cfg.Store.GetByKey(ctx, h.Scope, h.RepoRoot, h.AgentName, h.Name)
			if getErr == nil {
				h.ID = existing.ID
				h.CreatedAt = existing.CreatedAt
				// Preserve explicit enable/disable toggle from SQLite unless file explicitly disabled it.
				if !existing.Enabled {
					h.Enabled = false
				}
				h.UpdatedAt = now
			} else {
				h.ID = s.cfg.NewID(prefixHook)
				h.CreatedAt = now
				h.UpdatedAt = now
			}
			if err := s.cfg.Store.Upsert(ctx, h); err != nil {
				return err
			}
		}
		return nil
	}
	if err := syncScope(domain.ScopeUser, s.cfg.ConfigDir); err != nil {
		return err
	}
	if strings.TrimSpace(repoRoot) != "" {
		if err := syncScope(domain.ScopeProject, filepath.Clean(repoRoot)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) recomputeDigest(h domain.Hook) domain.Hook {
	var scriptBytes []byte
	if s.cfg.Loader != nil && h.HandlerType == domain.HandlerCommand {
		scriptBytes = s.cfg.Loader.ReadReferencedScript(h.RepoRoot, h.Command)
	}
	h.SHA256 = domain.CanonicalDigest(h, scriptBytes)
	return h
}

func (s *Service) toView(ctx context.Context, h domain.Hook) (domain.HookView, error) {
	// Always recompute canonical digest over current local script bytes so edits to a script
	// on disk immediately flip TrustTrusted -> TrustStaleDigest (REQ-HOK-004).
	h = s.recomputeDigest(h)
	rec, ok, err := s.cfg.Store.GetTrust(ctx, h.ID)
	if err != nil {
		return domain.HookView{}, err
	}
	var pinned string
	var trustedAt int64
	if ok {
		pinned = rec.TrustedSHA256
		trustedAt = rec.TrustedAt
	}
	return domain.HookView{
		Hook:          h,
		TrustState:    domain.TrustStateFor(h, pinned),
		TrustedSHA256: pinned,
		TrustedAt:     trustedAt,
	}, nil
}

// List returns all hooks matching filter, synced with disk and annotated with live trust state.
func (s *Service) List(ctx context.Context, filter domain.ListFilter) ([]domain.HookView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.syncFromDisk(ctx, filter.RepoRoot); err != nil {
		return nil, err
	}
	all, err := s.cfg.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	cleanRepo := ""
	if strings.TrimSpace(filter.RepoRoot) != "" {
		cleanRepo = filepath.Clean(filter.RepoRoot)
	}
	var out []domain.HookView
	for _, h := range all {
		if !filter.IncludeDisabled && !h.Enabled {
			continue
		}
		if filter.Event != "" && h.Event != filter.Event {
			continue
		}
		if filter.AgentName != "" && h.AgentName != filter.AgentName {
			continue
		}
		if cleanRepo != "" && h.Scope == domain.ScopeProject && filepath.Clean(h.RepoRoot) != cleanRepo {
			continue
		}
		v, err := s.toView(ctx, h)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Scope != out[j].Scope {
			return out[i].Scope < out[j].Scope
		}
		if out[i].Event != out[j].Event {
			return out[i].Event < out[j].Event
		}
		return out[i].Name < out[j].Name
	})
	if out == nil {
		out = []domain.HookView{}
	}
	return out, nil
}

// Get returns a single hook by ID with its current SHA-256 trust state.
func (s *Service) Get(ctx context.Context, id string) (domain.HookView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, err := s.cfg.Store.GetByID(ctx, strings.TrimSpace(id))
	if err != nil {
		return domain.HookView{}, err
	}
	return s.toView(ctx, h)
}

// Create validates, persists to SQLite + hooks.toml, and announces a new hook (`hook.create`).
// Project-scoped hooks created by the user start in `held` state until explicitly pinned via `Trust`.
func (s *Service) Create(ctx context.Context, p domain.CreateParams) (domain.HookView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	h := domain.Hook{
		ID:             s.cfg.NewID(prefixHook),
		Name:           p.Name,
		Scope:          p.Scope,
		RepoRoot:       strings.TrimSpace(p.RepoRoot),
		AgentName:      strings.TrimSpace(p.AgentName),
		Event:          p.Event,
		Matcher:        p.Matcher,
		HandlerType:    p.HandlerType,
		Command:        p.Command,
		PromptTemplate: p.PromptTemplate,
		Model:          p.Model,
		ModelClass:     p.ModelClass,
		LocalOnly:      p.LocalOnly,
		WasmPlugin:     p.WasmPlugin,
		TimeoutMs:      p.TimeoutMs,
		FailMode:       p.FailMode,
		Enabled:        true,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	if h.RepoRoot != "" {
		h.RepoRoot = filepath.Clean(h.RepoRoot)
	}
	h.Normalize()
	if err := h.Validate(); err != nil {
		return domain.HookView{}, err
	}
	if _, err := s.cfg.Store.GetByKey(ctx, h.Scope, h.RepoRoot, h.AgentName, h.Name); err == nil {
		return domain.HookView{}, fmt.Errorf("%w: hook %q already exists in scope %s", domain.ErrConflict, h.Name, h.Scope)
	}
	h = s.recomputeDigest(h)
	if err := s.cfg.Store.Upsert(ctx, h); err != nil {
		return domain.HookView{}, err
	}
	if err := s.flushScopeLocked(ctx, h.Scope, h.RepoRoot); err != nil {
		return domain.HookView{}, err
	}
	view, err := s.toView(ctx, h)
	if err != nil {
		return domain.HookView{}, err
	}
	s.publishChanged(view.Hook, domain.ActionCreated, view.TrustState)
	return view, nil
}

// Update modifies a hook's fields, recomputes its SHA-256 digest (automatically invalidating
// any prior project trust pin -> `stale_digest`), persists to SQLite + disk, and publishes `hook.changed`.
func (s *Service) Update(ctx context.Context, p domain.UpdateParams) (domain.HookView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, err := s.cfg.Store.GetByID(ctx, strings.TrimSpace(p.ID))
	if err != nil {
		return domain.HookView{}, err
	}
	if p.Event != nil {
		h.Event = *p.Event
	}
	if p.Matcher != nil {
		h.Matcher = *p.Matcher
	}
	if p.HandlerType != nil {
		h.HandlerType = *p.HandlerType
	}
	if p.Command != nil {
		h.Command = *p.Command
	}
	if p.PromptTemplate != nil {
		h.PromptTemplate = *p.PromptTemplate
	}
	if p.Model != nil {
		h.Model = *p.Model
	}
	if p.ModelClass != nil {
		h.ModelClass = *p.ModelClass
	}
	if p.LocalOnly != nil {
		h.LocalOnly = *p.LocalOnly
	}
	if p.WasmPlugin != nil {
		h.WasmPlugin = *p.WasmPlugin
	}
	if p.TimeoutMs != nil {
		h.TimeoutMs = *p.TimeoutMs
	}
	if p.FailMode != nil {
		h.FailMode = *p.FailMode
	}
	h.Normalize()
	if err := h.Validate(); err != nil {
		return domain.HookView{}, err
	}
	h = s.recomputeDigest(h)
	h.UpdatedAt = s.now()
	if err := s.cfg.Store.Upsert(ctx, h); err != nil {
		return domain.HookView{}, err
	}
	if err := s.flushScopeLocked(ctx, h.Scope, h.RepoRoot); err != nil {
		return domain.HookView{}, err
	}
	view, err := s.toView(ctx, h)
	if err != nil {
		return domain.HookView{}, err
	}
	s.publishChanged(view.Hook, domain.ActionUpdated, view.TrustState)
	return view, nil
}

// SetEnabled toggles a hook's enabled state.
func (s *Service) SetEnabled(ctx context.Context, id string, enabled bool) (domain.HookView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, err := s.cfg.Store.SetEnabled(ctx, strings.TrimSpace(id), enabled, s.now())
	if err != nil {
		return domain.HookView{}, err
	}
	if err := s.flushScopeLocked(ctx, h.Scope, h.RepoRoot); err != nil {
		return domain.HookView{}, err
	}
	view, err := s.toView(ctx, h)
	if err != nil {
		return domain.HookView{}, err
	}
	action := domain.ActionDisabled
	if enabled {
		action = domain.ActionEnabled
	}
	s.publishChanged(view.Hook, action, view.TrustState)
	return view, nil
}

// Trust pins the canonical SHA-256 digest of a project/agent hook (REQ-HOK-004, REQ-HOK-005).
// Fails with ErrConflict if expectedSHA256 does not match the current on-disk/definition digest
// (preventing TOCTOU attacks between preview and approval).
func (s *Service) Trust(ctx context.Context, id, expectedSHA256 string) (domain.HookView, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, err := s.cfg.Store.GetByID(ctx, strings.TrimSpace(id))
	if err != nil {
		return domain.HookView{}, err
	}
	// Refresh from disk for project hooks so any edit right before Trust is caught!
	if h.Scope == domain.ScopeProject && h.RepoRoot != "" {
		_ = s.syncFromDisk(ctx, h.RepoRoot)
		if refreshed, rErr := s.cfg.Store.GetByID(ctx, h.ID); rErr == nil {
			h = refreshed
		}
	}
	h = s.recomputeDigest(h)
	expected := strings.TrimSpace(expectedSHA256)
	if expected == "" {
		return domain.HookView{}, fmt.Errorf("%w: expected_sha256 is required", domain.ErrValidation)
	}
	if expected != h.SHA256 {
		return domain.HookView{}, fmt.Errorf("%w: hook digest changed (expected %s, actual %s); inspect again before trusting", domain.ErrConflict, expected, h.SHA256)
	}
	now := s.now()
	if err := s.cfg.Store.Upsert(ctx, h); err != nil {
		return domain.HookView{}, err
	}
	if err := s.cfg.Store.SetTrust(ctx, ports.TrustRecord{
		HookID:        h.ID,
		TrustedSHA256: h.SHA256,
		TrustedAt:     now,
	}); err != nil {
		return domain.HookView{}, err
	}
	view, err := s.toView(ctx, h)
	if err != nil {
		return domain.HookView{}, err
	}
	s.publishChanged(view.Hook, domain.ActionTrusted, view.TrustState)
	return view, nil
}

// Delete removes a hook from SQLite and updates its scope's hooks.toml.
func (s *Service) Delete(ctx context.Context, id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, err := s.cfg.Store.GetByID(ctx, strings.TrimSpace(id))
	if err != nil {
		return false, err
	}
	if err := s.cfg.Store.Delete(ctx, h.ID); err != nil {
		return false, err
	}
	if err := s.flushScopeLocked(ctx, h.Scope, h.RepoRoot); err != nil {
		return false, err
	}
	s.publishChanged(h, domain.ActionDeleted, domain.TrustHeld)
	return true, nil
}

// Import imports hooks read-only from `.claude/settings.json` or `.gemini/settings.json`
// into project scope, always holding them untrusted until SHA-256 pinned (REQ-HOK-001, REQ-HOK-004).
func (s *Service) Import(ctx context.Context, p domain.ImportParams) (domain.ImportResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.Loader == nil {
		return domain.ImportResult{}, fmt.Errorf("%w: hook config loader not configured", domain.ErrValidation)
	}
	if strings.TrimSpace(p.SourcePath) == "" || strings.TrimSpace(p.RepoRoot) == "" {
		return domain.ImportResult{}, fmt.Errorf("%w: source_path and repo_root are required", domain.ErrValidation)
	}
	found, warnings, err := s.cfg.Loader.ImportForeign(p.SourcePath, filepath.Clean(p.RepoRoot))
	if err != nil {
		return domain.ImportResult{}, err
	}
	now := s.now()
	var views []domain.HookView
	for _, h := range found {
		h.ID = s.cfg.NewID(prefixHook)
		h.CreatedAt = now
		h.UpdatedAt = now
		if existing, getErr := s.cfg.Store.GetByKey(ctx, h.Scope, h.RepoRoot, h.AgentName, h.Name); getErr == nil {
			h.ID = existing.ID
			h.CreatedAt = existing.CreatedAt
		}
		if err := s.cfg.Store.Upsert(ctx, h); err != nil {
			return domain.ImportResult{}, err
		}
		// Imported foreign hooks MUST be held untrusted until explicitly pinned.
		_ = s.cfg.Store.DeleteTrust(ctx, h.ID)
		v, err := s.toView(ctx, h)
		if err != nil {
			return domain.ImportResult{}, err
		}
		s.publishChanged(v.Hook, domain.ActionImported, v.TrustState)
		views = append(views, v)
	}
	if views == nil {
		views = []domain.HookView{}
	}
	if warnings == nil {
		warnings = []string{}
	}
	return domain.ImportResult{Imported: views, Warnings: warnings}, nil
}

// TestHook executes a single hook deterministically against a synthetic payload (`hook.test`,
// REQ-HOK-005). Refuses to execute an untrusted/stale project hook unless trusted first!
func (s *Service) TestHook(ctx context.Context, id string, payload domain.Payload) (domain.ExecResult, error) {
	view, err := s.Get(ctx, id)
	if err != nil {
		return domain.ExecResult{}, err
	}
	if view.TrustState != domain.TrustTrusted {
		return domain.ExecResult{
			HookID:        view.ID,
			HookName:      view.Name,
			Event:         view.Event,
			Decision:      domain.DecisionBlock,
			Reason:        fmt.Sprintf("hook %q is %s (sha256=%s); trust it before running", view.Name, view.TrustState, view.SHA256),
			Blocked:       true,
			HeldUntrusted: true,
		}, fmt.Errorf("%w: %s (%s)", domain.ErrUntrusted, view.Name, view.TrustState)
	}
	if s.cfg.Runner == nil {
		return domain.ExecResult{}, errors.New("hooks: runner is not configured")
	}
	if payload.SchemaVersion == 0 {
		payload.SchemaVersion = domain.SchemaVersion
	}
	if payload.Event == "" {
		payload.Event = view.Event
	}
	if payload.TimestampMs == 0 {
		payload.TimestampMs = s.now()
	}
	return s.execOne(ctx, view.Hook, payload)
}

// Dispatch evaluates all enabled, matching hooks for event. Project hooks whose SHA-256 digest
// is not pinned (or became stale after an edit) are strictly held, NEVER executed, and reported
// via `hook.changed` (REQ-HOK-004).
func (s *Service) Dispatch(ctx context.Context, event domain.Event, repoRoot, matchTarget string, payload domain.Payload) (domain.DispatchResult, error) {
	views, err := s.List(ctx, domain.ListFilter{
		RepoRoot:        repoRoot,
		Event:           event,
		IncludeDisabled: false,
	})
	if err != nil {
		return domain.DispatchResult{Decision: domain.DecisionAllow}, err
	}
	if payload.SchemaVersion == 0 {
		payload.SchemaVersion = domain.SchemaVersion
	}
	if payload.Event == "" {
		payload.Event = event
	}
	if payload.TimestampMs == 0 {
		payload.TimestampMs = s.now()
	}

	out := domain.DispatchResult{Decision: domain.DecisionAllow}
	for _, v := range views {
		if v.Scope == domain.ScopeAgent && v.AgentName != "" && payload.AgentProfile != "" && v.AgentName != payload.AgentProfile {
			continue
		}
		if !domain.Matches(v.Matcher, matchTarget) {
			continue
		}
		if v.TrustState != domain.TrustTrusted {
			out.HeldHooks = append(out.HeldHooks, v.ID)
			s.publishChanged(v.Hook, domain.ActionHeld, v.TrustState)
			out.Results = append(out.Results, domain.ExecResult{
				HookID:        v.ID,
				HookName:      v.Name,
				Event:         v.Event,
				Decision:      domain.DecisionAllow,
				Reason:        fmt.Sprintf("held untrusted (%s)", v.TrustState),
				HeldUntrusted: true,
			})
			continue
		}
		if s.cfg.Runner == nil {
			continue
		}
		res, execErr := s.execOne(ctx, v.Hook, payload)
		if execErr != nil {
			if v.FailMode == domain.FailClosed {
				res.Decision = domain.DecisionBlock
				res.Blocked = true
				if res.Reason == "" {
					res.Reason = execErr.Error()
				}
			} else {
				res.Decision = domain.DecisionAllow
			}
		}
		out.Results = append(out.Results, res)
		s.publishExecuted(v.Hook, payload.ThreadID, res)
		if res.SystemMessage != "" {
			out.SystemMessages = append(out.SystemMessages, res.SystemMessage)
		}
		if len(res.UpdatedInput) > 0 {
			out.UpdatedInput = res.UpdatedInput
			payload.ToolInput = res.UpdatedInput
		}
		if res.Blocked || res.Decision == domain.DecisionDeny || res.Decision == domain.DecisionBlock {
			out.Decision = res.Decision
			if out.Decision == "" || out.Decision == domain.DecisionAllow {
				out.Decision = domain.DecisionBlock
			}
			out.Blocked = true
			out.Reason = res.Reason
			return out, nil
		}
		if res.Decision == domain.DecisionAsk && out.Decision == domain.DecisionAllow {
			out.Decision = domain.DecisionAsk
			out.Reason = res.Reason
		}
	}
	return out, nil
}

func (s *Service) execOne(ctx context.Context, h domain.Hook, payload domain.Payload) (domain.ExecResult, error) {
	spanCtx := ctx
	endSpan := func(domain.ExecResult, error) {}
	if s.cfg.Tracer != nil {
		spanCtx, endSpan = s.cfg.Tracer.StartHookSpan(ctx, h, payload.ThreadID)
	}
	res, err := s.cfg.Runner.Execute(spanCtx, h, payload)
	endSpan(res, err)
	return res, err
}

func (s *Service) flushScopeLocked(ctx context.Context, scope domain.Scope, repoRoot string) error {
	if s.cfg.Loader == nil || scope == domain.ScopeAgent {
		return nil
	}
	var rootDir string
	switch scope {
	case domain.ScopeUser:
		rootDir = s.cfg.ConfigDir
	case domain.ScopeProject:
		rootDir = repoRoot
	}
	if strings.TrimSpace(rootDir) == "" {
		return nil
	}
	all, err := s.cfg.Store.List(ctx)
	if err != nil {
		return err
	}
	var scoped []domain.Hook
	for _, h := range all {
		if h.Scope != scope {
			continue
		}
		if scope == domain.ScopeProject && filepath.Clean(h.RepoRoot) != filepath.Clean(repoRoot) {
			continue
		}
		scoped = append(scoped, h)
	}
	fp, err := s.cfg.Loader.SaveScope(scope, rootDir, scoped)
	if err != nil {
		return err
	}
	for _, h := range scoped {
		if h.FilePath != fp {
			h.FilePath = fp
			_ = s.cfg.Store.Upsert(ctx, h)
		}
	}
	return nil
}
