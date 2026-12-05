package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	agentsdomain "github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	llmports "github.com/ecrespo/umbral/internal/llmgw/ports"
	"github.com/ecrespo/umbral/internal/obs"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/traces"
	"github.com/ecrespo/umbral/internal/traces/adapters/tracestore"
	trcdomain "github.com/ecrespo/umbral/internal/traces/domain"
	"go.opentelemetry.io/otel/trace"
)

type traceContextKey struct{}

type traceScope struct {
	traceID      string
	threadID     string
	turnID       string
	parentSpanID string
	stepIndex    int
}

func withTraceScope(ctx context.Context, sc traceScope) context.Context {
	return context.WithValue(ctx, traceContextKey{}, sc)
}

func traceScopeFrom(ctx context.Context) traceScope {
	if sc, ok := ctx.Value(traceContextKey{}).(traceScope); ok {
		return sc
	}
	return traceScope{}
}

func newTracesService(db *store.Store, redact func(string) string) (*traces.Service, error) {
	st, err := tracestore.New(db)
	if err != nil {
		return nil, err
	}
	return traces.NewService(traces.Config{Store: st, Redact: redact})
}

// traceUsageLog stamps the active trace_id onto usage rows before persisting (REQ-TRC-001).
type traceUsageLog struct {
	inner llmports.UsageLog
}

func (u traceUsageLog) Record(ctx context.Context, rec llmdomain.UsageRecord) error {
	if rec.TraceID == "" {
		if sc := traceScopeFrom(ctx); sc.traceID != "" {
			rec.TraceID = sc.traceID
		} else if sp := trace.SpanContextFromContext(ctx); sp.IsValid() {
			rec.TraceID = sp.TraceID().String()
		}
	}
	return u.inner.Record(ctx, rec)
}

// agentTracer bridges internal/agents tracing to both OpenTelemetry (internal/obs) and the
// durable local SQLite trace store (internal/traces, REQ-TRC-001).
type agentTracer struct {
	t      *obs.Telemetry
	traces *traces.Service
	logger *slog.Logger
}

func (a agentTracer) Turn(ctx context.Context, threadID, turnID string) (context.Context, func(ports.TurnTrace)) {
	start := time.Now().UTC().UnixMilli()
	ctx, endOTel := a.t.Turn(ctx, threadID, turnID)

	traceID := store.NewID("trc")
	rootSpanID := store.NewID("sp")
	if sp := trace.SpanContextFromContext(ctx); sp.IsValid() {
		traceID = sp.TraceID().String()
		rootSpanID = sp.SpanID().String()
	}

	sc := traceScope{
		traceID:      traceID,
		threadID:     threadID,
		turnID:       turnID,
		parentSpanID: rootSpanID,
	}
	ctx = withTraceScope(ctx, sc)

	if a.traces != nil {
		if err := a.traces.StartTurn(context.WithoutCancel(ctx), trcdomain.Turn{
			ID:             turnID,
			ThreadID:       threadID,
			TraceID:        traceID,
			Status:         trcdomain.TurnRunning,
			HarnessProfile: "default",
			StartedAt:      start,
		}); err != nil && a.logger != nil {
			a.logger.WarnContext(ctx, "trace store: start turn failed", slog.String("turn", turnID), slog.Any("error", err))
		}
	}

	return ctx, func(tt ports.TurnTrace) {
		endOTel(obs.TurnEnd{
			StopReason: string(tt.StopReason), Model: tt.Model,
			InTokens: tt.Usage.InTokens, OutTokens: tt.Usage.OutTokens, CostMicroUSD: tt.Usage.CostMicroUSD,
		})
		if a.traces == nil {
			return
		}
		ended := time.Now().UTC().UnixMilli()
		status := turnStatusFor(tt.StopReason)
		spanStatus := trcdomain.SpanOK
		switch status {
		case trcdomain.TurnCancelled:
			spanStatus = trcdomain.SpanCancelled
		case trcdomain.TurnFailed:
			spanStatus = trcdomain.SpanError
		}
		bg := context.WithoutCancel(ctx)
		if err := a.traces.FinishTurn(bg, trcdomain.Turn{
			ID:              turnID,
			ThreadID:        threadID,
			TraceID:         traceID,
			Status:          status,
			StopReason:      string(tt.StopReason),
			Steps:           tt.Steps,
			InTokens:        int(tt.Usage.InTokens),
			OutTokens:       int(tt.Usage.OutTokens),
			CacheReadTokens: int(tt.Usage.CacheReadTokens),
			ReasoningTokens: int(tt.Usage.ReasoningTokens),
			CostMicroUSD:    tt.Usage.CostMicroUSD,
			HarnessProfile:  "default",
			StartedAt:       start,
			EndedAt:         ended,
		}); err != nil && a.logger != nil {
			a.logger.WarnContext(ctx, "trace store: finish turn failed", slog.String("turn", turnID), slog.Any("error", err))
		}
		attrs := marshalAttrs(map[string]any{
			"stop_reason":       string(tt.StopReason),
			"model":             tt.Model,
			"steps":             tt.Steps,
			"in_tokens":         tt.Usage.InTokens,
			"out_tokens":        tt.Usage.OutTokens,
			"cache_read_tokens": tt.Usage.CacheReadTokens,
			"reasoning_tokens":  tt.Usage.ReasoningTokens,
			"cost_micro_usd":    tt.Usage.CostMicroUSD,
		})
		if err := a.traces.RecordSpan(bg, trcdomain.Span{
			SpanID:    rootSpanID,
			TraceID:   traceID,
			ThreadID:  threadID,
			TurnID:    turnID,
			Kind:      trcdomain.SpanTurn,
			Name:      "agent.turn",
			StepIndex: 0,
			Status:    spanStatus,
			AttrsJSON: attrs,
			StartedAt: start,
			EndedAt:   ended,
		}); err != nil && a.logger != nil {
			a.logger.WarnContext(ctx, "trace store: record turn span failed", slog.String("turn", turnID), slog.Any("error", err))
		}
	}
}

