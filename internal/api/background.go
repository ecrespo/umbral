package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	bgdomain "github.com/ecrespo/umbral/internal/background/domain"
	bgports "github.com/ecrespo/umbral/internal/background/ports"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

const capabilityBackground = "background"

func hasBackground(cfg Config) bool { return cfg.Background != nil }

type bgSubmitParams struct {
	Title           string `json:"title,omitempty"`
	Prompt          string `json:"prompt"`
	CWD             string `json:"cwd"`
	WorkspaceID     string `json:"workspace_id,omitempty"`
	Mode            string `json:"mode,omitempty"`
	MaxSteps        int    `json:"max_steps,omitempty"`
	BudgetTokens    int64  `json:"budget_tokens,omitempty"`
	MaxCostMicroUSD *int64 `json:"max_cost_micro_usd,omitempty"`
	TimeoutS        int    `json:"timeout_s,omitempty"`
}

type bgJobResult struct {
	Job bgdomain.Job `json:"job"`
}

type bgListParams struct {
	Status string `json:"status,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

type bgListResult struct {
	Jobs []bgdomain.Job `json:"jobs"`
}

type bgIDParams struct {
	ID string `json:"id"`
}

func backgroundMethods() map[string]method {
	return map[string]method{
		"background.submit": {handle: handleBackgroundSubmit, userOnly: true, kinds: treeClients, params: bgSubmitParams{}, result: bgJobResult{}},
		"background.list":   {handle: handleBackgroundList, userOnly: true, kinds: treeClients, params: bgListParams{}, result: bgListResult{}},
		"background.get":    {handle: handleBackgroundGet, userOnly: true, kinds: treeClients, params: bgIDParams{}, result: bgJobResult{}},
		"background.pause":  {handle: handleBackgroundPause, userOnly: true, kinds: treeClients, params: bgIDParams{}, result: bgJobResult{}},
		"background.resume": {handle: handleBackgroundResume, userOnly: true, kinds: treeClients, params: bgIDParams{}, result: bgJobResult{}},
		"background.cancel": {handle: handleBackgroundCancel, userOnly: true, kinds: treeClients, params: bgIDParams{}, result: bgJobResult{}},
	}
}

func mapBackgroundError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, bgdomain.ErrNotFound):
		return &apiError{err: ErrNotFound, message: err.Error()}
	case errors.Is(err, bgdomain.ErrConflict):
		return &apiError{err: ErrConflict, message: err.Error()}
	case errors.Is(err, bgdomain.ErrValidation), errors.Is(err, bgdomain.ErrWorktreeRequired), errors.Is(err, bgdomain.ErrSandboxRequired):
		return ValidationError(err.Error())
	default:
		return err
	}
}

func handleBackgroundSubmit(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Background == nil {
		return nil, fmt.Errorf("%w: background.submit", ErrNotImplemented)
	}
	var p bgSubmitParams
	if err := decode(raw, &p, "background.submit"); err != nil {
		return nil, err
	}
	job, err := c.server.cfg.Background.Submit(ctx, bgdomain.SubmitParams{
		Title:           p.Title,
		Prompt:          p.Prompt,
		CWD:             p.CWD,
		WorkspaceID:     p.WorkspaceID,
		Mode:            secdomain.Mode(strings.TrimSpace(p.Mode)),
		MaxSteps:        p.MaxSteps,
		BudgetTokens:    p.BudgetTokens,
		MaxCostMicroUSD: p.MaxCostMicroUSD,
		TimeoutS:        p.TimeoutS,
	})
	if err != nil {
		return nil, mapBackgroundError(err)
	}
	return bgJobResult{Job: job}, nil
}

func handleBackgroundList(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Background == nil {
		return nil, fmt.Errorf("%w: background.list", ErrNotImplemented)
	}
	var p bgListParams
	if len(raw) > 0 && string(raw) != jsonNull {
		if err := decode(raw, &p, "background.list"); err != nil {
			return nil, err
		}
	}
	jobs, err := c.server.cfg.Background.List(ctx, bgdomain.Status(strings.TrimSpace(p.Status)), p.Limit)
	if err != nil {
		return nil, mapBackgroundError(err)
	}
	if jobs == nil {
		jobs = []bgdomain.Job{}
	}
	return bgListResult{Jobs: jobs}, nil
}

func handleBackgroundGet(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	return handleBackgroundByID(ctx, c, raw, "background.get", c.server.cfg.Background.Get)
}

func handleBackgroundPause(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	return handleBackgroundByID(ctx, c, raw, "background.pause", c.server.cfg.Background.Pause)
}

func handleBackgroundResume(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	return handleBackgroundByID(ctx, c, raw, "background.resume", c.server.cfg.Background.Resume)
}

func handleBackgroundCancel(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	return handleBackgroundByID(ctx, c, raw, "background.cancel", c.server.cfg.Background.Cancel)
}

func handleBackgroundByID(ctx context.Context, c *conn, raw json.RawMessage, method string, fn func(context.Context, string) (bgdomain.Job, error)) (any, error) {
	if c.server.cfg.Background == nil {
		return nil, fmt.Errorf("%w: %s", ErrNotImplemented, method)
	}
	var p bgIDParams
	if err := decode(raw, &p, method); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ID) == "" {
		return nil, ValidationError("id is required", ErrorField{Field: "id", Issue: requiredTag})
	}
	job, err := fn(ctx, strings.TrimSpace(p.ID))
	if err != nil {
		return nil, mapBackgroundError(err)
	}
	return bgJobResult{Job: job}, nil
}

var _ bgports.Service
