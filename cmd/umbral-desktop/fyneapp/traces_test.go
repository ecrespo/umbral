package fyneapp_test

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

type traceFakeBridge struct {
	fakeBridge
	traces     []desktop.TraceTurnView
	detail     desktop.TraceDetailView
	runs       []desktop.EvalRunView
	cmp        desktop.EvalComparisonView
	annotated  []desktop.TraceAnnotationView
	savedCases []string
}

func (f *traceFakeBridge) TraceList(int) ([]desktop.TraceTurnView, error) { return f.traces, nil }
func (f *traceFakeBridge) TraceGet(string) (desktop.TraceDetailView, error) {
	d := f.detail
	d.Annotations = append([]desktop.TraceAnnotationView(nil), f.annotated...)
	return d, nil
}

func (f *traceFakeBridge) TraceAnnotate(traceID, label string, score *float64, comment string) (desktop.TraceAnnotationView, error) {
	ann := desktop.TraceAnnotationView{ID: "ann_1", TraceID: traceID, Label: label, Score: score, Comment: comment}
	f.annotated = append(f.annotated, ann)
	return ann, nil
}

func (f *traceFakeBridge) EvalCaseFromTrace(dataset, traceID, _ string) (string, error) {
	id := "ecs_from_" + dataset + "_" + traceID
	f.savedCases = append(f.savedCases, id)
	return id, nil
}

func (f *traceFakeBridge) EvalListRuns(string, int) ([]desktop.EvalRunView, error) {
	return f.runs, nil
}

func (f *traceFakeBridge) EvalCompare(base, cand string) (desktop.EvalComparisonView, error) {
	c := f.cmp
	c.BaselineID, c.CandidateID = base, cand
	return c, nil
}

func TestFyneTracesAndEvalComparisonView_REQ_EVL_004(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()

	b := &traceFakeBridge{
		traces: []desktop.TraceTurnView{
			{TurnID: "trn_01", TraceID: "trc_01", Status: "completed", StopReason: "end_turn", Steps: 2, CostMicroUSD: 1200},
		},
		detail: desktop.TraceDetailView{
			Turn: desktop.TraceTurnView{TurnID: "trn_01", TraceID: "trc_01", Status: "completed", StopReason: "end_turn"},
			Spans: []desktop.TraceSpanView{
				{SpanID: "sp_1", Kind: "step", Name: "step.1", Status: "ok"},
				{SpanID: "sp_2", Kind: "tool", Name: "read_file", Status: "ok"},
			},
		},
		runs: []desktop.EvalRunView{
			{ID: "ern_cand", DatasetName: "us003-baseline", K: 3, PassRate: 0.90, PassAtK: 1.0, PassPowK: 0.73},
			{ID: "ern_base", DatasetName: "us003-baseline", K: 3, PassRate: 0.70, PassAtK: 0.9, PassPowK: 0.34},
		},
		cmp: desktop.EvalComparisonView{PassRateDelta: 0.20, Improved: 2, Regressed: 0},
	}

	status := fyneapp.NewStatusBar("ready")
	tv := fyneapp.NewTracesView(b, status)

	if err := tv.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if len(tv.Traces()) != 1 || len(tv.Runs()) != 2 {
		t.Fatalf("unexpected traces=%d runs=%d", len(tv.Traces()), len(tv.Runs()))
	}

	if err := tv.SelectTrace("trc_01"); err != nil {
		t.Fatalf("SelectTrace: %v", err)
	}
	if sel := tv.SelectedTrace(); sel == nil || len(sel.Spans) != 2 {
		t.Fatalf("unexpected selected trace: %+v", sel)
	}

	score := 1.0
	if _, err := tv.Annotate("trc_01", "pass", &score, "looks good"); err != nil {
		t.Fatalf("Annotate: %v", err)
	}
	if sel := tv.SelectedTrace(); sel == nil || len(sel.Annotations) != 1 || sel.Annotations[0].Label != "pass" {
		t.Fatalf("annotation did not appear on selected trace: %+v", sel)
	}

	caseID, err := tv.SaveAsEvalCase("regressions", "trc_01", "fix-case")
	if err != nil || caseID == "" || len(b.savedCases) != 1 {
		t.Fatalf("SaveAsEvalCase failed: id=%q err=%v", caseID, err)
	}

	cmp, err := tv.CompareRuns("ern_base", "ern_cand")
	if err != nil || cmp.Improved != 2 || cmp.HasRegression {
		t.Fatalf("CompareRuns unexpected: %+v err=%v", cmp, err)
	}
	if last := tv.LastComparison(); last == nil || last.PassRateDelta != 0.20 {
		t.Fatalf("LastComparison not stored: %+v", last)
	}
}

