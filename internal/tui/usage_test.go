package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

type fakeUsageDaemon struct {
	*fakeDaemon
	periods []string
	summary ports.UsageSummary
}

func (d *fakeUsageDaemon) UsageSummary(_ context.Context, period string) (ports.UsageSummary, error) {
	d.periods = append(d.periods, period)
	out := d.summary
	out.Period = period
	return out, nil
}

// TestTUIUsageOverlayCyclesPeriodsAndRendersProviders_REQ_OBS_006 verifies that alt+u opens
// the token usage overlay, renders per-provider and per-model totals, cycles periods with
// right/left, and closes with esc.
func TestTUIUsageOverlayCyclesPeriodsAndRendersProviders_REQ_OBS_006(t *testing.T) {
	t.Parallel()

	base := newFakeDaemon()
	d := &fakeUsageDaemon{
		fakeDaemon: base,
		summary: ports.UsageSummary{
			Total: ports.UsageTotals{Calls: 4, OKCalls: 3, ErrorCalls: 1, InTokens: 9000, OutTokens: 2100, CostMicroUSD: 18500},
			ByProvider: []ports.ProviderUsage{
				{Provider: "gemini", UsageTotals: ports.UsageTotals{Calls: 2, OKCalls: 2, InTokens: 4000, OutTokens: 1000, CostMicroUSD: 18500}},
				{Provider: "ollama", UsageTotals: ports.UsageTotals{Calls: 2, OKCalls: 1, ErrorCalls: 1, InTokens: 5000, OutTokens: 1100, CostMicroUSD: 0}},
			},
			ByModel: []ports.ModelUsage{
				{Provider: "gemini", ModelID: "gemini/gemini-2.5-flash", UsageTotals: ports.UsageTotals{Calls: 2, OKCalls: 2, InTokens: 4000, OutTokens: 1000, CostMicroUSD: 18500}},
			},
		},
	}

	m := New(d, func(size sessdomain.Size) (ports.Screen, error) {
		return &fakeScreen{size: size}, nil
	})
	m.width, m.height = 120, 32

	// Open with alt+u.
	next, cmd := m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModAlt})
	m = next.(*Model)
	if !m.UsageViewOpen() {
		t.Fatal("alt+u did not open usage overlay")
	}
	if cmd != nil {
		// Execute batch/load command to deliver usageLoadedMsg.
		drainUsageCmd(t, m, cmd)
	}

	lines := strings.Join(m.renderUsageLines(60, 20), "\n")
	for _, want := range []string{"Token Usage [30d]", "gemini", "ollama", "$0.0185"} {
		if !strings.Contains(lines, want) {
			t.Errorf("usage overlay missing %q:\n%s", want, lines)
		}
	}

	// Cycle period right: 30d -> all.
	next, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	m = next.(*Model)
	if cmd != nil {
		drainUsageCmd(t, m, cmd)
	}
	if len(d.periods) < 2 || d.periods[len(d.periods)-1] != "all" {
		t.Errorf("expected period 'all' after right key, got %v", d.periods)
	}

	// Close with esc.
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m = next.(*Model)
	if m.UsageViewOpen() {
		t.Fatal("esc did not close usage overlay")
	}
}

func drainUsageCmd(t *testing.T, m *Model, cmd tea.Cmd) {
	t.Helper()
	msg := cmd()
	switch x := msg.(type) {
	case tea.BatchMsg:
		for _, c := range x {
			if c != nil {
				drainUsageCmd(t, m, c)
			}
		}
	case usageLoadedMsg:
		m.Update(x)
	}
}
