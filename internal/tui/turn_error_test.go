package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/ecrespo/umbral/internal/tui/ports"
)

// TestTurnProviderErrorShowsSanitizedErrorDetailInline_REQ_TUI_002 verifies that when a turn
// finishes with an error stop reason (such as provider_error), Umbral Code fetches the failed
// turn's trace error, strips ANSI/control sequences, renders the cause inline in the chat panel
// with a platform-appropriate model-switch hint, and does NOT call TraceGet for normal end_turn.
func TestTurnProviderErrorShowsSanitizedErrorDetailInline_REQ_TUI_002(t *testing.T) {
	t.Parallel()
	h := newHarness(t)
	h.m.SetRichChrome(true)
	h.m.SetMacKeymap(true)
	h.openSession()

	traceCalls := 0
	h.daemon.traceGetFn = func(id string) (ports.TraceDetail, error) {
		traceCalls++
		if id != "trn_fail_404" {
			t.Errorf("TraceGet id = %q, want trn_fail_404", id)
		}
		return ports.TraceDetail{
			Turn: ports.TraceTurn{TurnID: id, ThreadID: "thr_fake", Status: "failed", StopReason: "provider_error"},
			Spans: []ports.TraceSpan{
				{Kind: "turn", Name: "agent.turn", Status: "error"},
				{Kind: "llm", Name: "google/gemini-2.5-pro", Status: "error", Error: "provider google: HTTP 404\x1b[31m: model deprecated\nuse gemini-4-hydrogen"},
			},
		}, nil
	}

	// Open agent mode and start a turn.
	h.step(ctrlKey('f'))
	h.typeText("analyze repo")
	h.step(keyPress(t, "enter"))

	// 1. Normal end_turn must NOT trigger a TraceGet lookup.
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", TurnID: "trn_ok", StopReason: "end_turn"})
	if traceCalls != 0 {
		t.Fatalf("normal end_turn triggered %d TraceGet calls, want 0", traceCalls)
	}

	// 2. Failed provider_error turn fetches trace detail and shows sanitized inline cause + macOS hint.
	h.typeText("retry")
	h.step(keyPress(t, "enter"))
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", TurnID: "trn_fail_404", StopReason: "provider_error"})
	if traceCalls != 1 {
		t.Fatalf("provider_error triggered %d TraceGet calls, want 1", traceCalls)
	}

	plain := ansi.Strip(h.m.View().Content)
	if !strings.Contains(plain, "HTTP 404") || !strings.Contains(plain, "model deprecated") {
		t.Fatalf("expected sanitized provider error inline in chat panel:\n%s", plain)
	}
	if !strings.Contains(plain, "ctrl+k m") {
		t.Fatalf("expected macOS model-switch hint inline on provider_error:\n%s", plain)
	}
	if strings.Contains(h.m.Status(), "\x1b") || strings.Contains(h.m.Status(), "\n") {
		t.Fatalf("status bar contained unsanitized control chars: %q", h.m.Status())
	}
	if !strings.Contains(h.m.Status(), "HTTP 404") {
		t.Fatalf("status bar = %q, want provider error summary", h.m.Status())
	}

	// 3. A budget stop must NOT query TraceGet or surface an earlier skipped compact span error.
	if got := extractTraceError(ports.TraceDetail{
		Spans: []ports.TraceSpan{
			{Kind: "compact", Name: "context.compact.70pct", Status: "error", Error: "compaction model returned an empty summary"},
		},
	}); got != "" {
		t.Fatalf("extractTraceError should ignore non-fatal compact spans, got %q", got)
	}
	h.event(ports.Event{Kind: ports.EventTurnFinished, ThreadID: "thr_fake", TurnID: "trn_budget", StopReason: "budget"})
	if traceCalls != 1 {
		t.Fatalf("budget stop triggered extra TraceGet call (total=%d, want 1)", traceCalls)
	}
}