func collectLabelTexts(obj fyne.CanvasObject, out *[]string) {
	if obj == nil {
		return
	}
	switch v := obj.(type) {
	case *widget.Label:
		*out = append(*out, v.Text)
	case *fyne.Container:
		for _, child := range v.Objects {
			collectLabelTexts(child, out)
		}
	case *container.Scroll:
		collectLabelTexts(v.Content, out)
	}
}

func TestTracesViewExpandsInspectedTraceInlineAndToggles_REQ_EVL_004(t *testing.T) {
	app := test.NewApp()
	defer app.Quit()

	b := &traceFakeBridge{
		traces: []desktop.TraceTurnView{
			{TurnID: "trn_01", TraceID: "trc_01", Status: "completed", StopReason: "end_turn", Steps: 2},
			{TurnID: "trn_02", TraceID: "trc_02", Status: "completed", StopReason: "end_turn", Steps: 1},
		},
		detail: desktop.TraceDetailView{
			Turn: desktop.TraceTurnView{TurnID: "trn_01", TraceID: "trc_01", Status: "completed", StopReason: "end_turn"},
			Spans: []desktop.TraceSpanView{
				{SpanID: "sp_1", Kind: "step", Name: "step.1", Status: "ok"},
				{SpanID: "sp_2", Kind: "tool", Name: "run_command", Status: "ok"},
			},
		},
	}

	tv := fyneapp.NewTracesView(b, fyneapp.NewStatusBar("ready"))
	if err := tv.Refresh(); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if err := tv.SelectTrace("trc_01"); err != nil {
		t.Fatalf("SelectTrace: %v", err)
	}
	score := 1.0
	if _, err := tv.Annotate("trc_01", "pass", &score, ""); err != nil {
		t.Fatalf("Annotate: %v", err)
	}

	var labels []string
	collectLabelTexts(tv.Object(), &labels)

	idxFirst := -1
	idxSpan := -1
	idxAnn := -1
	idxSecond := -1
	for i, txt := range labels {
		switch {
		case strings.Contains(txt, "trn_01") && idxFirst == -1:
			idxFirst = i
		case strings.Contains(txt, "[tool] run_command"):
			idxSpan = i
		case strings.Contains(txt, "Annotations:") && strings.Contains(txt, "pass"):
			idxAnn = i
		case strings.Contains(txt, "trn_02") && idxSecond == -1:
			idxSecond = i
		}
	}
	if idxFirst < 0 || idxSpan < 0 || idxSecond < 0 {
		t.Fatalf("missing expected labels (first=%d span=%d second=%d) in %q", idxFirst, idxSpan, idxSecond, labels)
	}
	if idxSpan <= idxFirst || idxSpan >= idxSecond {
		t.Fatalf("inspected trace detail must render inline between trn_01 (%d) and trn_02 (%d), got span at %d", idxFirst, idxSecond, idxSpan)
	}
	if idxAnn < 0 || idxAnn <= idxFirst || idxAnn >= idxSecond {
		t.Fatalf("annotations must render inline between trn_01 (%d) and trn_02 (%d), got %d in %q", idxFirst, idxSecond, idxAnn, labels)
	}

	tv.HideTrace()
	if sel := tv.SelectedTrace(); sel != nil {
		t.Fatalf("after HideTrace SelectedTrace = %+v, want nil", sel)
	}
}
