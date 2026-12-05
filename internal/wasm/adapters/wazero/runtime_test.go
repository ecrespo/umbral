package wazero

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/wasm/domain"
)

// Minimal valid WebAssembly 1.0 binary fixtures (zero external toolchain required):
//
//  1. wasmHelloWASI: imports wasi_snapshot_preview1.fd_write, has 1 memory page, exports "memory"
//     and "_start", places iov={ptr:16, len:10} at offset 0 and "hello-wasm" at offset 16,
//     calls fd_write(1, 0, 1, 8).
var wasmHelloWASI = []byte{
	0x00, 0x61, 0x73, 0x6d, // magic \0asm
	0x01, 0x00, 0x00, 0x00, // version 1
	// Type section (id=1): 2 types:
	//   type 0: (i32, i32, i32, i32) -> (i32)  [fd_write]
	//   type 1: () -> ()                       [_start]
	0x01, 0x0c, 0x02,
	0x60, 0x04, 0x7f, 0x7f, 0x7f, 0x7f, 0x01, 0x7f,
	0x60, 0x00, 0x00,
	// Import section (id=2): 1 import: "wasi_snapshot_preview1"."fd_write" (func type 0)
	0x02, 0x23, 0x01,
	0x16, 'w', 'a', 's', 'i', '_', 's', 'n', 'a', 'p', 's', 'h', 'o', 't', '_', 'p', 'r', 'e', 'v', 'i', 'e', 'w', '1',
	0x08, 'f', 'd', '_', 'w', 'r', 'i', 't', 'e',
	0x00, 0x00,
	// Function section (id=3): 1 function of type 1 (_start)
	0x03, 0x02, 0x01, 0x01,
	// Memory section (id=5): 1 memory, min=1 page
	0x05, 0x03, 0x01, 0x00, 0x01,
	// Export section (id=7): 2 exports: "memory" (mem 0), "_start" (func 1)
	0x07, 0x13, 0x02,
	0x06, 'm', 'e', 'm', 'o', 'r', 'y', 0x02, 0x00,
	0x06, '_', 's', 't', 'a', 'r', 't', 0x00, 0x01,
	// Code section (id=10): 1 body for _start: call fd_write(1, 0, 1, 8); drop
	0x0a, 0x0f, 0x01,
	0x0d, 0x00,
	0x41, 0x01, // i32.const 1 (stdout)
	0x41, 0x00, // i32.const 0 (iovs ptr)
	0x41, 0x01, // i32.const 1 (iovs len)
	0x41, 0x08, // i32.const 8 (nwritten ptr)
	0x10, 0x00, // call 0 (fd_write)
	0x1a, // drop
	0x0b, // end
	// Data section (id=11): 2 segments:
	//   offset 0: iov {ptr=16 (0x10), len=10 (0x0a)}
	//   offset 16: "hello-wasm"
	0x0b, 0x1d, 0x02,
	0x00, 0x41, 0x00, 0x0b, 0x08, 0x10, 0x00, 0x00, 0x00, 0x0a, 0x00, 0x00, 0x00,
	0x00, 0x41, 0x10, 0x0b, 0x0a, 'h', 'e', 'l', 'l', 'o', '-', 'w', 'a', 's', 'm',
}

// 2. wasmInfiniteLoop: exports "_start" containing (loop (br 0)) to prove timeout enforcement.
var wasmInfiniteLoop = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
	0x01, 0x04, 0x01, 0x60, 0x00, 0x00,
	0x03, 0x02, 0x01, 0x00,
	0x07, 0x0a, 0x01, 0x06, '_', 's', 't', 'a', 'r', 't', 0x00, 0x00,
	0x0a, 0x09, 0x01, 0x07, 0x00, 0x03, 0x40, 0x0c, 0x00, 0x0b, 0x0b,
}

// 3. wasmLargeMemory: declares min=32 pages (2 MiB) to prove MaxMemoryPages cap enforcement.
var wasmLargeMemory = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
	0x01, 0x04, 0x01, 0x60, 0x00, 0x00,
	0x03, 0x02, 0x01, 0x00,
	0x05, 0x03, 0x01, 0x00, 0x20, // min 32 pages
	0x07, 0x0a, 0x01, 0x06, '_', 's', 't', 'a', 'r', 't', 0x00, 0x00,
	0x0a, 0x04, 0x01, 0x02, 0x00, 0x0b,
}

