package harness_test

import (
	"context"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/harness"
	"github.com/ecrespo/umbral/internal/harness/domain"
)

type stubCmdRunner struct {
	results []struct {
		code int
		out  string
	}
	calls int
}

func (s *stubCmdRunner) Run(_ context.Context, _, _ string) (int, string, error) {
	idx := min(s.calls, len(s.results)-1)
	s.calls++
	return s.results[idx].code, s.results[idx].out, nil
}

type stubRubricJudge struct {
	passed   bool
	feedback string
	calls    int
}

func (s *stubRubricJudge) Grade(_ context.Context, _, _, _ string) (bool, string, error) {
	s.calls++
	return s.passed, s.feedback, nil
}

func TestBeforeStopVerificationFeedsFailuresBackAndCapsRetries_REQ_HRN_005(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	// 1. First verification fails -> feeds concrete stderr back into Loop 1; second succeeds -> allows stop.
	runner := &stubCmdRunner{
		results: []struct {
			code int
			out  string
		}{
			{code: 1, out: "FAIL sum_test.go:12: got 3 want 5"},
			{code: 0, out: "ok github.com/example/sum 0.01s"},
		},
	}
	mw := harness.NewVerificationMiddleware(runner, []string{"go test ./..."}, 2)
	tc := &domain.TurnContext{ThreadID: "thr_1", TurnID: "trn_1", CWD: "/work", Mode: "auto-edit"}

	v1, err := mw.BeforeStop(ctx, tc, "I think it is fixed")
	if err != nil {
		t.Fatal(err)
	}
	if v1.Allow || !strings.Contains(v1.Feedback, "sum_test.go:12") {
		t.Fatalf("expected failure feedback on first BeforeStop, got %+v", v1)
	}

	v2, err := mw.BeforeStop(ctx, tc, "Fixed and tested")
	if err != nil {
		t.Fatal(err)
	}
	if !v2.Allow {
		t.Fatalf("expected Allow=true after verification passes, got %+v", v2)
	}

	// 2. Retries are capped at maxRetries so a persistent failure never loops forever.
	alwaysFail := &stubCmdRunner{
		results: []struct {
			code int
			out  string
		}{{code: 2, out: "syntax error"}},
	}
	mwCap := harness.NewVerificationMiddleware(alwaysFail, []string{"go build ./..."}, 2)
	tcCap := &domain.TurnContext{ThreadID: "thr_2", TurnID: "trn_2", CWD: "/work", Mode: "normal"}
	for i := 1; i <= 2; i++ {
		v, err := mwCap.BeforeStop(ctx, tcCap, "attempt")
		if err != nil || v.Allow {
			t.Fatalf("attempt %d should reject stop while within retry cap: v=%+v err=%v", i, v, err)
		}
	}
	vFinal, err := mwCap.BeforeStop(ctx, tcCap, "attempt 3")
	if err != nil || !vFinal.Allow || vFinal.SpanAttrs["retries_exhausted"] != true {
		t.Fatalf("attempt 3 must cap retries and allow stop cleanly: v=%+v err=%v", vFinal, err)
	}

	// 3. Read-only `ask` mode never executes project verifiers unasked (Art. 5).
	askRunner := &stubCmdRunner{results: []struct {
		code int
		out  string
	}{{code: 1, out: "fail"}}}
	mwAsk := harness.NewVerificationMiddleware(askRunner, []string{"go test ./..."}, 2)
	vAsk, err := mwAsk.BeforeStop(ctx, &domain.TurnContext{CWD: "/work", Mode: "ask"}, "answer")
	if err != nil || !vAsk.Allow || askRunner.calls != 0 {
		t.Fatalf("ask mode must skip verifiers: v=%+v calls=%d", vAsk, askRunner.calls)
	}

	// 4. Opt-in RubricMiddleware rejects then allows when judge passes.
	judge := &stubRubricJudge{passed: false, feedback: "missing edge-case explanation"}
	rmw := harness.NewRubricMiddleware(harness.RubricConfig{
		Judge:      judge,
		Model:      "ollama/local-judge",
		Rubric:     "must explain edge cases",
		MaxRetries: 1,
	})
	tcRub := &domain.TurnContext{ThreadID: "thr_3", TurnID: "trn_3"}
	vr1, err := rmw.BeforeStop(ctx, tcRub, "done")
	if err != nil || vr1.Allow || !strings.Contains(vr1.Feedback, "edge-case") {
		t.Fatalf("expected rubric feedback, got %+v err=%v", vr1, err)
	}
	judge.passed = true
	vr2, err := rmw.BeforeStop(ctx, tcRub, "done with edge cases")
	if err != nil || !vr2.Allow {
		t.Fatalf("expected rubric pass, got %+v err=%v", vr2, err)
	}
}
