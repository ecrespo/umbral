package fyneapp_test

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

// TestTUIAndDesktopUsageViewsRenderProviderBreakdown_REQ_OBS_006 verifies the Desktop Usage
// tab fetches usage.summary for the selected period and renders per-provider and per-model
// token/cost breakdowns cleanly.
func TestTUIAndDesktopUsageViewsRenderProviderBreakdown_REQ_OBS_006(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()

	bridge := newFakeBridge()
	var seenPeriods []string
	bridge.usageSummaryFn = func(period string) (desktop.UsageSummaryView, error) {
		seenPeriods = append(seenPeriods, period)
		return desktop.UsageSummaryView{
			Period: period,
			Total:  desktop.UsageTotalsView{Calls: 5, OKCalls: 4, ErrorCalls: 1, InTokens: 12000, OutTokens: 3400, CostMicroUSD: 25000},
			ByProvider: []desktop.ProviderUsageView{
				{Provider: "gemini", UsageTotalsView: desktop.UsageTotalsView{Calls: 3, OKCalls: 3, InTokens: 7000, OutTokens: 2000, CostMicroUSD: 25000}},
				{Provider: "ollama", UsageTotalsView: desktop.UsageTotalsView{Calls: 2, OKCalls: 1, ErrorCalls: 1, InTokens: 5000, OutTokens: 1400, CostMicroUSD: 0}},
			},
			ByModel: []desktop.ModelUsageView{
				{Provider: "gemini", ModelID: "gemini/gemini-2.5-flash", UsageTotalsView: desktop.UsageTotalsView{Calls: 3, OKCalls: 3, InTokens: 7000, OutTokens: 2000, CostMicroUSD: 25000}},
			},
		}, nil
	}

	w, shell := fyneapp.NewShellWindow(app, "0.1.0-test")
	shell.MountWorkspace(w, bridge, t.TempDir())

	uv := shell.UsageView()
	if uv == nil {
		t.Fatal("UsageView is nil")
	}
	if err := uv.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if !strings.Contains(uv.TotalsText(), "$0.0250") || !strings.Contains(uv.TotalsText(), "12000 in") {
		t.Fatalf("totals label = %q", uv.TotalsText())
	}
	if uv.ProviderRowCount() != 2 {
		t.Fatalf("provider rows = %d, want 2", uv.ProviderRowCount())
	}
	if uv.ModelRowCount() != 1 {
		t.Fatalf("model rows = %d, want 1", uv.ModelRowCount())
	}

	if err := uv.SetPeriod("today"); err != nil {
		t.Fatalf("SetPeriod(today): %v", err)
	}
	if uv.Period() != "today" || len(seenPeriods) == 0 || seenPeriods[len(seenPeriods)-1] != "today" {
		t.Fatalf("expected period 'today', got %q (seen=%v)", uv.Period(), seenPeriods)
	}
}
