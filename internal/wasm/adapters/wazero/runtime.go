// Package wazero implements internal/wasm/ports.Runtime using pure-Go github.com/tetratelabs/wazero
// (zero cgo, Art. 1/5) with SHA-256 digest verification, memory page caps, wall-clock timeout
// cancellation, and capability-based WASI filesystem confinement (REQ-WSM-001, REQ-WSM-002).
package wazero

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
	"github.com/tetratelabs/wazero/sys"

	"github.com/ecrespo/umbral/internal/wasm/domain"
	"github.com/ecrespo/umbral/internal/wasm/ports"
)

// Runtime implements ports.Runtime over pure-Go wazero.
type Runtime struct{}

var _ ports.Runtime = (*Runtime)(nil)

// New constructs a pure-Go wazero WASM runtime.
func New() *Runtime { return &Runtime{} }

// Execute verifies the SHA-256 digest, compiles and runs the WASM module inside an isolated
// per-invocation wazero runtime with strict memory page limits, timeout cancellation, and
// explicit WASI directory mounts only (no network sockets, no host env).
func (*Runtime) Execute(ctx context.Context, spec domain.ModuleSpec, inv domain.Invocation) (domain.Output, error) {
	spec, err := spec.Validate()
	if err != nil {
		return domain.Output{}, err
	}

	execCtx, cancel := context.WithTimeout(ctx, spec.Limits.Timeout)
	defer cancel()

	// Fresh isolated runtime per invocation with hard memory page ceiling & immediate context
	// cancellation (kills infinite loops cleanly on timeout, REQ-WSM-001).
	rcfg := wazero.NewRuntimeConfig().
		WithMemoryLimitPages(spec.Limits.MaxMemoryPages).
		WithCloseOnContextDone(true)

	rt := wazero.NewRuntimeWithConfig(execCtx, rcfg)
	defer func() {
		_ = rt.Close(context.WithoutCancel(ctx))
	}()

	if _, err := wasi_snapshot_preview1.Instantiate(execCtx, rt); err != nil {
		return domain.Output{}, fmt.Errorf("wasm: instantiate WASI: %w", err)
	}

	compiled, err := rt.CompileModule(execCtx, spec.WASMBytes)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "memory") && strings.Contains(strings.ToLower(err.Error()), "limit") {
			return domain.Output{}, fmt.Errorf("%w: %w", domain.ErrMemoryLimit, err)
		}
		return domain.Output{}, fmt.Errorf("wasm: compile module: %w", err)
	}

	stdout := &limitedBuffer{limit: spec.Limits.MaxOutputBytes}
	stderr := &limitedBuffer{limit: spec.Limits.MaxOutputBytes}

	mcfg := wazero.NewModuleConfig().
		WithName(spec.PluginName + "_" + spec.ToolName).
		WithStdin(bytes.NewReader(inv.Input)).
		WithStdout(stdout).
		WithStderr(stderr)

	if len(inv.Args) > 0 {
		mcfg = mcfg.WithArgs(inv.Args...)
	}
	for k, v := range inv.Env {
		mcfg = mcfg.WithEnv(k, v)
	}

	// Capability-based WASI filesystem confinement (REQ-WSM-002): ONLY explicitly granted mounts.
	if len(spec.Mounts) > 0 {
		fsCfg := wazero.NewFSConfig()
		for _, m := range spec.Mounts {
			if m.ReadOnly {
				fsCfg = fsCfg.WithReadOnlyDirMount(m.HostPath, m.GuestPath)
			} else {
				fsCfg = fsCfg.WithDirMount(m.HostPath, m.GuestPath)
			}
		}
		mcfg = mcfg.WithFSConfig(fsCfg)
	}

	mod, runErr := rt.InstantiateModule(execCtx, compiled, mcfg)
	if mod != nil {
		_ = mod.Close(context.WithoutCancel(ctx))
	}

	out := domain.Output{
		Stdout: stdout.Bytes(),
		Stderr: stderr.Bytes(),
	}

	if runErr != nil {
		if errors.Is(execCtx.Err(), context.DeadlineExceeded) {
			return out, fmt.Errorf("%w: %w", domain.ErrTimeout, runErr)
		}
		var exitErr *sys.ExitError
		if errors.As(runErr, &exitErr) {
			out.ExitCode = exitErr.ExitCode()
			if out.ExitCode == 0 {
				return out, nil
			}
			return out, fmt.Errorf("wasm: module exited with code %d", out.ExitCode)
		}
		if strings.Contains(strings.ToLower(runErr.Error()), "memory") {
			return out, fmt.Errorf("%w: %w", domain.ErrMemoryLimit, runErr)
		}
		return out, fmt.Errorf("wasm: execute: %w", runErr)
	}
	return out, nil
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if b.limit <= 0 {
		return len(p), nil
	}
	rem := b.limit - b.buf.Len()
	if rem <= 0 {
		return len(p), nil
	}
	if len(p) > rem {
		_, _ = b.buf.Write(p[:rem])
		return len(p), nil
	}
	_, _ = b.buf.Write(p)
	return len(p), nil
}

func (b *limitedBuffer) Bytes() []byte {
	return append([]byte(nil), b.buf.Bytes()...)
}
