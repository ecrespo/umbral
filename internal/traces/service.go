// Package traces provides the application service for Umbral's local-first durable trace
// store, enforcing secret redaction on every read and export (DD-019, REQ-TRC-001, REQ-TRC-002).
package traces

import (
	"context"
	"errors"

	"github.com/ecrespo/umbral/internal/traces/domain"
	"github.com/ecrespo/umbral/internal/traces/ports"
)

// Config configures the local trace service.
type Config struct {
	Store  ports.Store
	Redact func(string) string
}

// Service orchestrates local trace capture, querying, annotation, and redacted export.
type Service struct {
	store  ports.Store
	redact func(string) string
}

// NewService constructs a Service over a Store and a mandatory secret redactor (Art. 5).
func NewService(cfg Config) (*Service, error) {
	if cfg.Store == nil {
		return nil, errors.New("traces: a Store is required")
	}
	if cfg.Redact == nil {
		return nil, errors.New("traces: a redactor is required (REQ-TRC-002)")
	}
	return &Service{store: cfg.Store, redact: cfg.Redact}, nil
}

// StartTurn persists the opening turn metadata row.
func (s *Service) StartTurn(ctx context.Context, turn domain.Turn) error {
	return s.store.StartTurn(ctx, turn)
}

// FinishTurn persists the terminal turn outcome and token/cost totals.
func (s *Service) FinishTurn(ctx context.Context, turn domain.Turn) error {
	return s.store.FinishTurn(ctx, turn)
}

// RecordSpan persists a redacted execution span.
func (s *Service) RecordSpan(ctx context.Context, span domain.Span) error {
	if span.AttrsJSON != "" {
		// Scrub attributes before they hit disk so spans never retain raw secrets.
		span.AttrsJSON = domain.RedactDetail(domain.TraceDetail{
			Spans: []domain.Span{span},
		}, s.redact).Spans[0].AttrsJSON
	}
	return s.store.RecordSpan(ctx, span)
}

// List returns persisted turns matching filter.
func (s *Service) List(ctx context.Context, filter domain.ListFilter) ([]domain.Turn, error) {
	return s.store.ListTraces(ctx, filter)
}

// Get returns a reconstructed, redacted trace with its trajectory.
func (s *Service) Get(ctx context.Context, traceOrTurnID string) (domain.TraceDetail, error) {
	raw, err := s.store.GetTrace(ctx, traceOrTurnID)
	if err != nil {
		return domain.TraceDetail{}, err
	}
	return domain.RedactDetail(raw, s.redact), nil
}

// Annotate attaches a human or automated label/score/comment to an existing trace.
func (s *Service) Annotate(ctx context.Context, traceOrTurnID string, label string, score *float64, comment string, author string) (domain.Annotation, error) {
	raw, err := s.store.GetTrace(ctx, traceOrTurnID)
	if err != nil {
		return domain.Annotation{}, err
	}
	ann := domain.Annotation{
		TraceID: raw.Turn.TraceID,
		TurnID:  raw.Turn.ID,
		Label:   label,
		Score:   score,
		Comment: s.redact(comment),
		Author:  author,
	}
	return s.store.AddAnnotation(ctx, ann)
}

// Export renders a redacted trace as agentevals JSON or JSONL.
func (s *Service) Export(ctx context.Context, traceOrTurnID string, format domain.ExportFormat) ([]byte, error) {
	raw, err := s.store.GetTrace(ctx, traceOrTurnID)
	if err != nil {
		return nil, err
	}
	return domain.Export(raw, format, s.redact)
}