func (a agentTracer) Tool(ctx context.Context, callID, tool string) (context.Context, func(ports.ToolTrace)) {
	start := time.Now().UTC().UnixMilli()
	parent := traceScopeFrom(ctx)
	ctx, endOTel := a.t.Tool(ctx, obs.ToolCall{ID: callID, Name: tool})

	spanID := store.NewID("sp")
	if sp := trace.SpanContextFromContext(ctx); sp.IsValid() && sp.SpanID().String() != parent.parentSpanID {
		spanID = sp.SpanID().String()
	}
	child := parent
	child.parentSpanID = spanID
	ctx = withTraceScope(ctx, child)

	return ctx, func(tt ports.ToolTrace) {
		endOTel(obs.ToolEnd{Status: string(tt.Status), Risk: tt.Risk})
		if a.traces == nil || parent.traceID == "" {
			return
		}
		status := trcdomain.SpanOK
		if tt.Status != agentsdomain.ToolOK {
			status = trcdomain.SpanError
		}
		_ = a.traces.RecordSpan(context.WithoutCancel(ctx), trcdomain.Span{
			SpanID:       spanID,
			TraceID:      parent.traceID,
			ParentSpanID: parent.parentSpanID,
			ThreadID:     parent.threadID,
			TurnID:       parent.turnID,
			Kind:         trcdomain.SpanTool,
			Name:         tool,
			StepIndex:    parent.stepIndex,
			Status:       status,
			AttrsJSON:    marshalAttrs(map[string]any{"call_id": callID, "status": string(tt.Status), "risk": tt.Risk}),
			StartedAt:    start,
			EndedAt:      time.Now().UTC().UnixMilli(),
		})
	}
}

