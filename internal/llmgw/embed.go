package llmgw

import (
	"context"
	"errors"
	"fmt"

	"github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/llmgw/ports"
)

// EmbedCall is one routed embedding call (DD-040, REQ-IDX-002).
// When Class and Model are both empty, Class defaults to "embed".
// Callers indexing repositories leave LocalOnly = true unless remote embeddings are explicitly opted in.
type EmbedCall struct {
	ThreadID  string
	Class     string
	Model     string
	Inputs    []string
	LocalOnly bool
}

// Embed routes a batch of texts to the first eligible EmbeddingProvider candidate in the
// resolved class (default "embed"), honoring offline mode, LocalOnly, circuit breakers,
// mandatory secret redaction (REQ-SEC-001), egress logging (Art. 4), and usage tracking.
func (r *Router) Embed(ctx context.Context, call EmbedCall) (domain.EmbedResponse, error) {
	if len(call.Inputs) == 0 {
		return domain.EmbedResponse{}, nil
	}
	class := call.Class
	if class == "" && call.Model == "" {
		class = "embed"
	}
	plan, err := r.plan(ctx, RouteQuery{Class: class, Model: call.Model})
	if err != nil {
		return domain.EmbedResponse{}, err
	}
	var cands []candidate
	for _, p := range plan {
		if !p.Kept {
			continue
		}
		if call.LocalOnly && !p.provider.Local() {
			continue
		}
		if _, ok := p.provider.(ports.EmbeddingProvider); !ok {
			continue
		}
		cands = append(cands, p.candidate)
	}
	if len(cands) == 0 {
		return domain.EmbedResponse{}, fmt.Errorf("%w: class %q, model %q", domain.ErrNoCandidate, class, call.Model)
	}

	redacted := make([]string, len(call.Inputs))
	for i, s := range call.Inputs {
		redacted[i] = r.cfg.Redact(s)
	}
	ctx = domain.WithThread(ctx, call.ThreadID)

	var errs []error
	for _, c := range cands {
		ok, probe := r.breakers.acquire(c.model.Provider)
		if !ok {
			errs = append(errs, fmt.Errorf("%s: %s", c.model.Provider, ReasonBreakerOpen))
			continue
		}
		ep := c.provider.(ports.EmbeddingProvider)
		slot := r.queue(c.model.Provider, c.provider.Local()).Enqueue()
		if err := slot.Wait(ctx); err != nil {
			slot.Release()
			r.breakerMoved(ctx, c.model.Provider, r.breakers.report(c.model.Provider, probe, outcomeNone))
			return domain.EmbedResponse{}, err
		}
		start := r.now()
		timeout := r.cfg.FirstTokenRemote
		if c.provider.Local() {
			timeout = r.cfg.FirstTokenLocal
		}
		ectx, cancel := context.WithTimeout(ctx, timeout)
		resp, err := ep.Embed(ectx, domain.EmbedRequest{
			Model:  c.model.Name(),
			Inputs: redacted,
		})
		cancel()
		slot.Release()

		rec := domain.UsageRecord{
			ThreadID: call.ThreadID,
			ModelID:  c.model.ID,
			Provider: c.model.Provider,
			InTokens: resp.InputTokens,
		}
		if err == nil && len(resp.Vectors) == len(redacted) {
			rec.Status = domain.UsageOK
			rec.CostMicroUSD = c.model.Cost(resp.InputTokens, 0)
			r.breakerMoved(ctx, c.model.Provider, r.breakers.report(c.model.Provider, probe, outcomeSuccess))
			r.record(ctx, rec, start)
			resp.Model = c.model.ID
			resp.Provider = c.model.Provider
			return resp, nil
		}
		if err == nil {
			err = fmt.Errorf("%s: embed returned %d vectors for %d inputs", c.model.Provider, len(resp.Vectors), len(redacted))
		}
		rec.Status = domain.UsageError
		rec.Error = err.Error()
		var pe *domain.ProviderError
		canRetry := errors.As(err, &pe) && pe.Retryable() && ctx.Err() == nil
		if canRetry && pe.Status == 429 {
			rec.Status = domain.UsageRateLimited
		}
		r.record(ctx, rec, start)
		if canRetry {
			r.breakerMoved(ctx, c.model.Provider, r.breakers.report(c.model.Provider, probe, outcomeFailure))
			errs = append(errs, err)
			continue
		}
		r.breakerMoved(ctx, c.model.Provider, r.breakers.report(c.model.Provider, probe, outcomeNone))
		return domain.EmbedResponse{}, err
	}
	return domain.EmbedResponse{}, fmt.Errorf("%w: class %q: %w", domain.ErrNoCandidate, class, errors.Join(errs...))
}
