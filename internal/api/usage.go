package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/ecrespo/umbral/internal/store"
)

// UsageReader provides aggregated token usage and cost summaries (API Spec §5.53, REQ-OBS-006).
type UsageReader interface {
	UsageSummary(ctx context.Context, period string, now time.Time) (store.UsageSummary, error)
}

func hasUsage(cfg Config) bool { return cfg.Usage != nil }

// UsageSummaryParams is §5.53's request shape.
type UsageSummaryParams struct {
	Period string `json:"period,omitempty" api:"optional"`
}

// UsageTotals is §5.53's aggregated counters.
type UsageTotals struct {
	Calls        int64 `json:"calls"`
	OKCalls      int64 `json:"ok_calls"`
	ErrorCalls   int64 `json:"error_calls"`
	InTokens     int64 `json:"in_tokens"`
	OutTokens    int64 `json:"out_tokens"`
	CostMicroUSD int64 `json:"cost_micro_usd"`
}

// ProviderUsage is one provider's usage row on the wire.
type ProviderUsage struct {
	Provider string `json:"provider"`
	UsageTotals
}

// ModelUsage is one (provider, model_id) pair's usage row on the wire.
type ModelUsage struct {
	Provider string `json:"provider"`
	ModelID  string `json:"model_id"`
	UsageTotals
}

// UsageSummaryResult is §5.53's response shape.
type UsageSummaryResult struct {
	Period     string          `json:"period"`
	SinceMS    int64           `json:"since_ms"`
	Total      UsageTotals     `json:"total"`
	ByProvider []ProviderUsage `json:"by_provider"`
	ByModel    []ModelUsage    `json:"by_model"`
}

func handleUsageSummary(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Usage == nil {
		return nil, fmt.Errorf("%w: usage.summary", ErrNotImplemented)
	}
	var p UsageSummaryParams
	if err := decode(raw, &p, "usage.summary"); err != nil {
		return nil, err
	}
	sum, err := c.server.cfg.Usage.UsageSummary(ctx, p.Period, time.Now())
	if err != nil {
		if errors.Is(err, store.ErrInvalidUsagePeriod) {
			return nil, ValidationError(err.Error(), ErrorField{Field: "period", Issue: "invalid_period"})
		}
		return nil, err
	}
	out := UsageSummaryResult{
		Period:     sum.Period,
		SinceMS:    sum.SinceMS,
		Total:      UsageTotals(sum.Total),
		ByProvider: make([]ProviderUsage, 0, len(sum.ByProvider)),
		ByModel:    make([]ModelUsage, 0, len(sum.ByModel)),
	}
	for _, pr := range sum.ByProvider {
		out.ByProvider = append(out.ByProvider, ProviderUsage{
			Provider: pr.Provider, UsageTotals: UsageTotals(pr.UsageTotals),
		})
	}
	for _, mr := range sum.ByModel {
		out.ByModel = append(out.ByModel, ModelUsage{
			Provider: mr.Provider, ModelID: mr.ModelID, UsageTotals: UsageTotals(mr.UsageTotals),
		})
	}
	return out, nil
}
