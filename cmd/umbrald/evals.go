package main

import (
	"context"
	"strings"

	"github.com/ecrespo/umbral/internal/evals"
	"github.com/ecrespo/umbral/internal/evals/adapters/evalstore"
	"github.com/ecrespo/umbral/internal/llmgw"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/traces"
)

// routerJudgeGateway implements evals/ports.JudgeGateway strictly through llmgw.Router
// so offline mode, redaction, usage accounting, and egress_log always apply (REQ-EVL-003).
type routerJudgeGateway struct {
	router *llmgw.Router
}

func (g routerJudgeGateway) Complete(ctx context.Context, model, system, prompt string, responseSchema map[string]any) (string, int64, error) {
	seq, err := g.router.Stream(ctx, llmgw.Call{
		Model: model,
		Request: llmdomain.Request{
			System:          system,
			MaxOutputTokens: 1024,
			ResponseSchema:  responseSchema,
			Messages:        []llmdomain.Message{{Role: llmdomain.RoleUser, Text: prompt}},
		},
	})
	if err != nil {
		return "", 0, err
	}
	var out strings.Builder
	var cost int64
	for ev, err := range seq {
		if err != nil {
			return "", cost, err
		}
		switch ev.Kind {
		case llmdomain.EventTextDelta:
			out.WriteString(ev.Text)
		case llmdomain.EventUsage:
			cost += ev.Usage.CostMicroUSD
		case llmdomain.EventReasoningDelta, llmdomain.EventToolCall, llmdomain.EventDone, llmdomain.EventQueued, llmdomain.EventSent:
		}
	}
	return strings.TrimSpace(out.String()), cost, nil
}

func newEvalsService(db *store.Store, traceSvc *traces.Service, router *llmgw.Router) (*evals.Service, error) {
	st, err := evalstore.New(db)
	if err != nil {
		return nil, err
	}
	return evals.NewService(evals.Config{
		Store:  st,
		Traces: traceSvc,
		Judge:  routerJudgeGateway{router: router},
		Egress: st,
	})
}
