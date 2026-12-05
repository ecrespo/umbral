// Package sources implements local Loop 3 event source adapters for internal/triggers:
// failed user command blocks (bus subscriber), local 5-field cron schedules, and git/fs hooks
// (REQ-TRG-001).
package sources

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/bus"
	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/triggers/domain"
	"github.com/ecrespo/umbral/internal/triggers/ports"
)

// BlockSubscriber listens to `block.closed` events on the daemon bus and evaluates
// `block_failed` triggers for user-originated non-zero/non-SIGINT commands (REQ-TRG-001).
type BlockSubscriber struct {
	bus *bus.Bus
	svc ports.Service
}

// NewBlockSubscriber creates a failed-block bus listener.
func NewBlockSubscriber(b *bus.Bus, svc ports.Service) *BlockSubscriber {
	return &BlockSubscriber{bus: b, svc: svc}
}

// Run blocks until ctx is cancelled, forwarding eligible failed user blocks to triggers.Service.
func (s *BlockSubscriber) Run(ctx context.Context) {
	if s.bus == nil || s.svc == nil {
		return
	}
	sub := s.bus.SubscribeBuffered(64, sessports.KindBlockClosed)
	defer sub.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case raw, ok := <-sub.C():
			if !ok {
				return
			}
			bc, ok := raw.(sessports.BlockClosed)
			if !ok {
				continue
			}
			s.HandleBlock(ctx, bc.Block)
		}
	}
}

// HandleBlock evaluates one closed block synchronously. Agent-originated blocks are ignored to
// prevent recursive trigger feedback loops, and exit codes 0 and 130 (Ctrl+C) are skipped.
func (s *BlockSubscriber) HandleBlock(ctx context.Context, b sessdomain.Block) []domain.TriggerRun {
	if s.svc == nil {
		return nil
	}
	if b.Origin != sessdomain.OriginUser {
		return nil
	}
	if b.ExitCode == nil || *b.ExitCode == 0 || *b.ExitCode == 130 {
		return nil
	}
	ev := domain.Event{
		Kind:     domain.KindBlockFailed,
		CWD:      b.CWD,
		Command:  b.Command,
		ExitCode: *b.ExitCode,
		BlockID:  b.ID,
		DedupKey: fmt.Sprintf("block|%s|%d|%s", b.Command, *b.ExitCode, b.CWD),
	}
	runs, _ := s.svc.Evaluate(ctx, ev)
	return runs
}

// CronRunner evaluates enabled local `cron` triggers against 5-field cron schedules
// (`min hour dom month dow`, pure-Go, zero network).
type CronRunner struct {
	svc ports.Service
}

// NewCronRunner constructs a local cron evaluator.
func NewCronRunner(svc ports.Service) *CronRunner {
	return &CronRunner{svc: svc}
}

// Tick evaluates all enabled cron triggers whose schedule matches now (minute granularity).
func (c *CronRunner) Tick(ctx context.Context, now time.Time) ([]domain.TriggerRun, error) {
	if c.svc == nil {
		return nil, nil
	}
	all, err := c.svc.List(ctx)
	if err != nil {
		return nil, err
	}
	minuteKey := now.UTC().Format("2006-01-02T15:04")
	var fired []domain.TriggerRun
	for _, t := range all {
		if !t.Enabled || t.Kind != domain.KindCron {
			continue
		}
		if !CronMatches(t.Filter.Schedule, now) {
			continue
		}
		runs, err := c.svc.Evaluate(ctx, domain.Event{
			Kind:        domain.KindCron,
			WorkspaceID: t.WorkspaceID,
			CWD:         t.Filter.CWD,
			Summary:     t.Filter.Schedule,
			DedupKey:    "cron|" + t.ID + "|" + minuteKey,
		})
		if err != nil {
			return fired, err
		}
		fired = append(fired, runs...)
	}
	return fired, nil
}

// Run ticks once per minute until ctx is cancelled.
func (c *CronRunner) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-ticker.C:
			_, _ = c.Tick(ctx, t)
		}
	}
}

// CronMatches reports whether a standard 5-field cron expression (`min hour dom month dow`)
// matches t. Supports `*`, `*/N`, exact integers, comma lists, and `a-b` ranges.
func CronMatches(expr string, t time.Time) bool {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return false
	}
	return matchCronField(fields[0], t.Minute(), 0, 59) &&
		matchCronField(fields[1], t.Hour(), 0, 23) &&
		matchCronField(fields[2], t.Day(), 1, 31) &&
		matchCronField(fields[3], int(t.Month()), 1, 12) &&
		matchCronField(fields[4], int(t.Weekday()), 0, 6)
}

func matchCronField(field string, val, minVal, maxVal int) bool {
	for _, part := range strings.Split(field, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if part == "*" {
			return true
		}
		if stepStr, ok := strings.CutPrefix(part, "*/"); ok {
			step, err := strconv.Atoi(stepStr)
			if err == nil && step > 0 && (val-minVal)%step == 0 {
				return true
			}
			continue
		}
		if loStr, hiStr, ok := strings.Cut(part, "-"); ok {
			lo, err1 := strconv.Atoi(loStr)
			hi, err2 := strconv.Atoi(hiStr)
			if err1 == nil && err2 == nil && lo >= minVal && hi <= maxVal && val >= lo && val <= hi {
				return true
			}
			continue
		}
		n, err := strconv.Atoi(part)
		if err == nil && n >= minVal && n <= maxVal && val == n {
			return true
		}
	}
	return false
}

// HookDispatcher forwards local git hook and filesystem change signals into triggers.Service.
type HookDispatcher struct {
	svc ports.Service
}

// NewHookDispatcher creates a local git/fs hook dispatcher.
func NewHookDispatcher(svc ports.Service) *HookDispatcher {
	return &HookDispatcher{svc: svc}
}

// FireGitHook evaluates enabled `git_hook` triggers.
func (h *HookDispatcher) FireGitHook(ctx context.Context, cwd, branch, hook, summary string) ([]domain.TriggerRun, error) {
	if h.svc == nil {
		return nil, nil
	}
	return h.svc.Evaluate(ctx, domain.Event{
		Kind:     domain.KindGitHook,
		CWD:      cwd,
		Branch:   branch,
		Hook:     hook,
		Summary:  summary,
		DedupKey: fmt.Sprintf("git|%s|%s|%s|%s", cwd, branch, hook, summary),
	})
}

// FireFSChange evaluates enabled `fs_watch` triggers.
func (h *HookDispatcher) FireFSChange(ctx context.Context, cwd, path string) ([]domain.TriggerRun, error) {
	if h.svc == nil {
		return nil, nil
	}
	return h.svc.Evaluate(ctx, domain.Event{
		Kind:     domain.KindFSWatch,
		CWD:      cwd,
		Path:     path,
		DedupKey: fmt.Sprintf("fs|%s|%s", cwd, path),
	})
}
