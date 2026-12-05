package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/ecrespo/umbral/internal/agents"
	agentsdomain "github.com/ecrespo/umbral/internal/agents/domain"
	agentsports "github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/background"
	"github.com/ecrespo/umbral/internal/background/adapters/bgstore"
	bgports "github.com/ecrespo/umbral/internal/background/ports"
	"github.com/ecrespo/umbral/internal/bus"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/store"
)

type backgroundRuntimeRunner struct {
	rt               *agents.Runtime
	bus              *bus.Bus
	sandboxEnforcing func() bool
}

func (r backgroundRuntimeRunner) ValidateWorktreeEligible(_ context.Context, cwd string) error {
	dir := filepath.Clean(cwd)
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return errors.New("cwd is not inside a git repository")
		}
		dir = parent
	}
}

func (r backgroundRuntimeRunner) RunJob(ctx context.Context, req bgports.ExecutionRequest) bgports.ExecutionResult {
	createMode := req.Mode
	wantFullAuto := false
	if createMode == secdomain.ModeFullAuto {
		createMode = secdomain.ModeAutoEdit
		wantFullAuto = true
	}
	th, err := r.rt.Create(ctx, agentsdomain.CreateParams{
		Title:        "bg: " + req.Title,
		Mode:         createMode,
		Cwd:          req.CWD,
		Workspace:    req.WorkspaceID,
		Worktree:     true, // REQ-BKG-001: mandatory git worktree isolation.
		MaxSteps:     req.MaxSteps,
		BudgetTokens: req.BudgetTokens,
	})
	if err != nil {
		return bgports.ExecutionResult{Err: err}
	}
	if th.WorktreeID == "" {
		return bgports.ExecutionResult{ThreadID: th.ID, Err: errors.New("worktree creation failed; refusing to run background job on main checkout")}
	}
	if wantFullAuto && r.sandboxEnforcing != nil && r.sandboxEnforcing() {
		fa := secdomain.ModeFullAuto
		if _, err := r.rt.Update(ctx, th.ID, agentsdomain.UpdateParams{Mode: &fa}); err != nil {
			return bgports.ExecutionResult{ThreadID: th.ID, WorktreeID: th.WorktreeID, Err: err}
		}
	}

	sub := r.bus.SubscribeBuffered(16, agentsports.KindThreadTurnFinished)
	defer sub.Close()

	if _, err := r.rt.Send(ctx, agentsports.SendParams{ThreadID: th.ID, Text: req.Prompt}); err != nil {
		return bgports.ExecutionResult{ThreadID: th.ID, WorktreeID: th.WorktreeID, Err: err}
	}

	for {
		select {
		case <-ctx.Done():
			_, _ = r.rt.Cancel(context.WithoutCancel(ctx), th.ID)
			return bgports.ExecutionResult{ThreadID: th.ID, WorktreeID: th.WorktreeID, StopReason: "cancelled", Err: ctx.Err()}
		case raw, ok := <-sub.C():
			if !ok {
				return bgports.ExecutionResult{ThreadID: th.ID, WorktreeID: th.WorktreeID, Err: errors.New("event bus closed")}
			}
			fin, ok := raw.(agentsports.TurnFinished)
			if !ok || fin.ThreadID != th.ID {
				continue
			}
			return bgports.ExecutionResult{ThreadID: th.ID, WorktreeID: th.WorktreeID, StopReason: string(fin.StopReason)}
		}
	}
}

func (r backgroundRuntimeRunner) CancelThread(ctx context.Context, threadID string) error {
	_, err := r.rt.Cancel(ctx, threadID)
	return err
}

func newBackgroundService(
	ctx context.Context,
	db *store.Store,
	eventBus *bus.Bus,
	rt *agents.Runtime,
	sandboxEnforcing func() bool,
) (*background.Service, error) {
	st, err := bgstore.New(db)
	if err != nil {
		return nil, err
	}
	svc, err := background.NewService(background.Config{
		Store:            st,
		Runner:           backgroundRuntimeRunner{rt: rt, bus: eventBus, sandboxEnforcing: sandboxEnforcing},
		SandboxEnforcing: sandboxEnforcing,
		NewID:            store.NewID,
		MaxConcurrent:    2,
	})
	if err != nil {
		return nil, err
	}
	_, _ = svc.Recover(ctx)
	go svc.RunWorker(ctx)
	return svc, nil
}
