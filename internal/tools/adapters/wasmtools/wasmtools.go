// Package wasmtools adapts SHA-256 pinned WASM plugin modules into internal/tools/ports.Tool
// registered under `wasm_<plugin>_<tool>` with declared risk classification (ReadOnly default,
// WriteFS only when explicitly granted and mediated by security.Decide()) and mandatory
// untrusted taint propagation (`tainted = true`, REQ-WSM-002, REQ-WSM-003, REQ-SEC-006).
package wasmtools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
	wasmdomain "github.com/ecrespo/umbral/internal/wasm/domain"
	wasmports "github.com/ecrespo/umbral/internal/wasm/ports"
)

var validSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

// ToolConfig defines one WASM-backed tool to register in the daemon tool registry.
type ToolConfig struct {
	PluginName     string
	ToolName       string
	Description    string
	WASMBytes      []byte
	ExpectedSHA256 string
	Risk           secdomain.Risk // RiskReadOnly (default) or RiskWriteFS (only with WriteMount)
	ReadOnlyMount  bool
	WriteMount     bool
	Limits         wasmdomain.Limits
	Runtime        wasmports.Runtime
}

type wasmTool struct {
	name          string
	description   string
	risk          secdomain.Risk
	readOnlyMount bool
	writeMount    bool
	spec          wasmdomain.ModuleSpec
	rt            wasmports.Runtime
}

// NewTool validates cfg and returns a ports.Tool named `wasm_<plugin>_<tool>` (REQ-WSM-003).
func NewTool(cfg ToolConfig) (ports.Tool, error) {
	if cfg.Runtime == nil {
		return nil, errors.New("wasmtools: Runtime is required")
	}
	plugin := strings.TrimSpace(cfg.PluginName)
	tool := strings.TrimSpace(cfg.ToolName)
	if !validSlug.MatchString(plugin) || !validSlug.MatchString(tool) {
		return nil, fmt.Errorf("%w: invalid plugin/tool slug (%q, %q)", wasmdomain.ErrValidation, plugin, tool)
	}
	risk := cfg.Risk
	if risk == "" {
		risk = secdomain.RiskReadOnly
	}
	switch risk {
	case secdomain.RiskReadOnly:
		if cfg.WriteMount {
			return nil, fmt.Errorf("%w: ReadOnly WASM tool cannot request write_mount", wasmdomain.ErrValidation)
		}
	case secdomain.RiskWriteFS:
		if !cfg.WriteMount {
			return nil, fmt.Errorf("%w: WriteFS WASM tool requires explicit write_mount=true", wasmdomain.ErrValidation)
		}
	default:
		return nil, fmt.Errorf("%w: WASM tools may only declare ReadOnly or WriteFS risk (got %q)", wasmdomain.ErrValidation, risk)
	}

	modSpec, err := (wasmdomain.ModuleSpec{
		PluginName:     plugin,
		ToolName:       tool,
		WASMBytes:      append([]byte(nil), cfg.WASMBytes...),
		ExpectedSHA256: cfg.ExpectedSHA256,
		Limits:         cfg.Limits,
	}).Validate()
	if err != nil {
		return nil, err
	}
	desc := strings.TrimSpace(cfg.Description)
	if desc == "" {
		desc = fmt.Sprintf("Sandboxed WASM plugin tool %s from %s", tool, plugin)
	}
	return &wasmTool{
		name:          fmt.Sprintf("wasm_%s_%s", plugin, tool),
		description:   desc,
		risk:          risk,
		readOnlyMount: cfg.ReadOnlyMount,
		writeMount:    cfg.WriteMount,
		spec:          modSpec,
		rt:            cfg.Runtime,
	}, nil
}

func (t *wasmTool) Spec() domain.Spec {
	return domain.Spec{
		Name:        t.name,
		Description: t.description,
		Risk:        t.risk,
		InputSchema: map[string]any{
			"type":                 "object",
			"additionalProperties": true,
		},
	}
}

func (t *wasmTool) Action(env domain.Env, _ json.RawMessage) (secdomain.Action, error) {
	return secdomain.Action{
		ThreadID:  env.ThreadID,
		Tool:      t.name,
		Risk:      t.risk,
		Target:    env.Cwd,
		Cwd:       env.Cwd,
		WriteRoot: env.WriteRoot,
	}, nil
}

func (t *wasmTool) Summary(_ json.RawMessage) string {
	return "run " + t.name
}

func (t *wasmTool) Run(ctx context.Context, env domain.Env, input json.RawMessage) (domain.Result, error) {
	spec := t.spec
	spec.Mounts = nil
	if env.Cwd != "" {
		switch {
		case t.writeMount && t.risk == secdomain.RiskWriteFS:
			spec.Mounts = []wasmdomain.Mount{{HostPath: env.Cwd, GuestPath: "/workspace", ReadOnly: false}}
		case t.readOnlyMount:
			spec.Mounts = []wasmdomain.Mount{{HostPath: env.Cwd, GuestPath: "/workspace", ReadOnly: true}}
		}
	}

	out, err := t.rt.Execute(ctx, spec, wasmdomain.Invocation{
		Input: input,
		Env: map[string]string{
			"UMBRAL_TOOL": t.name,
		},
	})
	if err != nil {
		// Even WASM errors come from untrusted plugin code -> taint the turn (REQ-SEC-006).
		return domain.Result{}, domain.Taint(fmt.Errorf("%s: %w (stderr: %s)", t.name, err, strings.TrimSpace(string(out.Stderr))))
	}
	text := strings.TrimSpace(string(out.Stdout))
	if text == "" && len(out.Stderr) > 0 {
		text = strings.TrimSpace(string(out.Stderr))
	}
	// REQ-WSM-003: every WASM tool output is untrusted (Tainted: true).
	return domain.Result{
		Text:    text,
		Summary: fmt.Sprintf("%s (%d bytes)", t.name, len(out.Stdout)),
		Tainted: true,
	}, nil
}

// LimitsFromManifest builds wasmdomain.Limits from optional manifest fields.
func LimitsFromManifest(maxPages uint32, timeoutMs int) wasmdomain.Limits {
	l := wasmdomain.Limits{MaxMemoryPages: maxPages}
	if timeoutMs > 0 {
		l.Timeout = time.Duration(timeoutMs) * time.Millisecond
	}
	return l
}
