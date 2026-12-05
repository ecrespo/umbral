// Package ports defines the hexagonal interfaces for Umbral's local trace store (DD-019).
package ports

import (
	"context"

	"github.com/ecrespo/umbral/internal/traces/domain"
)

// Store persists and queries durable turns, execution spans, and annotations in SQLite.
type Store interface {
	StartTurn(ctx context.Context, turn domain.Turn) error
	FinishTurn(ctx context.Context, turn domain.Turn) error
	RecordSpan(ctx context.Context, span domain.Span) error
	AddAnnotation(ctx context.Context, ann domain.Annotation) (domain.Annotation, error)
	ListTraces(ctx context.Context, filter domain.ListFilter) ([]domain.Turn, error)
	GetTrace(ctx context.Context, traceOrTurnID string) (domain.TraceDetail, error)
}

// Recorder is the write-side port consumed by agents and llmgw adapters to capture durable
// turn outcomes and execution spans locally.
type Recorder interface {
	StartTurn(ctx context.Context, turn domain.Turn) error
	FinishTurn(ctx context.Context, turn domain.Turn) error
	RecordSpan(ctx context.Context, span domain.Span) error
}

// Service is the inbound port exposed to internal/api (trace.* RPCs) and internal/evals.
type Service interface {
	List(ctx context.Context, filter domain.ListFilter) ([]domain.Turn, error)
	Get(ctx context.Context, traceOrTurnID string) (domain.TraceDetail, error)
	Annotate(ctx context.Context, traceOrTurnID string, label string, score *float64, comment string, author string) (domain.Annotation, error)
	Export(ctx context.Context, traceOrTurnID string, format domain.ExportFormat) ([]byte, error)
}
