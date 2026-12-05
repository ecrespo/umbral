package main

import (
	"context"
	"os"

	"github.com/ecrespo/umbral/internal/agents"
	agentsdomain "github.com/ecrespo/umbral/internal/agents/domain"
	agentsports "github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/llmgw"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/triggers"
	"github.com/ecrespo/umbral/internal/triggers/adapters/sources"
	"github.com/ecrespo/umbral/internal/triggers/adapters/triggerstore"
	trgports "github.com/ecrespo/umbral/internal/triggers/ports"
)

type triggerRuntimeLauncher struct {
	rt *agents.Runtime
}

func (l triggerRuntimeLauncher) LaunchTriggeredThread(ctx context.Context, req trgports.LaunchRequest) (string, error) {
	cwd := req.CWD
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	if cwd == "" {
		cwd = "/"
	}
	th, err := l.rt.Create(ctx, agentsdomain.CreateParams{
		Title:     "trigger: " + req.TriggerName,
		Mode:      req.Mode,
		Cwd:       cwd,
		Workspace: req.WorkspaceID,
		MaxSteps:  req.MaxSteps,
	})
	if err != nil {
		return "", err
	}
	if _, err := l.rt.Send(ctx, agentsports.SendParams{
		ThreadID: th.ID,
		Text:     req.Prompt,
	}); err != nil {
		return "", err
	}
	return th.ID, nil
}

type triggerOfflinePolicy struct {
	isOffline func() bool
	router    *llmgw.Router
}

func (p triggerOfflinePolicy) IsOffline() bool {
	if p.isOffline == nil {
		return false
	}
	return p.isOffline()
}

func (p triggerOfflinePolicy) HasLocalModel() bool {
	if p.router == nil {
		return false
	}
	return p.router.Local(context.Background(), agentsdomain.DefaultModelClass, "")
}

func newTriggersService(
	ctx context.Context,
	db *store.Store,
	eventBus *bus.Bus,
	rt *agents.Runtime,
	router *llmgw.Router,
	isOffline func() bool,
) (*triggers.Service, *sources.BlockSubscriber, *sources.CronRunner, error) {
	st, err := triggerstore.New(db)
	if err != nil {
		return nil, nil, nil, err
	}
	cwd, _ := os.Getwd()
	svc, err := triggers.NewService(triggers.Config{
		Store:      st,
		Launcher:   triggerRuntimeLauncher{rt: rt},
		Offline:    triggerOfflinePolicy{isOffline: isOffline, router: router},
		NewID:      store.NewID,
		DefaultCWD: cwd,
	})
	if err != nil {
		return nil, nil, nil, err
	}
	blockSub := sources.NewBlockSubscriber(eventBus, svc)
	cronRunner := sources.NewCronRunner(svc)
	go blockSub.Run(ctx)
	go cronRunner.Run(ctx)
	return svc, blockSub, cronRunner, nil
}
