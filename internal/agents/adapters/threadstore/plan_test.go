package threadstore

import (
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

func TestThreadStorePersistsPlanAndParentThread_REQ_HRN_006(t *testing.T) {
	st := open(t)
	parent := domain.Thread{
		ID:             "thr_parent",
		Title:          "Parent",
		Mode:           secdomain.ModeNormal,
		ModelClass:     "code",
		Cwd:            "/tmp",
		State:          domain.StateIdle,
		AttentionState: "idle",
		MaxSteps:       10,
		BudgetTokens:   10000,
		HarnessProfile: "default",
		CreatedAt:      100,
		UpdatedAt:      100,
	}
	if err := st.CreateThread(t.Context(), parent); err != nil {
		t.Fatalf("CreateThread parent: %v", err)
	}
	steps := []domain.PlanStep{
		{ID: "s1", Title: "Read code", Status: "done"},
		{ID: "s2", Title: "Fix bug", Status: "blocked", Notes: "awaiting approval"},
	}
	if err := st.SetPlan(t.Context(), parent.ID, steps, 200); err != nil {
		t.Fatalf("SetPlan: %v", err)
	}

	gotSteps, err := st.Plan(t.Context(), parent.ID)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(gotSteps) != 2 || gotSteps[1].Status != "blocked" || gotSteps[1].Notes != "awaiting approval" {
		t.Fatalf("unexpected persisted plan: %+v", gotSteps)
	}

	gotThread, err := st.Thread(t.Context(), parent.ID)
	if err != nil {
		t.Fatalf("Thread: %v", err)
	}
	if gotThread.HarnessProfile != "default" || len(gotThread.Plan) != 2 {
		t.Fatalf("expected harness_profile and plan hydrated on Thread, got %+v", gotThread)
	}
}
