package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/ecrespo/umbral/internal/bus"
	mcpdomain "github.com/ecrespo/umbral/internal/mcp/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/tools/adapters/registry"
	toolsdomain "github.com/ecrespo/umbral/internal/tools/domain"
	wazeroadapter "github.com/ecrespo/umbral/internal/wasm/adapters/wazero"
	wasmdomain "github.com/ecrespo/umbral/internal/wasm/domain"
)

// Minimal valid WASI binary writing "hello-wasm" to stdout (same standard fixture as T-F3-08).
var e2eHelloWASM = []byte{
	0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
	0x01, 0x0c, 0x02, 0x60, 0x04, 0x7f, 0x7f, 0x7f, 0x7f, 0x01, 0x7f, 0x60, 0x00, 0x00,
	0x02, 0x23, 0x01,
	0x16, 'w', 'a', 's', 'i', '_', 's', 'n', 'a', 'p', 's', 'h', 'o', 't', '_', 'p', 'r', 'e', 'v', 'i', 'e', 'w', '1',
	0x08, 'f', 'd', '_', 'w', 'r', 'i', 't', 'e', 0x00, 0x00,
	0x03, 0x02, 0x01, 0x01,
	0x05, 0x03, 0x01, 0x00, 0x01,
	0x07, 0x13, 0x02, 0x06, 'm', 'e', 'm', 'o', 'r', 'y', 0x02, 0x00, 0x06, '_', 's', 't', 'a', 'r', 't', 0x00, 0x01,
	0x0a, 0x0f, 0x01, 0x0d, 0x00, 0x41, 0x01, 0x41, 0x00, 0x41, 0x01, 0x41, 0x08, 0x10, 0x00, 0x1a, 0x0b,
	0x0b, 0x1d, 0x02,
	0x00, 0x41, 0x00, 0x0b, 0x08, 0x10, 0x00, 0x00, 0x00, 0x0a, 0x00, 0x00, 0x00,
	0x00, 0x41, 0x10, 0x0b, 0x0a, 'h', 'e', 'l', 'l', 'o', '-', 'w', 'a', 's', 'm',
}

// TestWASMPluginLoadsPinnedModuleAndEnforcesConfinement_REQ_WSM_002 verifies REQ-WSM-002 and
// REQ-WSM-003 end-to-end through pluginstore + loadPluginWASMTools + wazero + registry:
// 1. Installing a plugin bundle with a SHA-256 pinned .wasm module registers `wasm_demo_hello`.
// 2. Invoking it executes pure-Go wazero and returns stdout with Tainted=true.
// 3. Tampering with the on-disk .wasm bytes after install triggers ErrDigestMismatch on load.
func TestWASMPluginLoadsPinnedModuleAndEnforcesConfinement_REQ_WSM_002(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	tmp := t.TempDir()
	db, err := store.Open(ctx, store.Options{Path: filepath.Join(tmp, "umbral.db")})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	eventBus := bus.New()
	logger := slog.New(slog.DiscardHandler)
	skillStore, err := newSkills(ctx, db, eventBus, logger)
	if err != nil {
		t.Fatal(err)
	}
	plugins, err := newPlugins(ctx, db, noopPluginServers{}, skillStore, eventBus, logger)
	if err != nil {
		t.Fatal(err)
	}

	// Build a plugin bundle containing umbral-plugin.toml + tools/hello.wasm.
	bundleDir := filepath.Join(tmp, "src-bundle")
	if err := os.MkdirAll(filepath.Join(bundleDir, "tools"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundleDir, "tools", "hello.wasm"), e2eHelloWASM, 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf(`
name = "demo"
version = "0.1.0"
description = "Demo WASM plugin"

[[wasm_tools]]
name = "hello"
description = "Say hello from WASM"
module_path = "tools/hello.wasm"
sha256 = "%s"
risk = "ReadOnly"
read_only_mount = true
max_memory_pages = 8
timeout_ms = 2000
`, wasmdomain.Digest(e2eHelloWASM))
	if err := os.WriteFile(filepath.Join(bundleDir, "umbral-plugin.toml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}

	insp, err := plugins.Inspect(ctx, bundleDir)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if _, err := plugins.Install(ctx, bundleDir, insp.SHA256); err != nil {
		t.Fatalf("Install: %v", err)
	}

	reg, err := registry.New()
	if err != nil {
		t.Fatal(err)
	}
	pluginsDir := filepath.Join(filepath.Dir(db.Path()), "plugins")
	n, err := loadPluginWASMTools(ctx, pluginsDir, plugins, reg, wazeroadapter.New(), logger)
	if err != nil || n != 1 {
		t.Fatalf("loadPluginWASMTools: n=%d err=%v", n, err)
	}

	// Execute registered `wasm_demo_hello` tool through registry.
	env := toolsdomain.Env{ThreadID: "thr_1", Cwd: tmp, WriteRoot: tmp}
	call := toolsdomain.Call{Tool: "wasm_demo_hello", Input: json.RawMessage(`{}`)}
	act, err := reg.Action(env, call)
	if err != nil {
		t.Fatalf("Action: %v", err)
	}
	dec := (secdomain.Policy{}).Decide(act, secdomain.ModeAsk, nil, false)
	res, err := reg.Invoke(ctx, env, call, toolsdomain.Grant{Action: act, Decision: dec})
	if err != nil {
		t.Fatalf("Invoke wasm_demo_hello: %v", err)
	}
	if res.Text != "hello-wasm" || !res.Tainted {
		t.Fatalf("expected stdout='hello-wasm' and Tainted=true, got %+v", res)
	}

	// Tamper with installed .wasm bytes on disk -> reload MUST refuse with ErrDigestMismatch!
	installedWasm := filepath.Join(pluginsDir, "demo", "tools", "hello.wasm")
	tampered := append([]byte(nil), e2eHelloWASM...)
	tampered[len(tampered)-1] ^= 0xff
	if err := os.WriteFile(installedWasm, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	reg2, _ := registry.New()
	if _, err := loadPluginWASMTools(ctx, pluginsDir, plugins, reg2, wazeroadapter.New(), logger); !errors.Is(err, wasmdomain.ErrDigestMismatch) {
		t.Fatalf("expected ErrDigestMismatch after tampering with .wasm on disk, got %v", err)
	}
}

type noopPluginServers struct{}

func (noopPluginServers) Check(_ context.Context, _ mcpdomain.AddParams) error { return nil }
func (noopPluginServers) Add(_ context.Context, _ mcpdomain.AddParams) (mcpdomain.Server, error) {
	return mcpdomain.Server{}, nil
}

func (noopPluginServers) Remove(_ context.Context, _ string) error { return nil }
func (noopPluginServers) List(_ context.Context) ([]mcpdomain.Server, error) {
	return nil, nil
}
