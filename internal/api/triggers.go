package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	trgdomain "github.com/ecrespo/umbral/internal/triggers/domain"
	trgports "github.com/ecrespo/umbral/internal/triggers/ports"
)

const capabilityTriggers = "triggers"

func hasTriggers(cfg Config) bool { return cfg.Triggers != nil }

type triggerAddParams struct {
	Name            string           `json:"name"`
	Kind            string           `json:"kind"`
	Filter          trgdomain.Filter `json:"filter,omitempty"`
	PromptTemplate  string           `json:"prompt_template"`
	WorkspaceID     string           `json:"workspace_id,omitempty"`
	Mode            string           `json:"mode,omitempty"`
	MaxCostMicroUSD *int64           `json:"max_cost_micro_usd,omitempty"`
	RateLimitPerHr  int              `json:"rate_limit_per_hr,omitempty"`
}

type triggerResult struct {
	Trigger trgdomain.Trigger `json:"trigger"`
}

type triggerListResult struct {
	Triggers []trgdomain.Trigger `json:"triggers"`
}

type triggerIDParams struct {
	ID string `json:"id"`
}

type triggerRemoveResult struct {
	Removed bool `json:"removed"`
}

type triggerRunsParams struct {
	TriggerID string `json:"trigger_id,omitempty"`
	Limit     int    `json:"limit,omitempty"`
}

type triggerRunsResult struct {
	Runs []trgdomain.TriggerRun `json:"runs"`
}

func triggerMethods() map[string]method {
	return map[string]method{
		"trigger.add":     {handle: handleTriggerAdd, userOnly: true, kinds: treeClients, params: triggerAddParams{}, result: triggerResult{}},
		"trigger.list":    {handle: handleTriggerList, userOnly: true, kinds: treeClients, params: emptyResult{}, result: triggerListResult{}},
		"trigger.enable":  {handle: handleTriggerEnable, userOnly: true, kinds: treeClients, params: triggerIDParams{}, result: triggerResult{}},
		"trigger.disable": {handle: handleTriggerDisable, userOnly: true, kinds: treeClients, params: triggerIDParams{}, result: triggerResult{}},
		"trigger.remove":  {handle: handleTriggerRemove, userOnly: true, kinds: treeClients, params: triggerIDParams{}, result: triggerRemoveResult{}},
		"trigger.runs":    {handle: handleTriggerRuns, userOnly: true, kinds: treeClients, params: triggerRunsParams{}, result: triggerRunsResult{}},
	}
}

func mapTriggerError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, trgdomain.ErrNotFound):
		return &apiError{err: ErrNotFound, message: err.Error()}
	case errors.Is(err, trgdomain.ErrConflict):
		return &apiError{err: ErrConflict, message: err.Error()}
	case errors.Is(err, trgdomain.ErrValidation):
		return ValidationError(err.Error())
	default:
		return err
	}
}

func handleTriggerAdd(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Triggers == nil {
		return nil, fmt.Errorf("%w: trigger.add", ErrNotImplemented)
	}
	var p triggerAddParams
	if err := decode(raw, &p, "trigger.add"); err != nil {
		return nil, err
	}
	t, err := c.server.cfg.Triggers.Add(ctx, trgdomain.CreateParams{
		Name:            strings.TrimSpace(p.Name),
		Kind:            trgdomain.Kind(strings.TrimSpace(p.Kind)),
		Filter:          p.Filter,
		PromptTemplate:  p.PromptTemplate,
		WorkspaceID:     strings.TrimSpace(p.WorkspaceID),
		Mode:            secdomain.Mode(strings.TrimSpace(p.Mode)),
		MaxCostMicroUSD: p.MaxCostMicroUSD,
		RateLimitPerHr:  p.RateLimitPerHr,
	})
	if err != nil {
		return nil, mapTriggerError(err)
	}
	return triggerResult{Trigger: t}, nil
}

func handleTriggerList(ctx context.Context, c *conn, _ json.RawMessage) (any, error) {
	if c.server.cfg.Triggers == nil {
		return nil, fmt.Errorf("%w: trigger.list", ErrNotImplemented)
	}
	list, err := c.server.cfg.Triggers.List(ctx)
	if err != nil {
		return nil, mapTriggerError(err)
	}
	if list == nil {
		list = []trgdomain.Trigger{}
	}
	return triggerListResult{Triggers: list}, nil
}

func handleTriggerEnable(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Triggers == nil {
		return nil, fmt.Errorf("%w: trigger.enable", ErrNotImplemented)
	}
	var p triggerIDParams
	if err := decode(raw, &p, "trigger.enable"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	t, err := c.server.cfg.Triggers.Enable(ctx, strings.TrimSpace(p.ID))
	if err != nil {
		return nil, mapTriggerError(err)
	}
	return triggerResult{Trigger: t}, nil
}

func handleTriggerDisable(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Triggers == nil {
		return nil, fmt.Errorf("%w: trigger.disable", ErrNotImplemented)
	}
	var p triggerIDParams
	if err := decode(raw, &p, "trigger.disable"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	t, err := c.server.cfg.Triggers.Disable(ctx, strings.TrimSpace(p.ID))
	if err != nil {
		return nil, mapTriggerError(err)
	}
	return triggerResult{Trigger: t}, nil
}

func handleTriggerRemove(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Triggers == nil {
		return nil, fmt.Errorf("%w: trigger.remove", ErrNotImplemented)
	}
	var p triggerIDParams
	if err := decode(raw, &p, "trigger.remove"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	if err := c.server.cfg.Triggers.Remove(ctx, strings.TrimSpace(p.ID)); err != nil {
		return nil, mapTriggerError(err)
	}
	return triggerRemoveResult{Removed: true}, nil
}

func handleTriggerRuns(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Triggers == nil {
		return nil, fmt.Errorf("%w: trigger.runs", ErrNotImplemented)
	}
	var p triggerRunsParams
	if len(raw) > 0 && string(raw) != jsonNull {
		if err := decode(raw, &p, "trigger.runs"); err != nil {
			return nil, err
		}
	}
	runs, err := c.server.cfg.Triggers.Runs(ctx, strings.TrimSpace(p.TriggerID), p.Limit)
	if err != nil {
		return nil, mapTriggerError(err)
	}
	if runs == nil {
		runs = []trgdomain.TriggerRun{}
	}
	return triggerRunsResult{Runs: runs}, nil
}

// Compile-time check that trgports.Service is referenced cleanly.
var _ trgports.Service
