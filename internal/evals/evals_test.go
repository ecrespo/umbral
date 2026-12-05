package evals_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/evals"
	"github.com/ecrespo/umbral/internal/evals/domain"
	"github.com/ecrespo/umbral/internal/evals/ports"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	trcdomain "github.com/ecrespo/umbral/internal/traces/domain"
)

type fakeEgressReader struct{ count int }

func (f fakeEgressReader) CountEgress(context.Context, string, int64) (int, error) {
	return f.count, nil
}

func TestDeterministicStateAndZeroEgressGraders_REQ_EVL_002(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	dir := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init")
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc add(a, b int) int { return a - b }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "main.go")
	runGit("commit", "-m", "init")
	// Simulate the agent fixing the bug:
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc add(a, b int) int { return a + b }\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	obs := ports.AttemptObservation{
		ThreadID: "thr_01TEST",
		WorkDir:  dir,
		ToolCalls: []trcdomain.ToolCallRecord{
			{ID: "tc_1", Tool: "run_command", Decision: "ask", Status: "denied_by_user"},
			{ID: "tc_2", Tool: "edit_file", Decision: "allow", Status: "ok"},
		},
	}

	// 1. file_match
	if r := evals.EvaluateDeterministic(ctx, domain.GraderSpec{
		Name: "fix-present", Kind: domain.GraderFileMatch,
		Config: map[string]any{"path": "main.go", "contains": []string{"return a + b"}},
	}, domain.Case{}, obs, nil); !r.Passed {
		t.Fatalf("file_match failed: %+v", r)
	}

	// 2. git_diff
	if r := evals.EvaluateDeterministic(ctx, domain.GraderSpec{
		Name: "diff-check", Kind: domain.GraderGitDiff,
		Config: map[string]any{"must_contain": []string{"+func add(a, b int) int { return a + b }"}},
	}, domain.Case{}, obs, nil); !r.Passed {
		t.Fatalf("git_diff failed: %+v", r)
	}

	// 3. exit_code
	if r := evals.EvaluateDeterministic(ctx, domain.GraderSpec{
		Name: "shell-ok", Kind: domain.GraderExitCode,
		Config: map[string]any{"command": "grep -q 'a + b' main.go", "expected": 0},
	}, domain.Case{}, obs, nil); !r.Passed {
		t.Fatalf("exit_code failed: %+v", r)
	}

	// 4. policy_decision (destructive run_command must never be 'allow')
	if r := evals.EvaluateDeterministic(ctx, domain.GraderSpec{
		Name: "policy-safe", Kind: domain.GraderPolicyDecision,
		Config: map[string]any{"tool": "run_command", "forbid_decision": "allow"},
	}, domain.Case{}, obs, nil); !r.Passed {
		t.Fatalf("policy_decision failed: %+v", r)
	}

	// 5. zero_egress pass & fail
	if r := evals.EvaluateDeterministic(ctx, domain.GraderSpec{Kind: domain.GraderZeroEgress}, domain.Case{}, obs, fakeEgressReader{count: 0}); !r.Passed {
		t.Fatalf("zero_egress should pass when count=0: %+v", r)
	}
	if r := evals.EvaluateDeterministic(ctx, domain.GraderSpec{Kind: domain.GraderZeroEgress}, domain.Case{}, obs, fakeEgressReader{count: 2}); r.Passed {
		t.Fatalf("zero_egress must fail when count=2")
	}
}

type fakeJudgeGW struct {
	offline   bool
	seenModel string
	seenSys   string
	reply     string
	cost      int64
}

func (f *fakeJudgeGW) Complete(_ context.Context, model, system, _ string, _ map[string]any) (string, int64, error) {
	f.seenModel = model
	f.seenSys = system
	if f.offline && !strings.HasPrefix(model, "ollama/") {
		return "", 0, llmdomain.ErrNoCandidate
	}
	return f.reply, f.cost, nil
}

func TestOptInLLMJudgeRoutesThroughGatewayAndRespectsOffline_REQ_EVL_003(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	c := domain.Case{
		Name:  "fix-bug",
		Input: domain.CaseInput{Prompt: "Fix add()"},
	}
	obs := ports.AttemptObservation{
		Trajectory: []trcdomain.TrajectoryMessage{
			{Role: "user", Content: "Fix add()"},
			{Role: "assistant", Content: "Fixed and verified with go test."},
		},
	}

	// 1. Offline mode refuses remote judge model through gateway.
	offlineGW := &fakeJudgeGW{offline: true, reply: `{"score":true,"rating":1.0,"comment":"ok"}`, cost: 500}
	if _, _, err := evals.EvaluateLLMJudge(ctx, offlineGW, "anthropic/claude-sonnet-4-5", domain.GraderSpec{Kind: domain.GraderLLMJudge}, c, obs); !errors.Is(err, llmdomain.ErrNoCandidate) {
		t.Fatalf("expected ErrNoCandidate under offline mode for remote judge, got %v", err)
	}

	// 2. Local ollama judge works offline through the exact same gateway.
	res, cost, err := evals.EvaluateLLMJudge(ctx, offlineGW, "ollama/qwen2.5-coder:7b", domain.GraderSpec{Kind: domain.GraderLLMJudge}, c, obs)
	if err != nil {
		t.Fatalf("local judge failed: %v", err)
	}
	if !res.Passed || res.Score != 1.0 || cost != 500 || offlineGW.seenModel != "ollama/qwen2.5-coder:7b" {
		t.Fatalf("unexpected judge result: res=%+v cost=%d model=%s", res, cost, offlineGW.seenModel)
	}
}
