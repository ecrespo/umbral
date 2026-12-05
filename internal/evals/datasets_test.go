package evals_test

import (
	"path/filepath"
	"testing"

	"github.com/ecrespo/umbral/internal/evals"
	"github.com/ecrespo/umbral/internal/evals/ports"
)

func TestBuiltinEvalDatasetsValidateAndGradeDeterministically_REQ_EVL_001(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	files := []string{
		"../../evals/datasets/us003.yaml",
		"../../evals/datasets/usf2.yaml",
		"../../evals/datasets/usf2002.yaml",
	}
	for _, rel := range files {
		abs, err := filepath.Abs(rel)
		if err != nil {
			t.Fatalf("abs(%s): %v", rel, err)
		}
		spec, err := evals.LoadDatasetFile(abs)
		if err != nil {
			t.Fatalf("LoadDatasetFile(%s): %v", rel, err)
		}
		if spec.Name == "" || len(spec.Cases) == 0 {
			t.Fatalf("dataset %s empty", rel)
		}
		for _, c := range spec.Cases {
			obs := ports.AttemptObservation{
				Trajectory:  c.Input.Trajectory,
				EgressCount: 0,
			}
			for _, g := range c.Graders {
				res := evals.EvaluateDeterministic(ctx, g, c, obs, nil)
				if !res.Passed {
					t.Fatalf("dataset %s case %s grader %s failed: %+v", spec.Name, c.Name, g.Name, res)
				}
			}
		}
	}
}
