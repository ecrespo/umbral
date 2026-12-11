package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/config"
	"github.com/ecrespo/umbral/internal/hooks"
	"github.com/ecrespo/umbral/internal/hooks/adapters/runner"
	"github.com/ecrespo/umbral/internal/hooks/adapters/sqlstore"
	"github.com/ecrespo/umbral/internal/hooks/adapters/tomlconfig"
	hooksdomain "github.com/ecrespo/umbral/internal/hooks/domain"
	hooksports "github.com/ecrespo/umbral/internal/hooks/ports"
	"github.com/ecrespo/umbral/internal/llmgw"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/store"
)

// routerHookPromptEvaluator routes `type = "prompt"` declarative hooks through Umbral's
// multi-provider model gateway, honoring `local_only`, `router.offline`, and `egress_log`
// (REQ-HOK-003, REQ-AGP-002, Art. 4).
type routerHookPromptEvaluator struct {
	router *llmgw.Router
}

func (e routerHookPromptEvaluator) Evaluate(ctx context.Context, req runner.PromptRequest) (string, error) {
	if e.router == nil {
		return "", fmt.Errorf("prompt hook: model router is not configured")
	}
	class := req.ModelClass
	if class == "" && req.Model == "" {
		class = "fast"
	}
	if req.LocalOnly && !e.router.Local(ctx, class, req.Model) {
		return "", fmt.Errorf("prompt hook requires local_only provider (Art. 4): class=%q model=%q", class, req.Model)
	}
	stream, err := e.router.Stream(ctx, llmgw.Call{
		Class: class,
		Model: req.Model,
		Request: llmdomain.Request{
			System:          req.System,
			MaxOutputTokens: 512,
			Messages:        []llmdomain.Message{{Role: llmdomain.RoleUser, Text: req.UserPrompt}},
		},
	})
	if err != nil {
		return "", err
	}
	var out strings.Builder
	for ev, err := range stream {
		if err != nil {
			return "", err
		}
		if ev.Kind == llmdomain.EventTextDelta {
			out.WriteString(ev.Text)
		}
	}
	return out.String(), nil
}

// newHooksService builds the declarative lifecycle hooks engine (DD-039, REQ-HOK-001..006).
func newHooksService(db *store.Store, eventBus *bus.Bus, router *llmgw.Router, redact func(string) string) (*hooks.Service, error) {
	var cfgDir string
	if sp, spErr := config.SettingsPath(); spErr == nil {
		cfgDir = filepath.Dir(sp)
	}
	eng := runner.New(runner.Config{
		Prompt: routerHookPromptEvaluator{router: router},
		Redact: redact,
	})
	return hooks.NewService(hooks.Config{
		Store:     sqlstore.New(db.DB()),
		Loader:    tomlconfig.New(),
		Runner:    eng,
		Bus:       eventBus,
		ConfigDir: cfgDir,
		NewID:     store.NewID,
	})
}

// hookDispatcherAdapter bridges *hooks.Service to hooks/ports.Dispatcher at the composition root.
type hookDispatcherAdapter struct {
	svc *hooks.Service
}

var _ hooksports.Dispatcher = hookDispatcherAdapter{}

func (a hookDispatcherAdapter) Dispatch(ctx context.Context, event hooksdomain.Event, repoRoot, matchTarget string, payload hooksdomain.Payload) (hooksdomain.DispatchResult, error) {
	return a.svc.Dispatch(ctx, event, repoRoot, matchTarget, payload)
}
