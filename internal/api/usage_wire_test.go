package api

import (
	"context"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/store"
)

type fakeUsage struct {
	sum store.UsageSummary
	err error
}

func (f fakeUsage) UsageSummary(_ context.Context, period string, _ time.Time) (store.UsageSummary, error) {
	if period != "" && period != "today" && period != "7d" && period != "30d" && period != "all" {
		return store.UsageSummary{}, store.ErrInvalidUsagePeriod
	}
	if f.err != nil {
		return store.UsageSummary{}, f.err
	}
	out := f.sum
	if period != "" {
		out.Period = period
	}
	return out, nil
}

func TestUsageSummaryWireRPC_REQ_OBS_006(t *testing.T) {
	t.Parallel()

	s := testServerWithConfig(t, Config{
		Usage: fakeUsage{sum: store.UsageSummary{
			Period: "30d",
			Total:  store.UsageTotals{Calls: 2, OKCalls: 2, InTokens: 1500, OutTokens: 500, CostMicroUSD: 4200},
			ByProvider: []store.ProviderUsage{
				{Provider: "gemini", UsageTotals: store.UsageTotals{Calls: 2, OKCalls: 2, InTokens: 1500, OutTokens: 500, CostMicroUSD: 4200}},
			},
			ByModel: []store.ModelUsage{
				{Provider: "gemini", ModelID: "gemini/gemini-2.5-flash", UsageTotals: store.UsageTotals{Calls: 2, OKCalls: 2, InTokens: 1500, OutTokens: 500, CostMicroUSD: 4200}},
			},
		}},
	})
	cli := dial(t, s)
	if resp := cli.hello(s.Token(), ClientCLI); resp.Error != nil {
		t.Fatalf("hello: %+v", resp.Error)
	}
	resp := cli.call(2, "usage.summary", map[string]any{"period": "7d"})
	if resp.Error != nil {
		t.Fatalf("usage.summary: %+v", resp.Error)
	}
	var got UsageSummaryResult
	decodeResult(t, resp, &got)
	if got.Period != "7d" || got.Total.InTokens != 1500 || len(got.ByProvider) != 1 || len(got.ByModel) != 1 {
		t.Fatalf("unexpected usage.summary result: %+v", got)
	}
	if bad := cli.call(3, "usage.summary", map[string]any{"period": "invalid"}); bad.Error == nil || bad.Error.Code != codeValidationError {
		t.Fatalf("invalid period: got %+v, want VALIDATION_ERROR", bad.Error)
	}
}
