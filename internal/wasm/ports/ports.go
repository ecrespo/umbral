// Package ports defines the hexagonal boundaries for internal/wasm (DD-022, REQ-WSM-001..003).
package ports

import (
	"context"

	"github.com/ecrespo/umbral/internal/wasm/domain"
)

// Runtime executes SHA-256 pinned WASM modules inside a memory-, time-, and WASI-confined sandbox.
type Runtime interface {
	Execute(ctx context.Context, spec domain.ModuleSpec, inv domain.Invocation) (domain.Output, error)
}
