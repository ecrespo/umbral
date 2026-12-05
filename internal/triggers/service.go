// Package triggers implements Loop 3 opt-in local event-driven automation with mandatory
// guardrails: disabled-by-default creation, per-trigger hourly rate limits, deduplication
// windows, per-run cost/step caps, offline respect, audit logging, and a strict policy floor
// forbidding full-auto (REQ-TRG-001, REQ-TRG-002).
package triggers

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/triggers/domain"
	"github.com/ecrespo/umbral/internal/triggers/ports"
)

// ErrBudgetCapExceeded may be wrapped by ThreadLauncher to signal a per-run cost/budget breach.
var ErrBudgetCapExceeded = errors.New("triggers: budget cap exceeded")

// Config wires the triggers service via its ports.
type Config struct {
	Store      ports.Store
	Launcher   ports.ThreadLauncher
	Offline    ports.OfflinePolicy
	NewID      func(prefix string) string
	Now        func() time.Time
	DefaultCWD string
}

// Service implements ports.Service.
type Service struct {
	cfg     Config
	mu      sync.Mutex
	dedupAt map[string]int64 // "<trigger_id>|<dedup_key>" -> epoch ms
}

var _ ports.Service = (*Service)(nil)

// NewService constructs the Loop 3 triggers service.
func NewService(cfg Config) (*Service, error) {
	if cfg.Store == nil {
		return nil, errors.New("triggers: Store is required")
	}
	if cfg.NewID == nil {
		return nil, errors.New("triggers: NewID is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Service{
		cfg:     cfg,
		dedupAt: map[string]int64{},
	}, nil
}

// Add validates and persists a new trigger, ALWAYS disabled by default (REQ-TRG-002).
func (s *Service) Add(ctx context.Context, p domain.CreateParams) (domain.Trigger, error) {
	p, err := p.Validate()
	if err != nil {
		return domain.Trigger{}, err
	}
	t := domain.Trigger{
		ID:              s.cfg.NewID("trg"),
		Name:            p.Name,
		Kind:            p.Kind,
		Filter:          p.Filter,
		PromptTemplate:  p.PromptTemplate,
		WorkspaceID:     p.WorkspaceID,
		Mode:            p.Mode,
		MaxCostMicroUSD: *p.MaxCostMicroUSD,
		RateLimitPerHr:  p.RateLimitPerHr,
		Enabled:         false, // REQ-TRG-002: disabled by default on creation.
		CreatedAt:       s.nowMs(),
	}
	if err := s.cfg.Store.CreateTrigger(ctx, t); err != nil {
		return domain.Trigger{}, err
	}
	return t, nil
}

// List returns all configured triggers.
func (s *Service) List(ctx context.Context) ([]domain.Trigger, error) {
	return s.cfg.Store.ListTriggers(ctx)
}

// Enable enables an existing trigger by ID or name.
func (s *Service) Enable(ctx context.Context, idOrName string) (domain.Trigger, error) {
	return s.cfg.Store.SetEnabled(ctx, idOrName, true)
}

// Disable disables an existing trigger by ID or name.
func (s *Service) Disable(ctx context.Context, idOrName string) (domain.Trigger, error) {
	return s.cfg.Store.SetEnabled(ctx, idOrName, false)
}

// Remove deletes a trigger by ID or name.
func (s *Service) Remove(ctx context.Context, idOrName string) error {
	return s.cfg.Store.DeleteTrigger(ctx, idOrName)
}

// Runs lists audit log entries for a trigger (or all triggers if triggerID is empty).
func (s *Service) Runs(ctx context.Context, triggerID string, limit int) ([]domain.TriggerRun, error) {
	if limit <= 0 {
		limit = 50
	}
	if triggerID != "" {
		// Resolve name -> id if caller passed trigger name.
		if t, err := s.cfg.Store.GetTrigger(ctx, triggerID); err == nil {
			triggerID = t.ID
		}
	}
	return s.cfg.Store.ListRuns(ctx, triggerID, limit)
}

// Evaluate checks an incoming local event against all enabled triggers, enforcing dedup,
// offline policy, hourly rate limits, policy floor, and per-run cost/step caps, and persists
// every non-deduped attempt into `trigger_runs`.
func (s *Service) Evaluate(ctx context.Context, ev domain.Event) ([]domain.TriggerRun, error) {
	all, err := s.cfg.Store.ListTriggers(ctx)
	if err != nil {
		return nil, err
	}
	var runs []domain.TriggerRun
	for _, trig := range all {
		if !trig.Enabled || !trig.Matches(ev) {
			continue
		}
		if s.isDuplicate(trig, ev) {
			continue
		}
		run, err := s.fireOne(ctx, trig, ev)
		if err != nil {
			return runs, err
		}
		runs = append(runs, run)
	}
	return runs, nil
}

func (s *Service) fireOne(ctx context.Context, trig domain.Trigger, ev domain.Event) (domain.TriggerRun, error) {
	now := s.nowMs()
	run := domain.TriggerRun{
		ID:        s.cfg.NewID("trr"),
		TriggerID: trig.ID,
		CreatedAt: now,
	}

	// Defense-in-depth policy floor check (REQ-TRG-002): never allow full-auto.
	if trig.Mode == secdomain.ModeFullAuto || (trig.Mode != secdomain.ModeAsk && trig.Mode != secdomain.ModeNormal && trig.Mode != secdomain.ModeAutoEdit) {
		run.Status = domain.RunError
		run.Reason = fmt.Sprintf("policy floor refused forbidden mode %q", trig.Mode)
		return run, s.cfg.Store.RecordRun(ctx, run)
	}

	// Offline respect (REQ-TRG-002): when router.offline = true and no local model can serve,
	// skip cleanly and audit as skipped_offline.
	if s.cfg.Offline != nil && s.cfg.Offline.IsOffline() && !s.cfg.Offline.HasLocalModel() {
		run.Status = domain.RunSkippedOffline
		run.Reason = "router.offline is enabled with no local model available"
		return run, s.cfg.Store.RecordRun(ctx, run)
	}

	// Hourly rate limit (REQ-TRG-002).
	since := now - int64(time.Hour/time.Millisecond)
	recent, err := s.cfg.Store.CountLaunchedSince(ctx, trig.ID, since)
	if err != nil {
		return domain.TriggerRun{}, err
	}
	if recent >= trig.RateLimitPerHr {
		run.Status = domain.RunRateLimited
		run.Reason = fmt.Sprintf("hourly rate limit reached (%d/%d)", recent, trig.RateLimitPerHr)
		return run, s.cfg.Store.RecordRun(ctx, run)
	}

	if s.cfg.Launcher == nil {
		run.Status = domain.RunError
		run.Reason = "thread launcher is not configured"
		return run, s.cfg.Store.RecordRun(ctx, run)
	}

	cwd := ev.CWD
	if cwd == "" {
		cwd = trig.Filter.CWD
	}
	if cwd == "" {
		cwd = s.cfg.DefaultCWD
	}
	wsID := ev.WorkspaceID
	if wsID == "" {
		wsID = trig.WorkspaceID
	}

	threadID, launchErr := s.cfg.Launcher.LaunchTriggeredThread(ctx, ports.LaunchRequest{
		TriggerID:       trig.ID,
		TriggerName:     trig.Name,
		WorkspaceID:     wsID,
		CWD:             cwd,
		Mode:            trig.Mode,
		Prompt:          trig.RenderPrompt(ev),
		MaxSteps:        trig.Filter.EffectiveMaxSteps(),
		MaxCostMicroUSD: trig.MaxCostMicroUSD,
	})
	if launchErr != nil {
		if errors.Is(launchErr, ErrBudgetCapExceeded) {
			run.Status = domain.RunBudgetExceeded
		} else {
			run.Status = domain.RunError
		}
		run.Reason = launchErr.Error()
		return run, s.cfg.Store.RecordRun(ctx, run)
	}

	run.Status = domain.RunLaunched
	run.ThreadID = threadID
	return run, s.cfg.Store.RecordRun(ctx, run)
}

func (s *Service) isDuplicate(trig domain.Trigger, ev domain.Event) bool {
	key := ev.DedupKey
	if key == "" {
		key = fmt.Sprintf("%s|%s|%d|%s|%s", ev.Kind, ev.Command, ev.ExitCode, ev.Path, ev.Branch)
	}
	fullKey := trig.ID + "|" + key
	now := s.nowMs()
	windowMs := int64(trig.Filter.EffectiveDedupWindowS()) * 1000

	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := s.dedupAt[fullKey]; ok && now-prev < windowMs {
		return true
	}
	s.dedupAt[fullKey] = now
	return false
}

func (s *Service) nowMs() int64 {
	return s.cfg.Now().UnixMilli()
}
