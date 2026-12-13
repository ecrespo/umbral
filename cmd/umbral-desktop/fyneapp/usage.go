package fyneapp

import (
	"fmt"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/internal/desktop"
)

// UsageView renders per-provider and per-model token usage and cost summaries inside the
// Desktop side panel (`usage.summary`, REQ-OBS-006).
type UsageView struct {
	bridge BridgeClient
	status *StatusBar

	mu      sync.Mutex
	period  string
	summary desktop.UsageSummaryView

	periodLabel  *widget.Label
	periodSel    *widget.Select
	refreshBtn   *widget.Button
	totalsLabel  *widget.Label
	providerBox  *fyne.Container
	modelBox     *fyne.Container
	providerHead *widget.Label
	modelHead    *widget.Label
	root         fyne.CanvasObject
}

// NewUsageView builds the Usage tab with period selector (today, 7d, 30d, all), totals
// banner, per-provider breakdown, and per-model breakdown.
func NewUsageView(bridge BridgeClient, status *StatusBar) *UsageView {
	v := &UsageView{
		bridge:       bridge,
		status:       status,
		period:       "30d",
		periodLabel:  widget.NewLabel("Period:"),
		totalsLabel:  widget.NewLabel("No usage loaded yet."),
		providerBox:  container.NewVBox(),
		modelBox:     container.NewVBox(),
		providerHead: widget.NewLabelWithStyle("By Provider", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		modelHead:    widget.NewLabelWithStyle("By Model", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
	}
	v.totalsLabel.Wrapping = fyne.TextWrapWord

	v.periodSel = widget.NewSelect([]string{groupKeyToday, "7d", "30d", "all"}, func(p string) {
		if p == "" {
			return
		}
		v.mu.Lock()
		v.period = p
		v.mu.Unlock()
		_ = v.Refresh()
	})
	v.periodSel.SetSelected("30d")

	v.refreshBtn = widget.NewButton("Refresh", func() {
		_ = v.Refresh()
	})

	header := container.NewBorder(nil, nil, v.periodLabel, v.refreshBtn, v.periodSel)
	body := container.NewVScroll(container.NewVBox(
		v.totalsLabel,
		widget.NewSeparator(),
		v.providerHead,
		v.providerBox,
		widget.NewSeparator(),
		v.modelHead,
		v.modelBox,
	))
	v.root = container.NewBorder(container.NewVBox(header, widget.NewSeparator()), nil, nil, nil, body)
	return v
}

// Object returns the root canvas object for the Usage tab.
func (v *UsageView) Object() fyne.CanvasObject { return v.root }

// Period returns the currently selected time window.
func (v *UsageView) Period() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.period
}

// Summary returns the last fetched UsageSummaryView.
func (v *UsageView) Summary() desktop.UsageSummaryView {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.summary
}

// TotalsText returns the formatted totals summary text displayed in the Usage tab.
func (v *UsageView) TotalsText() string { return v.totalsLabel.Text }

// ProviderRowCount returns the number of rendered provider rows.
func (v *UsageView) ProviderRowCount() int { return len(v.providerBox.Objects) }

// ModelRowCount returns the number of rendered model rows.
func (v *UsageView) ModelRowCount() int { return len(v.modelBox.Objects) }

// ApplyLabels updates visible localized headings and button text in the Usage tab (REQ-DSK-007).
func (v *UsageView) ApplyLabels(tr *Translator) {
	if tr == nil {
		return
	}
	v.periodLabel.SetText(tr.T("usage.period"))
	v.refreshBtn.SetText(tr.T("usage.refresh"))
	v.providerHead.SetText(tr.T("usage.by_provider"))
	v.modelHead.SetText(tr.T("usage.by_model"))
	v.mu.Lock()
	empty := v.summary.Total.Calls == 0 && len(v.summary.ByProvider) == 0 && len(v.summary.ByModel) == 0
	v.mu.Unlock()
	if empty {
		v.totalsLabel.SetText(tr.T("usage.empty"))
	}
}

// SetPeriod switches the active time window and refreshes from the daemon.
func (v *UsageView) SetPeriod(period string) error {
	v.mu.Lock()
	v.period = period
	v.mu.Unlock()
	v.periodSel.SetSelected(period)
	return v.Refresh()
}

// Refresh reloads usage.summary from the daemon for the selected period.
func (v *UsageView) Refresh() error {
	v.mu.Lock()
	period := v.period
	v.mu.Unlock()

	sum, err := v.bridge.UsageSummary(period)
	if err != nil {
		if v.status != nil {
			v.status.ShowError(err)
		}
		return err
	}
	v.mu.Lock()
	v.summary = sum
	v.mu.Unlock()
	v.render(sum)
	return nil
}

func (v *UsageView) render(sum desktop.UsageSummaryView) {
	tot := sum.Total
	v.totalsLabel.SetText(fmt.Sprintf(
		"Period: %s · Calls: %d (%d ok, %d err)\nTokens: %d in · %d out · %d total\nEstimated Cost: $%.4f",
		SanitizeLine(sum.Period, 16),
		tot.Calls, tot.OKCalls, tot.ErrorCalls,
		tot.InTokens, tot.OutTokens, tot.InTokens+tot.OutTokens,
		float64(tot.CostMicroUSD)/1_000_000.0,
	))

	pObjs := make([]fyne.CanvasObject, 0, max(len(sum.ByProvider), 1))
	if len(sum.ByProvider) == 0 {
		pObjs = append(pObjs, widget.NewLabel("No model calls recorded in this window."))
	} else {
		for _, p := range sum.ByProvider {
			line := fmt.Sprintf("%s  ·  %d calls  ·  in %d / out %d tok  ·  $%.4f",
				SanitizeLine(p.Provider, 40), p.Calls, p.InTokens, p.OutTokens, float64(p.CostMicroUSD)/1_000_000.0)
			lbl := widget.NewLabel(line)
			lbl.Wrapping = fyne.TextWrapWord
			pObjs = append(pObjs, lbl)
		}
	}
	v.providerBox.Objects = pObjs
	v.providerBox.Refresh()

	mObjs := make([]fyne.CanvasObject, 0, max(len(sum.ByModel), 1))
	if len(sum.ByModel) == 0 {
		mObjs = append(mObjs, widget.NewLabel("—"))
	} else {
		for _, m := range sum.ByModel {
			line := fmt.Sprintf("%s  ·  %d calls  ·  in %d / out %d tok  ·  $%.4f",
				SanitizeLine(strings.TrimSpace(m.ModelID), 64), m.Calls, m.InTokens, m.OutTokens, float64(m.CostMicroUSD)/1_000_000.0)
			lbl := widget.NewLabel(line)
			lbl.Wrapping = fyne.TextWrapWord
			mObjs = append(mObjs, lbl)
		}
	}
	v.modelBox.Objects = mObjs
	v.modelBox.Refresh()
}
