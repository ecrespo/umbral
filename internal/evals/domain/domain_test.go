package domain_test

import (
	"math"
	"testing"

	"github.com/ecrespo/umbral/internal/evals/domain"
	trcdomain "github.com/ecrespo/umbral/internal/traces/domain"
)

func toolMsg(calls ...struct{ name, args string }) []trcdomain.TrajectoryMessage {
	tcs := make([]trcdomain.TrajectoryToolCall, 0, len(calls))
	for i, c := range calls {
		tcs = append(tcs, trcdomain.TrajectoryToolCall{
			ID:   "tc_" + string(rune('a'+i)),
			Type: "function",
			Function: trcdomain.TrajectoryFunction{
				Name:      c.name,
				Arguments: c.args,
			},
		})
	}
	return []trcdomain.TrajectoryMessage{{Role: "assistant", ToolCalls: tcs}}
}

func TestTrajectoryMatchersStrictUnorderedSubsetSuperset_REQ_EVL_002(t *testing.T) {
	t.Parallel()

	ref := toolMsg(
		struct{ name, args string }{"read_file", `{"path":"./cmd/main.go"}`},
		struct{ name, args string }{"run_command", `{"cmd":"go test ./..."}`},
	)
	sameOrder := toolMsg(
		struct{ name, args string }{"read_file", `{"path":"./cmd/main.go"}`},
		struct{ name, args string }{"run_command", `{"cmd":"go test ./..."}`},
	)
	reordered := toolMsg(
		struct{ name, args string }{"run_command", `{"cmd":"go test ./..."}`},
		struct{ name, args string }{"read_file", `{"path":"./cmd/main.go"}`},
	)
	subsetActual := toolMsg(
		struct{ name, args string }{"read_file", `{"path":"./cmd/main.go"}`},
	)
	supersetActual := toolMsg(
		struct{ name, args string }{"list_dir", `{"path":"."}`},
		struct{ name, args string }{"read_file", `{"path":"./cmd/main.go"}`},
		struct{ name, args string }{"run_command", `{"cmd":"go test ./..."}`},
	)

	if res := domain.MatchTrajectory(sameOrder, ref, domain.TrajectoryMatchOptions{Mode: domain.MatchStrict}); !res.Passed {
		t.Fatalf("strict should pass on identical trajectory: %+v", res)
	}
	if res := domain.MatchTrajectory(reordered, ref, domain.TrajectoryMatchOptions{Mode: domain.MatchStrict}); res.Passed {
		t.Fatalf("strict must fail on reordered trajectory")
	}
	if res := domain.MatchTrajectory(reordered, ref, domain.TrajectoryMatchOptions{Mode: domain.MatchUnordered}); !res.Passed {
		t.Fatalf("unordered should pass on reordered trajectory: %+v", res)
	}
	if res := domain.MatchTrajectory(subsetActual, ref, domain.TrajectoryMatchOptions{Mode: domain.MatchSubset}); !res.Passed {
		t.Fatalf("subset should pass when actual ⊆ reference: %+v", res)
	}
	if res := domain.MatchTrajectory(supersetActual, ref, domain.TrajectoryMatchOptions{Mode: domain.MatchSubset}); res.Passed {
		t.Fatalf("subset must fail when actual has unexpected extra calls")
	}
	if res := domain.MatchTrajectory(supersetActual, ref, domain.TrajectoryMatchOptions{Mode: domain.MatchSuperset}); !res.Passed {
		t.Fatalf("superset should pass when actual ⊇ reference: %+v", res)
	}
	if res := domain.MatchTrajectory(subsetActual, ref, domain.TrajectoryMatchOptions{Mode: domain.MatchSuperset}); res.Passed {
		t.Fatalf("superset must fail when required reference call is missing")
	}

	// tool_args_match_mode: ignore, subset, superset + per-tool overrides (path_norm, regex, ignore_keys)
	extraArgActual := toolMsg(
		struct{ name, args string }{"read_file", `{"path":"cmd/main.go","lines":50}`},
		struct{ name, args string }{"run_command", `{"cmd":"go test -v ./...","timeout_s":30}`},
	)
	if res := domain.MatchTrajectory(extraArgActual, ref, domain.TrajectoryMatchOptions{
		Mode:              domain.MatchStrict,
		ToolArgsMatchMode: domain.ArgsIgnore,
	}); !res.Passed {
		t.Fatalf("args ignore should pass: %+v", res)
	}
	if res := domain.MatchTrajectory(extraArgActual, ref, domain.TrajectoryMatchOptions{
		Mode: domain.MatchStrict,
		Overrides: map[string]domain.ToolArgsOverride{
			"read_file": {
				Mode:          domain.ArgsExact,
				IgnoreKeys:    []string{"lines"},
				NormalizePath: []string{"path"},
			},
			"run_command": {
				Mode:       domain.ArgsExact,
				IgnoreKeys: []string{"timeout_s"},
				RegexKeys:  map[string]string{"cmd": `^go test .*`},
			},
		},
	}); !res.Passed {
		t.Fatalf("per-tool overrides (path_norm + ignore_keys + regex) should pass: %+v", res)
	}

	// ArgsSubset vs ArgsSuperset
	smallArg := toolMsg(struct{ name, args string }{"read_file", `{"path":"a.go"}`})
	bigArg := toolMsg(struct{ name, args string }{"read_file", `{"path":"a.go","limit":100}`})
	if res := domain.MatchTrajectory(smallArg, bigArg, domain.TrajectoryMatchOptions{Mode: domain.MatchStrict, ToolArgsMatchMode: domain.ArgsSubset}); !res.Passed {
		t.Fatalf("args subset should pass when actual args ⊆ ref args")
	}
	if res := domain.MatchTrajectory(bigArg, smallArg, domain.TrajectoryMatchOptions{Mode: domain.MatchStrict, ToolArgsMatchMode: domain.ArgsSuperset}); !res.Passed {
		t.Fatalf("args superset should pass when actual args ⊇ ref args")
	}
}

func TestPassAtKAndPassPowKMath_REQ_EVL_002(t *testing.T) {
	t.Parallel()

	// n=5, c=2, k=1 => pass@1 = 0.4, pass^1 = 0.4
	if got := domain.PassAtK(5, 2, 1); math.Abs(got-0.4) > 1e-9 {
		t.Fatalf("PassAtK(5,2,1) = %v, want 0.4", got)
	}
	// n=5, c=2, k=2 => 1 - (3/5)*(2/4) = 1 - 0.3 = 0.7
	if got := domain.PassAtK(5, 2, 2); math.Abs(got-0.7) > 1e-9 {
		t.Fatalf("PassAtK(5,2,2) = %v, want 0.7", got)
	}
	// n=5, c=2, k=4 => n-c=3 < 4 => 1.0
	if got := domain.PassAtK(5, 2, 4); got != 1.0 {
		t.Fatalf("PassAtK(5,2,4) = %v, want 1.0", got)
	}
	// pass^k: (2/5)^2 = 0.16
	if got := domain.PassPowK(5, 2, 2); math.Abs(got-0.16) > 1e-9 {
		t.Fatalf("PassPowK(5,2,2) = %v, want 0.16", got)
	}
	if got := domain.PassPowK(5, 0, 3); got != 0 {
		t.Fatalf("PassPowK(5,0,3) = %v, want 0", got)
	}
	if got := domain.PassPowK(5, 5, 3); got != 1.0 {
		t.Fatalf("PassPowK(5,5,3) = %v, want 1.0", got)
	}
}
