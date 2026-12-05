package main

import (
	"slices"
	"testing"

	harnessdomain "github.com/ecrespo/umbral/internal/harness/domain"
)

func TestDaemonHarnessProfileConfiguresAllMiddlewares_REQ_HRN_001(t *testing.T) {
	t.Parallel()

	p := harnessdomain.DefaultProfile()
	p.VerifyCommands = []string{"go test ./..."}
	pipe := newHarnessPipeline(p, t.TempDir(), nil)
	want := []string{"offload", "doom_loop", "tool_repair", "verification"}
	if got := pipe.Names(); !slices.Equal(got, want) {
		t.Fatalf("configured middlewares = %v, want %v", got, want)
	}
}