// Span implements ports.SpanTracer for step, compact, policy, approval, verify, and subagent spans.
func (a agentTracer) Span(ctx context.Context, kind, name string, stepIndex int, attrs map[string]any) (context.Context, func(status string, extra map[string]any)) {
	start := time.Now().UTC().UnixMilli()
	parent := traceScopeFrom(ctx)
	spanID := store.NewID("sp")
	child := parent
	child.parentSpanID = spanID
	if stepIndex > 0 {
		child.stepIndex = stepIndex
	}
	ctx = withTraceScope(ctx, child)

	return ctx, func(status string, extra map[string]any) {
		if a.traces == nil || parent.traceID == "" {
			return
		}
		k := trcdomain.SpanKind(kind)
		if !k.Valid() {
			return
		}
		st := trcdomain.SpanStatus(status)
		if !st.Valid() {
			st = trcdomain.SpanOK
		}
		merged := make(map[string]any, len(attrs)+len(extra))
		for key, val := range attrs {
			merged[key] = val
		}
		for key, val := range extra {
			merged[key] = val
		}
		_ = a.traces.RecordSpan(context.WithoutCancel(ctx), trcdomain.Span{
			SpanID:       spanID,
			TraceID:      parent.traceID,
			ParentSpanID: parent.parentSpanID,
			ThreadID:     parent.threadID,
			TurnID:       parent.turnID,
			Kind:         k,
			Name:         name,
			StepIndex:    child.stepIndex,
			Status:       st,
			AttrsJSON:    marshalAttrs(merged),
			StartedAt:    start,
			EndedAt:      time.Now().UTC().UnixMilli(),
		})
	}
}

// modelTracer bridges llmgw model calls to both OpenTelemetry and the local trace store.
type modelTracer struct {
	t      *obs.Telemetry
	traces *traces.Service
}

func (m modelTracer) ModelCall(ctx context.Context, rec llmdomain.UsageRecord, start, end time.Time) {
	m.t.ModelCall(ctx, obs.ModelCall{
		Provider: rec.Provider, Model: strings.TrimPrefix(rec.ModelID, rec.Provider+"/"), Status: rec.Status,
		InTokens: rec.InTokens, OutTokens: rec.OutTokens, CostMicroUSD: rec.CostMicroUSD,
		FirstTokenMS: rec.FirstTokenMS, Start: start, End: end,
	})
	if m.traces == nil {
		return
	}
	sc := traceScopeFrom(ctx)
	traceID := sc.traceID
	if traceID == "" {
		traceID = rec.TraceID
	}
	if traceID == "" {
		return
	}
	status := trcdomain.SpanOK
	if rec.Status != llmdomain.UsageOK {
		status = trcdomain.SpanError
	}
	stepIdx := rec.StepIndex
	if stepIdx == 0 {
		stepIdx = sc.stepIndex
	}
	_ = m.traces.RecordSpan(context.WithoutCancel(ctx), trcdomain.Span{
		SpanID:       store.NewID("sp"),
		TraceID:      traceID,
		ParentSpanID: sc.parentSpanID,
		ThreadID:     firstNonEmpty(rec.ThreadID, sc.threadID),
		TurnID:       firstNonEmpty(rec.TurnID, sc.turnID),
		Kind:         trcdomain.SpanLLM,
		Name:         rec.ModelID,
		StepIndex:    stepIdx,
		Status:       status,
		AttrsJSON: marshalAttrs(map[string]any{
			"provider":          rec.Provider,
			"model_id":          rec.ModelID,
			"status":            rec.Status,
			"in_tokens":         rec.InTokens,
			"out_tokens":        rec.OutTokens,
			"cache_read_tokens": rec.CacheReadTokens,
			"reasoning_tokens":  rec.ReasoningTokens,
			"cost_micro_usd":    rec.CostMicroUSD,
			"duration_ms":       rec.DurationMS,
			"error":             rec.Error,
		}),
		StartedAt: start.UTC().UnixMilli(),
		EndedAt:   end.UTC().UnixMilli(),
	})
}

func turnStatusFor(stop agentsdomain.StopReason) trcdomain.TurnStatus {
	switch stop {
	case agentsdomain.StopEndTurn:
		return trcdomain.TurnCompleted
	case agentsdomain.StopCancelled:
		return trcdomain.TurnCancelled
	default:
		return trcdomain.TurnFailed
	}
}

func marshalAttrs(m map[string]any) string {
	if len(m) == 0 {
		return "{}"
	}
	b, err := json.Marshal(m)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
