package wasmtools

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/adapters/registry"
	"github.com/ecrespo/umbral/internal/tools/domain"
	wasmdomain "github.com/ecrespo/umbral/internal/wasm/domain"
)

type fakeWASMRuntime struct {
	lastSpec wasmdomain.ModuleSpec
	out      wasmdomain.Output
	err      error
}

func (f *fakeWASMRuntime) Execute(_ context.Context, spec wasmdomain.ModuleSpec, _ wasmdomain.Invocation) (wasmdomain.Output, error) {
	f.lastSpec = spec
	return f.out, f.err
}

// TestWASMToolsRegisterWithPolicyAndPropagateTaint_REQ_WSM_003 verifies REQ-WSM-003:
// 1. Tools register under `wasm_<plugin>_<tool>` with default ReadOnly risk.
// 2. Exec/Network risks and ungranted WriteFS are strictly refused.
// 3. WriteFS tools are mediated by security.Decide() (denied in ask mode, asked in normal mode).
// 4. Every WASM tool invocation ALWAYS returns Tainted: true (REQ-SEC-006).
func TestWASMToolsRegisterWithPolicyAndPropagateTaint_REQ_WSM_003(t *testing.T) {
	ctx := t.Context()
	bytes := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}
	digest := wasmdomain.Digest(bytes)
	rt := &fakeWASMRuntime{out: wasmdomain.Output{Stdout: []byte(`{"result":"ok"}`)}}

	// Forbidden risks MUST be refused.
	if _, err := NewTool(ToolConfig{
		PluginName: "demo", ToolName: "exec", WASMBytes: bytes, ExpectedSHA256: digest, Risk: secdomain.RiskExec, Runtime: rt,
	}); !errors.Is(err, wasmdomain.ErrValidation) {
		t.Fatalf("expected ErrValidation for RiskExec WASM tool, got %v", err)
	}
	if _, err := NewTool(ToolConfig{
		PluginName: "demo", ToolName: "net", WASMBytes: bytes, ExpectedSHA256: digest, Risk: secdomain.RiskNetwork, Runtime: rt,
	}); !errors.Is(err, wasmdomain.ErrValidation) {
		t.Fatalf("expected ErrValidation for RiskNetwork WASM tool, got %v", err)
	}

	// ReadOnly WASM tool.
	roTool, err := NewTool(ToolConfig{
		PluginName: "linter", ToolName: "check", WASMBytes: bytes, ExpectedSHA256: digest,
		ReadOnlyMount: true, Runtime: rt,
	})
	if err != nil {
		t.Fatalf("NewTool ReadOnly: %v", err)
	}
	if roTool.Spec().Name != "wasm_linter_check" || roTool.Spec().Risk != secdomain.RiskReadOnly {
		t.Fatalf("unexpected ReadOnly spec: %+v", roTool.Spec())
	}

	// WriteFS WASM tool (requires explicit WriteMount).
	rwTool, err := NewTool(ToolConfig{
		PluginName: "fmt", ToolName: "apply", WASMBytes: bytes, ExpectedSHA256: digest,
		Risk: secdomain.RiskWriteFS, WriteMount: true, Runtime: rt,
	})
	if err != nil {
		t.Fatalf("NewTool WriteFS: %v", err)
	}

	reg, err := registry.New(roTool, rwTool)
	if err != nil {
		t.Fatalf("registry.New: %v", err)
	}

	repoDir := t.TempDir()
	env := domain.Env{ThreadID: "thr_1", Cwd: repoDir, WriteRoot: repoDir}
	pol := secdomain.Policy{}

	// Verify policy mediation on WriteFS tool: denied in ask, asks in normal!
	rwCall := domain.Call{Tool: "wasm_fmt_apply", Input: json.RawMessage(`{}`)}
	rwAct, err := reg.Action(env, rwCall)
	if err != nil {
		t.Fatalf("Action rw: %v", err)
	}
	if d := pol.Decide(rwAct, secdomain.ModeAsk, nil, false); d.Verdict != secdomain.VerdictDeny {
		t.Fatalf("expected WriteFS WASM tool denied in ask mode, got %+v", d)
	}
	if d := pol.Decide(rwAct, secdomain.ModeNormal, nil, false); d.Verdict != secdomain.VerdictAsk {
		t.Fatalf("expected WriteFS WASM tool to ask in normal mode, got %+v", d)
	}

	// Invoke ReadOnly tool under allow grant -> MUST return Tainted: true AND ReadOnly mount!
	roCall := domain.Call{Tool: "wasm_linter_check", Input: json.RawMessage(`{"file":"a.go"}`)}
	roAct, err := reg.Action(env, roCall)
	if err != nil {
		t.Fatalf("Action ro: %v", err)
	}
	roDec := pol.Decide(roAct, secdomain.ModeAsk, nil, false)
	res, err := reg.Invoke(ctx, env, roCall, domain.Grant{Action: roAct, Decision: roDec})
	if err != nil {
		t.Fatalf("Invoke ro: %v", err)
	}
	if !res.Tainted {
		t.Fatalf("expected WASM tool result to ALWAYS be Tainted=true (REQ-WSM-003)")
	}
	if len(rt.lastSpec.Mounts) != 1 || !rt.lastSpec.Mounts[0].ReadOnly {
		t.Fatalf("expected single ReadOnly workspace mount, got %+v", rt.lastSpec.Mounts)
	}
}
