package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	trcdomain "github.com/ecrespo/umbral/internal/traces/domain"
	trcports "github.com/ecrespo/umbral/internal/traces/ports"
)

const capabilityTraces = "traces"

type traceListParams struct {
	ThreadID   string `json:"thread_id,omitempty"`
	Status     string `json:"status,omitempty"`
	StopReason string `json:"stop_reason,omitempty"`
	Limit      int    `json:"limit,omitempty"`
	Offset     int    `json:"offset,omitempty"`
}

type traceListResult struct {
	Traces []trcdomain.Turn `json:"traces"`
}

type traceGetParams struct {
	TraceID string `json:"trace_id"`
}

type traceAnnotateParams struct {
	TraceID string   `json:"trace_id"`
	Label   string   `json:"label"`
	Score   *float64 `json:"score,omitempty"`
	Comment string   `json:"comment,omitempty"`
	Author  string   `json:"author,omitempty"`
}

type traceAnnotateResult struct {
	Annotation trcdomain.Annotation `json:"annotation"`
}

type traceExportParams struct {
	TraceID string `json:"trace_id"`
	Format  string `json:"format,omitempty"`
}

type traceExportResult struct {
	TraceID string `json:"trace_id"`
	Format  string `json:"format"`
	Content string `json:"content"`
}

func hasTraces(cfg Config) bool { return cfg.Traces != nil }

func traceMethods() map[string]method {
	return map[string]method{
		"trace.list":     {handle: handleTraceList, userOnly: true, kinds: treeClients, params: traceListParams{}, result: traceListResult{}},
		"trace.get":      {handle: handleTraceGet, userOnly: true, kinds: treeClients, params: traceGetParams{}, result: trcdomain.TraceDetail{}},
		"trace.annotate": {handle: handleTraceAnnotate, userOnly: true, kinds: treeClients, params: traceAnnotateParams{}, result: traceAnnotateResult{}},
		"trace.export":   {handle: handleTraceExport, userOnly: true, kinds: treeClients, params: traceExportParams{}, result: traceExportResult{}},
	}
}

func mapTraceErr(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, trcdomain.ErrNotFound):
		return &apiError{err: ErrNotFound, message: err.Error()}
	case errors.Is(err, trcdomain.ErrInvalidInput):
		return ValidationError(err.Error())
	default:
		return err
	}
}

func handleTraceList(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Traces == nil {
		return nil, fmt.Errorf("%w: trace.list", ErrNotImplemented)
	}
	var p traceListParams
	if len(raw) > 0 && string(raw) != jsonNull {
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, ValidationError("trace.list parameters are not an object")
		}
	}
	list, err := c.server.cfg.Traces.List(ctx, trcdomain.ListFilter{
		ThreadID:   strings.TrimSpace(p.ThreadID),
		Status:     strings.TrimSpace(p.Status),
		StopReason: strings.TrimSpace(p.StopReason),
		Limit:      p.Limit,
		Offset:     p.Offset,
	})
	if err != nil {
		return nil, mapTraceErr(err)
	}
	if list == nil {
		list = []trcdomain.Turn{}
	}
	return traceListResult{Traces: list}, nil
}

func handleTraceGet(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Traces == nil {
		return nil, fmt.Errorf("%w: trace.get", ErrNotImplemented)
	}
	var p traceGetParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("trace.get parameters are not an object")
	}
	if err := requireField("trace_id", p.TraceID); err != nil {
		return nil, err
	}
	detail, err := c.server.cfg.Traces.Get(ctx, strings.TrimSpace(p.TraceID))
	if err != nil {
		return nil, mapTraceErr(err)
	}
	return detail, nil
}

func handleTraceAnnotate(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Traces == nil {
		return nil, fmt.Errorf("%w: trace.annotate", ErrNotImplemented)
	}
	var p traceAnnotateParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("trace.annotate parameters are not an object")
	}
	if err := requireField("trace_id", p.TraceID); err != nil {
		return nil, err
	}
	if err := requireField("label", p.Label); err != nil {
		return nil, err
	}
	ann, err := c.server.cfg.Traces.Annotate(ctx, strings.TrimSpace(p.TraceID), strings.TrimSpace(p.Label), p.Score, p.Comment, strings.TrimSpace(p.Author))
	if err != nil {
		return nil, mapTraceErr(err)
	}
	return traceAnnotateResult{Annotation: ann}, nil
}

func handleTraceExport(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Traces == nil {
		return nil, fmt.Errorf("%w: trace.export", ErrNotImplemented)
	}
	var p traceExportParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, ValidationError("trace.export parameters are not an object")
	}
	if err := requireField("trace_id", p.TraceID); err != nil {
		return nil, err
	}
	format := trcdomain.ExportFormat(strings.TrimSpace(p.Format))
	if format == "" {
		format = trcdomain.ExportAgentevalsJSON
	}
	if !format.Valid() {
		return nil, ValidationError("unsupported trace export format", ErrorField{Field: "format", Issue: "must be agentevals_json or jsonl"})
	}
	content, err := c.server.cfg.Traces.Export(ctx, strings.TrimSpace(p.TraceID), format)
	if err != nil {
		return nil, mapTraceErr(err)
	}
	return traceExportResult{
		TraceID: strings.TrimSpace(p.TraceID),
		Format:  string(format),
		Content: string(content),
	}, nil
}

// Keep a compile-time check on the port import used by Config.Traces.
var _ trcports.Service = trcports.Service(nil)
