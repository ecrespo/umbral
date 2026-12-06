package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// TestUsageSummaryAggregatesByProviderAndModel_REQ_OBS_006 verifies that UsageSummary
// aggregates in_tokens, out_tokens, cost_micro_usd, and ok/error call counts by provider
// and by (provider, model_id) across today, 7d, 30d, and all windows without schema changes.
func TestUsageSummaryAggregatesByProviderAndModel_REQ_OBS_006(t *testing.T) {
	t.Parallel()

	s, err := Open(t.Context(), Options{Path: filepath.Join(t.TempDir(), "umbral.db")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })

	now := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	insert := func(provider, model, status string, inTok, outTok, cost int64, at time.Time) {
		t.Helper()
		if _, err := s.DB().ExecContext(
			t.Context(),
			`INSERT INTO usage(model_id, provider, status, in_tokens, out_tokens, cost_micro_usd, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)`,
			model, provider, status, inTok, outTok, cost, at.UnixMilli(),
		); err != nil {
			t.Fatal(err)
		}
	}

	// Today: 2 ok calls + 1 error call across gemini and ollama.
	insert("gemini", "gemini/gemini-2.5-flash", "ok", 1000, 400, 2500, now.Add(-1*time.Hour))
	insert("gemini", "gemini/gemini-2.5-flash", "error", 200, 0, 0, now.Add(-30*time.Minute))
	insert("ollama", "ollama/gpt-oss:20b", "ok", 5000, 1200, 0, now.Add(-10*time.Minute))
	// 5 days ago (in 7d, outside today).
	insert("openai", "openai/gpt-5", "ok", 3000, 800, 15000, now.Add(-5*24*time.Hour))
	// 20 days ago (in 30d, outside 7d).
	insert("anthropic", "anthropic/claude-sonnet", "ok", 4000, 1000, 20000, now.Add(-20*24*time.Hour))
	// 60 days ago (only in all).
	insert("openai", "openai/gpt-4.1", "ok", 1000, 200, 5000, now.Add(-60*24*time.Hour))

	ctx := context.Background()

	today, err := s.UsageSummary(ctx, "today", now)
	if err != nil {
		t.Fatalf("today: %v", err)
	}
	if today.Total.Calls != 3 || today.Total.OKCalls != 2 || today.Total.ErrorCalls != 1 {
		t.Fatalf("today calls = %+v, want 3 total (2 ok, 1 err)", today.Total)
	}
	if today.Total.InTokens != 6200 || today.Total.OutTokens != 1600 || today.Total.CostMicroUSD != 2500 {
		t.Fatalf("today totals = %+v", today.Total)
	}
	if len(today.ByProvider) != 2 || today.ByProvider[0].Provider != "gemini" || today.ByProvider[1].Provider != "ollama" {
		t.Fatalf("today by_provider = %+v", today.ByProvider)
	}

	week, err := s.UsageSummary(ctx, "7d", now)
	if err != nil {
		t.Fatalf("7d: %v", err)
	}
	if week.Total.Calls != 4 || week.Total.CostMicroUSD != 17500 {
		t.Fatalf("7d totals = %+v", week.Total)
	}

	month, err := s.UsageSummary(ctx, "", now) // default 30d
	if err != nil {
		t.Fatalf("default (30d): %v", err)
	}
	if month.Period != "30d" || month.Total.Calls != 5 || month.Total.CostMicroUSD != 37500 {
		t.Fatalf("30d totals = %+v", month)
	}

	all, err := s.UsageSummary(ctx, "all", now)
	if err != nil {
		t.Fatalf("all: %v", err)
	}
	if all.SinceMS != 0 || all.Total.Calls != 6 || all.Total.CostMicroUSD != 42500 {
		t.Fatalf("all totals = %+v", all)
	}
	if len(all.ByModel) != 5 {
		t.Fatalf("all by_model count = %d, want 5: %+v", len(all.ByModel), all.ByModel)
	}

	if _, err := s.UsageSummary(ctx, "year", now); err == nil {
		t.Error("invalid period 'year' succeeded, want error")
	}
}