// TestWazeroSandboxEnforcesDigestMemoryTimeoutAndWASIConfinement_REQ_WSM_001 verifies REQ-WSM-001
// and REQ-WSM-002:
// 1. Pinned valid WASI module runs cleanly under pure-Go wazero and writes stdout.
// 2. SHA-256 digest mismatch is refused BEFORE compilation.
// 3. Runaway infinite-loop WASM module is killed cleanly by wall-clock timeout.
// 4. Module exceeding MaxMemoryPages is rejected cleanly.
// 5. Root mount "/" is refused by WASI confinement validation.
func TestWazeroSandboxEnforcesDigestMemoryTimeoutAndWASIConfinement_REQ_WSM_001(t *testing.T) {
	ctx := t.Context()
	rt := New()

	// 1. Valid SHA-256 pinned WASI execution.
	out, err := rt.Execute(ctx, domain.ModuleSpec{
		PluginName:     "demo",
		ToolName:       "hello",
		WASMBytes:      wasmHelloWASI,
		ExpectedSHA256: domain.Digest(wasmHelloWASI),
		Limits:         domain.Limits{MaxMemoryPages: 4, Timeout: 2 * time.Second},
	}, domain.Invocation{})
	if err != nil {
		t.Fatalf("Execute hello WASI: %v", err)
	}
	if string(out.Stdout) != "hello-wasm" {
		t.Fatalf("expected stdout 'hello-wasm', got %q", string(out.Stdout))
	}

	// 2. Digest mismatch MUST fail before compilation.
	if _, err := rt.Execute(ctx, domain.ModuleSpec{
		PluginName:     "demo",
		ToolName:       "tampered",
		WASMBytes:      wasmHelloWASI,
		ExpectedSHA256: strings.Repeat("0", 64),
	}, domain.Invocation{}); !errors.Is(err, domain.ErrDigestMismatch) {
		t.Fatalf("expected ErrDigestMismatch, got %v", err)
	}

	// 3. Infinite loop MUST be terminated by wall-clock timeout.
	start := time.Now()
	_, err = rt.Execute(ctx, domain.ModuleSpec{
		PluginName:     "demo",
		ToolName:       "spin",
		WASMBytes:      wasmInfiniteLoop,
		ExpectedSHA256: domain.Digest(wasmInfiniteLoop),
		Limits:         domain.Limits{MaxMemoryPages: 4, Timeout: 60 * time.Millisecond},
	}, domain.Invocation{})
	if !errors.Is(err, domain.ErrTimeout) {
		t.Fatalf("expected ErrTimeout on infinite loop, got %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("infinite loop took too long to terminate: %s", time.Since(start))
	}

	// 4. Memory limit MUST reject module declaring 32 pages when capped at 4 pages.
	_, err = rt.Execute(ctx, domain.ModuleSpec{
		PluginName:     "demo",
		ToolName:       "oom",
		WASMBytes:      wasmLargeMemory,
		ExpectedSHA256: domain.Digest(wasmLargeMemory),
		Limits:         domain.Limits{MaxMemoryPages: 4, Timeout: 2 * time.Second},
	}, domain.Invocation{})
	if !errors.Is(err, domain.ErrMemoryLimit) {
		t.Fatalf("expected ErrMemoryLimit, got %v", err)
	}

	// 5. WASI mount of root "/" MUST be refused.
	_, err = rt.Execute(ctx, domain.ModuleSpec{
		PluginName:     "demo",
		ToolName:       "escape",
		WASMBytes:      wasmHelloWASI,
		ExpectedSHA256: domain.Digest(wasmHelloWASI),
		Mounts:         []domain.Mount{{HostPath: "/", GuestPath: "/host", ReadOnly: true}},
	}, domain.Invocation{})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expected ErrValidation refusing root mount, got %v", err)
	}
}
