package builtin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

type fakeSandboxRunner struct {
	kernelOK bool
	vmOK     bool
	calls    []ports.SandboxRunRequest
	result   ports.SandboxRunResult
	err      error
}

func (f *fakeSandboxRunner) CanConfineKernel() bool { return f.kernelOK }
func (f *fakeSandboxRunner) CanConfineVM() bool     { return f.vmOK }
func (f *fakeSandboxRunner) RunSandboxed(_ context.Context, req ports.SandboxRunRequest) (ports.SandboxRunResult, error) {
	f.calls = append(f.calls, req)
	if f.err != nil {
		return ports.SandboxRunResult{}, f.err
	}
	return f.result, nil
}

type fakePTYTerminal struct {
	calls int
}

func (f *fakePTYTerminal) RunForThread(_ context.Context, _, _, _ string) (sessdomain.AgentRun, error) {
	f.calls++
	code := 0
	return sessdomain.AgentRun{
		Output: "pty-output",
		Block:  sessdomain.Block{ExitCode: &code, State: sessdomain.BlockFinished},
	}, nil
}

// TestOnDemandSandboxAndTaintEscalation_REQ_SBX_010 verifies:
//   - run_command with sandbox="on" runs through SandboxRunner when available and fails closed
//     (never falling back to unconfined PTY) when unavailable;
//   - sandbox_run runs ephemerally with kernel or vm isolation and fails closed when unavailable.
func TestOnDemandSandboxAndTaintEscalation_REQ_SBX_010(t *testing.T) {
	workDir := t.TempDir()
	env := domain.Env{ThreadID: "thr_1", Cwd: workDir, WriteRoot: workDir}

	// 1. Fail-closed when sandbox="on" and kernel confinement is unavailable.
	pty := &fakePTYTerminal{}
	unavail := &fakeSandboxRunner{kernelOK: false, vmOK: false}
	rc := runCommand{term: pty, sandbox: unavail}
	if _, err := rc.Run(context.Background(), env, json.RawMessage(`{"command":"echo hi","sandbox":"on"}`)); err == nil {
		t.Fatal("expected fail-closed error for sandbox=on when unavailable")
	}
	if pty.calls != 0 {
		t.Fatalf("PTY was called %d times on fail-closed sandbox=on", pty.calls)
	}

	// 2. Succeeds confined when available and never touches unconfined PTY.
	avail := &fakeSandboxRunner{
		kernelOK: true,
		vmOK:     true,
		result:   ports.SandboxRunResult{ExitCode: 0, Output: "confined-ok", Mechanism: "landlock", Confined: true},
	}
	rc = runCommand{term: pty, sandbox: avail}
	res, err := rc.Run(context.Background(), env, json.RawMessage(`{"command":"echo hi","sandbox":"on"}`))
	if err != nil {
		t.Fatalf("run_command sandbox=on: %v", err)
	}
	if pty.calls != 0 || len(avail.calls) != 1 || !strings.Contains(res.Summary, "sandbox:landlock") {
		t.Fatalf("unexpected run_command result: res=%+v ptyCalls=%d sbxCalls=%d", res, pty.calls, len(avail.calls))
	}

	// 3. sandbox_run defaults to ephemeral kernel isolation and fails closed for unavailable vm.
	srUnavail := sandboxRun{runner: &fakeSandboxRunner{kernelOK: true, vmOK: false}}
	if _, err := srUnavail.Run(context.Background(), env, json.RawMessage(`{"command":"id","isolation":"vm"}`)); err == nil {
		t.Fatal("expected fail-closed error when isolation=vm is unavailable")
	}

	sr := sandboxRun{runner: avail}
	sres, err := sr.Run(context.Background(), env, json.RawMessage(`{"command":"id"}`))
	if err != nil {
		t.Fatalf("sandbox_run: %v", err)
	}
	if len(avail.calls) != 2 || !avail.calls[1].Ephemeral || avail.calls[1].Isolation != "kernel" {
		t.Fatalf("sandbox_run request = %+v", avail.calls[1])
	}
	if !strings.Contains(sres.Text, "confined-ok") || !strings.Contains(sres.Summary, "sandbox:landlock") {
		t.Fatalf("sandbox_run output = %+v", sres)
	}
}

// TestTaintedTurnEscalatesRunCommandToSandbox_REQ_SBX_011 verifies an untainted turn in auto
// mode uses the thread PTY normally, while a tainted turn automatically escalates run_command
// to kernel confinement and discloses the mechanism.
func TestTaintedTurnEscalatesRunCommandToSandbox_REQ_SBX_011(t *testing.T) {
	workDir := t.TempDir()
	pty := &fakePTYTerminal{}
	sbx := &fakeSandboxRunner{
		kernelOK: true,
		result:   ports.SandboxRunResult{ExitCode: 0, Output: "tainted-sandboxed", Mechanism: "landlock", Confined: true},
	}
	rc := runCommand{term: pty, sandbox: sbx}

	// Untainted turn -> normal PTY execution.
	cleanEnv := domain.Env{ThreadID: "thr_1", Cwd: workDir, WriteRoot: workDir, Tainted: false}
	res1, err := rc.Run(context.Background(), cleanEnv, json.RawMessage(`{"command":"pwd"}`))
	if err != nil {
		t.Fatalf("untainted run_command: %v", err)
	}
	if pty.calls != 1 || len(sbx.calls) != 0 || !strings.Contains(res1.Text, "pty-output") {
		t.Fatalf("untainted turn did not use PTY: pty=%d sbx=%d res=%+v", pty.calls, len(sbx.calls), res1)
	}

	// Tainted turn -> automatic escalation to kernel sandbox!
	taintedEnv := domain.Env{ThreadID: "thr_1", Cwd: workDir, WriteRoot: workDir, Tainted: true}
	res2, err := rc.Run(context.Background(), taintedEnv, json.RawMessage(`{"command":"pwd"}`))
	if err != nil {
		t.Fatalf("tainted run_command: %v", err)
	}
	if pty.calls != 1 || len(sbx.calls) != 1 || !strings.Contains(res2.Summary, "sandbox:landlock") {
		t.Fatalf("tainted turn did not escalate to sandbox: pty=%d sbx=%d res=%+v", pty.calls, len(sbx.calls), res2)
	}
}
