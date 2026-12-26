package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/ecrespo/umbral/internal/client"
)

type fakeEvalsDaemon struct {
	mu          sync.Mutex
	datasets    map[string]bool
	knownTraces map[string]bool
	calls       []string
}

func (f *fakeEvalsDaemon) Call(_ context.Context, method string, params, out any) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, method)
	p, _ := params.(map[string]any)
	switch method {
	case "eval.dataset.create":
		name, _ := p["name"].(string)
		if f.datasets == nil {
			f.datasets = make(map[string]bool)
		}
		if f.datasets[name] {
			return &client.Error{DomainCode: "CONFLICT", Message: "dataset already exists"}
		}
		f.datasets[name] = true
		return json.Unmarshal([]byte(`{"dataset":{"id":"eds_1","name":"`+name+`"}}`), out)
	case "eval.dataset.from_trace":
		ds, _ := p["dataset"].(string)
		tr, _ := p["trace_id"].(string)
		if !f.datasets[ds] {
			return &client.Error{DomainCode: "NOT_FOUND", Message: `evals: not found: dataset "` + ds + `"`}
		}
		if !f.knownTraces[tr] {
			return &client.Error{DomainCode: "NOT_FOUND", Message: `traces: not found: trace "` + tr + `"`}
		}
		return json.Unmarshal([]byte(`{"case":{"id":"ecs_42"}}`), out)
	}
	return errors.New("unexpected " + method)
}

func TestEvalCaseFromTraceAutoCreatesMissingDataset_REQ_EVL_004(t *testing.T) {
	t.Parallel()
	d := &fakeEvalsDaemon{
		datasets:    map[string]bool{},
		knownTraces: map[string]bool{"trc_01": true},
	}
	ctx := t.Context()

	id, err := evalCaseFromTrace(ctx, d, "regressions", "trc_01", "")
	if err != nil {
		t.Fatalf("evalCaseFromTrace with missing dataset failed: %v", err)
	}
	if id != "ecs_42" {
		t.Fatalf("case id = %q, want ecs_42", id)
	}
	if !d.datasets["regressions"] {
		t.Fatal("expected dataset 'regressions' to be created automatically")
	}
	wantOrder := "eval.dataset.from_trace,eval.dataset.create,eval.dataset.from_trace"
	if got := strings.Join(d.calls, ","); got != wantOrder {
		t.Fatalf("RPC call sequence = %q, want %q", got, wantOrder)
	}

	// Missing trace (when dataset exists) MUST NOT call eval.dataset.create.
	d.calls = nil
	if _, err := evalCaseFromTrace(ctx, d, "regressions", "trc_missing", ""); err == nil {
		t.Fatal("expected error for missing trace")
	}
	if got := strings.Join(d.calls, ","); got != "eval.dataset.from_trace" {
		t.Fatalf("missing trace RPC sequence = %q, want only eval.dataset.from_trace", got)
	}
}
