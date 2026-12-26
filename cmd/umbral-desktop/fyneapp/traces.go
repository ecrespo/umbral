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

// TracesView renders the Traces & Evals side-panel tab in Fyne Desktop (REQ-TRC-002,
// REQ-EVL-004): local trace timeline, span list, pass/fail annotations, 1-click "Save as
// Eval Case", and eval run comparison.
type TracesView struct {
	bridge BridgeClient
	status *StatusBar

	root    *fyne.Container
	listBox *fyne.Container

	uiMu       sync.Mutex
	traces     []desktop.TraceTurnView
	selected   *desktop.TraceDetailView
	runs       []desktop.EvalRunView
	comparison *desktop.EvalComparisonView
}

// NewTracesView constructs a TracesView backed by bridge.
func NewTracesView(bridge BridgeClient, status *StatusBar) *TracesView {
	v := &TracesView{
		bridge:  bridge,
		status:  status,
		listBox: container.NewVBox(),
	}
	header := container.NewBorder(
		nil, nil,
		widget.NewLabelWithStyle("Traces & Evals", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		widget.NewButton("Refresh", func() { _ = v.Refresh() }),
	)
	v.root = container.NewBorder(header, nil, nil, nil, container.NewVScroll(v.listBox))
	return v
}

// Object returns the root canvas object for the Traces & Evals tab.
func (v *TracesView) Object() fyne.CanvasObject { return v.root }

// Traces returns the currently loaded traces.
func (v *TracesView) Traces() []desktop.TraceTurnView {
	v.uiMu.Lock()
	defer v.uiMu.Unlock()
	out := make([]desktop.TraceTurnView, len(v.traces))
	copy(out, v.traces)
	return out
}

// SelectedTrace returns the currently inspected trace detail, or nil.
func (v *TracesView) SelectedTrace() *desktop.TraceDetailView {
	v.uiMu.Lock()
	defer v.uiMu.Unlock()
	if v.selected == nil {
		return nil
	}
	cp := *v.selected
	return &cp
}

// Runs returns the currently loaded eval runs.
func (v *TracesView) Runs() []desktop.EvalRunView {
	v.uiMu.Lock()
	defer v.uiMu.Unlock()
	out := make([]desktop.EvalRunView, len(v.runs))
	copy(out, v.runs)
	return out
}

// LastComparison returns the last run comparison computed in this view.
func (v *TracesView) LastComparison() *desktop.EvalComparisonView {
	v.uiMu.Lock()
	defer v.uiMu.Unlock()
	if v.comparison == nil {
		return nil
	}
	cp := *v.comparison
	return &cp
}

// Refresh fetches recent local traces and eval runs.
func (v *TracesView) Refresh() error {
	trList, err := v.bridge.TraceList(30)
	if err != nil {
		v.setStatus("trace list failed: " + err.Error())
		return err
	}
	runs, runErr := v.bridge.EvalListRuns("", 15)
	if runErr != nil {
		runs = nil
	}
	fyne.Do(func() {
		v.uiMu.Lock()
		v.traces = trList
		v.runs = runs
		v.rebuildLocked()
		v.uiMu.Unlock()
	})
	return nil
}

// SelectTrace loads full spans and annotations for traceID and expands it inline.
func (v *TracesView) SelectTrace(traceID string) error {
	detail, err := v.bridge.TraceGet(traceID)
	if err != nil {
		v.setStatus("trace get failed: " + err.Error())
		return err
	}
	fyne.Do(func() {
		v.uiMu.Lock()
		v.selected = &detail
		v.rebuildLocked()
		v.uiMu.Unlock()
	})
	return nil
}

// HideTrace collapses the currently expanded inline trace detail, if any.
func (v *TracesView) HideTrace() {
	fyne.Do(func() {
		v.uiMu.Lock()
		v.selected = nil
		v.rebuildLocked()
		v.uiMu.Unlock()
	})
}

// Annotate attaches a pass/fail or custom label to traceID and refreshes the selected view.
func (v *TracesView) Annotate(traceID, label string, score *float64, comment string) (desktop.TraceAnnotationView, error) {
	ann, err := v.bridge.TraceAnnotate(traceID, label, score, comment)
	if err != nil {
		v.setStatus("annotate failed: " + err.Error())
		return desktop.TraceAnnotationView{}, err
	}
	v.setStatus(fmt.Sprintf("Annotated %s as %s", traceID, label))
	_ = v.SelectTrace(traceID)
	return ann, nil
}

// SaveAsEvalCase converts traceID into a versioned eval case inside dataset.
func (v *TracesView) SaveAsEvalCase(dataset, traceID, caseName string) (string, error) {
	caseID, err := v.bridge.EvalCaseFromTrace(dataset, traceID, caseName)
	if err != nil {
		v.setStatus("save eval case failed: " + err.Error())
		return "", err
	}
	v.setStatus(fmt.Sprintf("Saved trace %s as eval case %s", traceID, caseID))
	return caseID, nil
}

// CompareRuns compares baselineRunID against candidateRunID and renders the delta summary.
func (v *TracesView) CompareRuns(baselineRunID, candidateRunID string) (desktop.EvalComparisonView, error) {
	cmp, err := v.bridge.EvalCompare(baselineRunID, candidateRunID)
	if err != nil {
		v.setStatus("eval compare failed: " + err.Error())
		return desktop.EvalComparisonView{}, err
	}
	fyne.Do(func() {
		v.uiMu.Lock()
		v.comparison = &cmp
		v.rebuildLocked()
		v.uiMu.Unlock()
	})
	return cmp, nil
}

func (v *TracesView) setStatus(msg string) {
	if v.status == nil {
		return
	}
	fyne.Do(func() {
		v.uiMu.Lock()
		v.status.SetStatus(msg)
		v.uiMu.Unlock()
	})
}

func (v *TracesView) buildSelectedTraceDetailLocked(d *desktop.TraceDetailView) fyne.CanvasObject {
	detailBox := container.NewVBox()
	detailBox.Add(widget.NewLabelWithStyle("  Trace ID: "+d.Turn.TraceID, fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
	for _, sp := range d.Spans {
		detailBox.Add(widget.NewLabel(fmt.Sprintf("    [%s] %s (%s)", sp.Kind, sp.Name, sp.Status)))
	}
	if len(d.Annotations) > 0 {
		parts := make([]string, 0, len(d.Annotations))
		for _, ann := range d.Annotations {
			if ann.Score != nil {
				parts = append(parts, fmt.Sprintf("%s (%.1f)", ann.Label, *ann.Score))
			} else {
				parts = append(parts, ann.Label)
			}
		}
		detailBox.Add(widget.NewLabel("    Annotations: " + strings.Join(parts, ", ")))
	}
	passScore := 1.0
	failScore := 0.0
	traceID := d.Turn.TraceID
	detailBox.Add(container.NewHBox(
		widget.NewButton("Mark Pass", func() { _, _ = v.Annotate(traceID, "pass", &passScore, "") }),
		widget.NewButton("Mark Fail", func() { _, _ = v.Annotate(traceID, "fail", &failScore, "") }),
		widget.NewButton("Save as Eval Case", func() { _, _ = v.SaveAsEvalCase("regressions", traceID, "") }),
	))
	detailBox.Add(widget.NewSeparator())
	return detailBox
}

func (v *TracesView) rebuildLocked() {
	v.listBox.Objects = nil
	v.listBox.Add(widget.NewLabelWithStyle("Recent Traces", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
	if len(v.traces) == 0 {
		v.listBox.Add(widget.NewLabel("No local traces recorded yet."))
	}
	selectedRendered := false
	for _, t := range v.traces {
		traceID := t.TraceID
		title := fmt.Sprintf("%s · %s (%s) · %d steps · $%.4f",
			t.TurnID, t.Status, t.StopReason, t.Steps, float64(t.CostMicroUSD)/1_000_000)
		isSelected := v.selected != nil && v.selected.Turn.TraceID == traceID
		var btn *widget.Button
		if isSelected {
			btn = widget.NewButton("Hide", func() { v.HideTrace() })
		} else {
			btn = widget.NewButton("Inspect", func() { _ = v.SelectTrace(traceID) })
		}
		v.listBox.Add(container.NewBorder(
			nil, nil, nil,
			btn,
			widget.NewLabel(title),
		))
		if isSelected {
			v.listBox.Add(v.buildSelectedTraceDetailLocked(v.selected))
			selectedRendered = true
		}
	}

	if v.selected != nil && !selectedRendered {
		v.listBox.Add(widget.NewSeparator())
		v.listBox.Add(v.buildSelectedTraceDetailLocked(v.selected))
	}

	v.listBox.Add(widget.NewSeparator())
	v.listBox.Add(widget.NewLabelWithStyle("Eval Runs", fyne.TextAlignLeading, fyne.TextStyle{Bold: true}))
	if len(v.runs) == 0 {
		v.listBox.Add(widget.NewLabel("No eval runs recorded yet."))
	}
	for _, r := range v.runs {
		v.listBox.Add(widget.NewLabel(fmt.Sprintf("%s · %s · pass=%.0f%% pass@%d=%.0f%% pass^%d=%.0f%%",
			r.ID, r.DatasetName, r.PassRate*100, r.K, r.PassAtK*100, r.K, r.PassPowK*100)))
	}
	if len(v.runs) >= 2 {
		baseID := v.runs[1].ID
		candID := v.runs[0].ID
		v.listBox.Add(widget.NewButton("Compare Latest Two Runs", func() { _, _ = v.CompareRuns(baseID, candID) }))
	}
	if v.comparison != nil {
		c := v.comparison
		v.listBox.Add(widget.NewLabel(fmt.Sprintf("Compare %s -> %s: delta=%+.1f%% (+%d / -%d)",
			c.BaselineID, c.CandidateID, c.PassRateDelta*100, c.Improved, c.Regressed)))
	}
	v.listBox.Refresh()
}
