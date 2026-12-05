package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

func (f *fakeDaemon) TraceList(context.Context, int) ([]ports.TraceTurn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.traceListFn != nil {
		return f.traceListFn()
	}
	return nil, nil
}

func (f *fakeDaemon) TraceGet(_ context.Context, traceID string) (ports.TraceDetail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.traceGetFn != nil {
		return f.traceGetFn(traceID)
	}
	return ports.TraceDetail{}, nil
}

func (f *fakeDaemon) TraceAnnotate(_ context.Context, traceID, label string, score *float64, comment string) (ports.TraceAnnotation, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.traceAnnotateFn != nil {
		return f.traceAnnotateFn(traceID, label, score, comment)
	}
	return ports.TraceAnnotation{ID: "ann_1", TraceID: traceID, Label: label, Score: score, Comment: comment}, nil
}

func TestTUITraceInspectorAndAnnotate_REQ_TRC_002(t *testing.T) {
	t.Parallel()

	h := newHarness(t)
	d := h.daemon
	var annotations []ports.TraceAnnotation
	d.traceListFn = func() ([]ports.TraceTurn, error) {
		return []ports.TraceTurn{
			{TurnID: "trn_01", ThreadID: "thr_01", TraceID: "trc_01", Status: "completed", StopReason: "end_turn", Steps: 2, CostMicroUSD: 1500},
		}, nil
	}
	d.traceGetFn = func(traceID string) (ports.TraceDetail, error) {
		return ports.TraceDetail{
			Turn:        ports.TraceTurn{TurnID: "trn_01", TraceID: traceID, Status: "completed", StopReason: "end_turn"},
			Spans:       []ports.TraceSpan{{Kind: "tool", Name: "read_file", Status: "ok"}},
			Annotations: append([]ports.TraceAnnotation(nil), annotations...),
		}, nil
	}
	d.traceAnnotateFn = func(traceID, label string, score *float64, comment string) (ports.TraceAnnotation, error) {
		ann := ports.TraceAnnotation{ID: "ann_1", TraceID: traceID, Label: label, Score: score, Comment: comment}
		annotations = append(annotations, ann)
		return ann, nil
	}

	h.openSession()
	h.drain(h.m.Init(), 0)
	h.step(tea.WindowSizeMsg{Width: 200, Height: 40})

	// Open agent mode (ctrl+space), then open Trace Inspector (alt+t).
	h.step(ctrlSpace())
	h.step(tea.KeyPressMsg{Code: 't', Mod: tea.ModAlt})
	if !h.m.TracesViewOpen() {
		t.Fatal("alt+t did not open Trace Inspector")
	}
	view := h.m.View().Content
	if !strings.Contains(view, "trn_01") || !strings.Contains(view, "end_turn") {
		t.Fatalf("Trace Inspector missing listed turn:\n%s", view)
	}

	// Press enter to inspect spans, then 'p' to annotate as pass.
	h.step(tea.KeyPressMsg{Code: tea.KeyEnter})
	view = h.m.View().Content
	if !strings.Contains(view, "read_file") {
		t.Fatalf("Trace Inspector missing span details:\n%s", view)
	}

	h.step(tea.KeyPressMsg{Code: 'p', Text: "p"})
	view = h.m.View().Content
	if len(annotations) != 1 || annotations[0].Label != "pass" || !strings.Contains(view, "@pass") {
		t.Fatalf("annotation did not persist/render: anns=%+v\n%s", annotations, view)
	}

	// Esc closes Trace Inspector.
	h.step(tea.KeyPressMsg{Code: tea.KeyEscape})
	if h.m.TracesViewOpen() {
		t.Fatal("esc did not close Trace Inspector")
	}
}
