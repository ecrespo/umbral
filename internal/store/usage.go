package store

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// ErrInvalidUsagePeriod reports an unsupported period argument on UsageSummary.
var ErrInvalidUsagePeriod = errors.New("store: usage period must be today, 7d, 30d, or all")

// UsageTotals holds aggregated token, cost, and call counts (REQ-OBS-006).
type UsageTotals struct {
	Calls        int64
	OKCalls      int64
	ErrorCalls   int64
	InTokens     int64
	OutTokens    int64
	CostMicroUSD int64
}

// ProviderUsage is one provider's aggregated usage row.
type ProviderUsage struct {
	Provider string
	UsageTotals
}

// ModelUsage is one (provider, model_id) pair's aggregated usage row.
type ModelUsage struct {
	Provider string
	ModelID  string
	UsageTotals
}

// UsageSummary is the result of Store.UsageSummary (REQ-OBS-006).
type UsageSummary struct {
	Period     string
	SinceMS    int64
	Total      UsageTotals
	ByProvider []ProviderUsage
	ByModel    []ModelUsage
}

// UsageSummary aggregates rows from the SQLite usage table over period ("today", "7d",
// "30d", or "all"; empty defaults to "30d") relative to now (REQ-OBS-006).
func (s *Store) UsageSummary(ctx context.Context, period string, now time.Time) (UsageSummary, error) {
	if period == "" {
		period = "30d"
	}
	nowUTC := now.UTC()
	var sinceMS int64
	switch period {
	case "today":
		y, m, d := nowUTC.Date()
		sinceMS = time.Date(y, m, d, 0, 0, 0, 0, time.UTC).UnixMilli()
	case "7d":
		sinceMS = nowUTC.Add(-7 * 24 * time.Hour).UnixMilli()
	case "30d":
		sinceMS = nowUTC.Add(-30 * 24 * time.Hour).UnixMilli()
	case "all":
		sinceMS = 0
	default:
		return UsageSummary{}, fmt.Errorf("%w: %q", ErrInvalidUsagePeriod, period)
	}

	out := UsageSummary{
		Period:     period,
		SinceMS:    sinceMS,
		ByProvider: []ProviderUsage{},
		ByModel:    []ModelUsage{},
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT
			provider,
			COUNT(*) AS calls,
			COALESCE(SUM(CASE WHEN status = 'ok' THEN 1 ELSE 0 END), 0) AS ok_calls,
			COALESCE(SUM(CASE WHEN status <> 'ok' THEN 1 ELSE 0 END), 0) AS error_calls,
			COALESCE(SUM(in_tokens), 0) AS in_tokens,
			COALESCE(SUM(out_tokens), 0) AS out_tokens,
			COALESCE(SUM(cost_micro_usd), 0) AS cost_micro_usd
		FROM usage
		WHERE created_at >= ?
		GROUP BY provider
		ORDER BY cost_micro_usd DESC, (in_tokens + out_tokens) DESC, provider ASC`,
		sinceMS,
	)
	if err != nil {
		return UsageSummary{}, fmt.Errorf("store: query usage by provider: %w", err)
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var p ProviderUsage
		if err := rows.Scan(&p.Provider, &p.Calls, &p.OKCalls, &p.ErrorCalls, &p.InTokens, &p.OutTokens, &p.CostMicroUSD); err != nil {
			return UsageSummary{}, fmt.Errorf("store: scan provider usage: %w", err)
		}
		out.ByProvider = append(out.ByProvider, p)
		out.Total.Calls += p.Calls
		out.Total.OKCalls += p.OKCalls
		out.Total.ErrorCalls += p.ErrorCalls
		out.Total.InTokens += p.InTokens
		out.Total.OutTokens += p.OutTokens
		out.Total.CostMicroUSD += p.CostMicroUSD
	}
	if err := rows.Err(); err != nil {
		return UsageSummary{}, fmt.Errorf("store: iterate provider usage: %w", err)
	}

	mrows, err := s.db.QueryContext(ctx, `
		SELECT
			provider,
			model_id,
			COUNT(*) AS calls,
			COALESCE(SUM(CASE WHEN status = 'ok' THEN 1 ELSE 0 END), 0) AS ok_calls,
			COALESCE(SUM(CASE WHEN status <> 'ok' THEN 1 ELSE 0 END), 0) AS error_calls,
			COALESCE(SUM(in_tokens), 0) AS in_tokens,
			COALESCE(SUM(out_tokens), 0) AS out_tokens,
			COALESCE(SUM(cost_micro_usd), 0) AS cost_micro_usd
		FROM usage
		WHERE created_at >= ?
		GROUP BY provider, model_id
		ORDER BY cost_micro_usd DESC, (in_tokens + out_tokens) DESC, provider ASC, model_id ASC`,
		sinceMS,
	)
	if err != nil {
		return UsageSummary{}, fmt.Errorf("store: query usage by model: %w", err)
	}
	defer func() { _ = mrows.Close() }()

	for mrows.Next() {
		var m ModelUsage
		if err := mrows.Scan(&m.Provider, &m.ModelID, &m.Calls, &m.OKCalls, &m.ErrorCalls, &m.InTokens, &m.OutTokens, &m.CostMicroUSD); err != nil {
			return UsageSummary{}, fmt.Errorf("store: scan model usage: %w", err)
		}
		out.ByModel = append(out.ByModel, m)
	}
	if err := mrows.Err(); err != nil {
		return UsageSummary{}, fmt.Errorf("store: iterate model usage: %w", err)
	}
	return out, nil
}
