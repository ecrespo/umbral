package background

import (
	"context"
	"sync"
	"time"

	"github.com/ecrespo/umbral/internal/background/domain"
	"github.com/ecrespo/umbral/internal/background/ports"
)

// RunWorker processes queued background jobs with up to cfg.MaxConcurrent workers until ctx
// is cancelled (REQ-BKG-001, REQ-BKG-002).
func (s *Service) RunWorker(ctx context.Context) {
	if s.cfg.Runner == nil {
		return
	}
	sem := make(chan struct{}, s.cfg.MaxConcurrent)
	var wg sync.WaitGroup
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()

	dispatch := func() {
		queued, err := s.cfg.Store.List(ctx, domain.StatusQueued, s.cfg.MaxConcurrent*2)
		if err != nil {
			return
		}
		for _, job := range queued {
			select {
			case <-ctx.Done():
				return
			case sem <- struct{}{}:
			default:
				return
			}
			// Mark running before launching goroutine so another tick cannot double-pick it.
			now := s.nowMs()
			job.Status = domain.StatusRunning
			job.StartedAt = &now
			job.UpdatedAt = now
			if err := s.cfg.Store.Update(ctx, job); err != nil {
				<-sem
				continue
			}
			jobCtx, cancel := context.WithTimeout(ctx, time.Duration(job.TimeoutS)*time.Second)
			s.mu.Lock()
			s.cancels[job.ID] = cancel
			s.mu.Unlock()

			wg.Add(1)
			go func(j domain.Job, jCtx context.Context, jCancel context.CancelFunc) {
				defer wg.Done()
				defer func() { <-sem }()
				defer jCancel()
				defer func() {
					s.mu.Lock()
					delete(s.cancels, j.ID)
					s.mu.Unlock()
				}()
				s.executeOne(jCtx, j)
			}(job, jobCtx, cancel)
		}
	}

	dispatch()
	for {
		select {
		case <-ctx.Done():
			wg.Wait()
			return
		case <-s.wakeup:
			dispatch()
		case <-ticker.C:
			dispatch()
		}
	}
}

func (s *Service) executeOne(ctx context.Context, job domain.Job) {
	res := s.cfg.Runner.RunJob(ctx, ports.ExecutionRequest{
		JobID:           job.ID,
		Title:           job.Title,
		Prompt:          job.Prompt,
		CWD:             job.CWD,
		WorkspaceID:     job.WorkspaceID,
		Mode:            job.Mode,
		MaxSteps:        job.MaxSteps,
		BudgetTokens:    job.BudgetTokens,
		MaxCostMicroUSD: job.MaxCostMicroUSD,
	})

	persistCtx := context.WithoutCancel(ctx)
	latest, err := s.cfg.Store.Get(persistCtx, job.ID)
	if err != nil {
		return
	}
	if res.ThreadID != "" {
		latest.ThreadID = res.ThreadID
	}
	if res.WorktreeID != "" {
		latest.WorktreeID = res.WorktreeID
	}
	now := s.nowMs()
	latest.UpdatedAt = now

	// Respect external Pause or Cancel transitions made while the job was executing.
	if latest.Status == domain.StatusPaused || latest.Status == domain.StatusCancelled {
		_ = s.cfg.Store.Update(persistCtx, latest)
		return
	}

	latest.EndedAt = &now
	switch {
	case res.Err != nil:
		latest.Status = domain.StatusFailed
		latest.Error = res.Err.Error()
	case ctx.Err() != nil:
		latest.Status = domain.StatusFailed
		latest.Error = ctx.Err().Error()
	case res.StopReason == "cancelled":
		latest.Status = domain.StatusCancelled
	default:
		latest.Status = domain.StatusCompleted
	}
	_ = s.cfg.Store.Update(persistCtx, latest)
	s.notify()
}
