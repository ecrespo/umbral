package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/ecrespo/umbral/internal/plugins/adapters/pluginstore"
	plgdomain "github.com/ecrespo/umbral/internal/plugins/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/adapters/registry"
	"github.com/ecrespo/umbral/internal/tools/adapters/wasmtools"
	wazeroadapter "github.com/ecrespo/umbral/internal/wasm/adapters/wazero"
	wasmports "github.com/ecrespo/umbral/internal/wasm/ports"
)

// loadPluginWASMTools compiles and registers every SHA-256 pinned WASM tool declared by
// installed plugins into reg using the pure-Go wazero runtime (DD-022, REQ-WSM-001..003).
func loadPluginWASMTools(
	ctx context.Context,
	pluginsDir string,
	plugins *pluginstore.Service,
	reg *registry.Registry,
	wasmRT wasmports.Runtime,
	logger *slog.Logger,
) (int, error) {
	if plugins == nil || reg == nil {
		return 0, nil
	}
	if wasmRT == nil {
		wasmRT = wazeroadapter.New()
	}
	list, err := plugins.List(ctx)
	if err != nil {
		return 0, err
	}
	loaded := 0
	for _, p := range list {
		n, err := registerPluginWASMTools(pluginsDir, p, reg, wasmRT)
		if err != nil {
			if logger != nil {
				logger.Warn("refused plugin WASM tool", slog.String("plugin", p.Name()), slog.Any("error", err))
			}
			return loaded, err
		}
		loaded += n
	}
	return loaded, nil
}

func registerPluginWASMTools(pluginsDir string, p plgdomain.Plugin, reg *registry.Registry, wasmRT wasmports.Runtime) (int, error) {
	count := 0
	for _, wt := range p.Manifest.WASMTools {
		modPath := filepath.Join(pluginsDir, p.Name(), filepath.FromSlash(wt.ModulePath))
		raw, err := os.ReadFile(modPath) // #nosec G304 -- path validated by plugin manifest isEntry inside owner-only pluginsDir
		if err != nil {
			return count, fmt.Errorf("wasm plugin %s/%s: read module: %w", p.Name(), wt.Name, err)
		}
		tool, err := wasmtools.NewTool(wasmtools.ToolConfig{
			PluginName:     p.Name(),
			ToolName:       wt.Name,
			Description:    wt.Description,
			WASMBytes:      raw,
			ExpectedSHA256: wt.SHA256,
			Risk:           secdomain.Risk(wt.Risk),
			ReadOnlyMount:  wt.ReadOnlyMount,
			WriteMount:     wt.WriteMount,
			Limits:         wasmtools.LimitsFromManifest(wt.MaxMemoryPages, wt.TimeoutMs),
			Runtime:        wasmRT,
		})
		if err != nil {
			return count, err
		}
		if err := reg.Register(tool); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}
