package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

const (
	toolSandboxRun       = "sandbox_run"
	isolationKernel      = "kernel"
	isolationVM          = "vm"
	sandboxDefaultTimeS  = 60
	sandboxMaxTimeoutSec = 300
)

// sandboxRun is the ephemeral isolated execution tool (`sandbox_run`, REQ-SBX-010, REQ-SBX-013).
// It runs a shell command inside either the OS kernel sandbox (`isolation="kernel"`) or an
// ephemeral QEMU MicroVM (`isolation="vm"`), failing closed if the requested isolation level is
// unavailable on this machine.
type sandboxRun struct {
	runner ports.SandboxRunner
}

type sandboxRunInput struct {
	Command        string `json:"command"`
	Isolation      string `json:"isolation"`
	Ephemeral      *bool  `json:"ephemeral"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

func (sandboxRun) Spec() domain.Spec {
	return domain.Spec{
		Name: toolSandboxRun,
		Description: "Run a shell command inside a confined sandbox with network disabled. " +
			"Supports isolation=\"kernel\" (Landlock+seccomp / Seatbelt / Windows Job Object, default) " +
			"and isolation=\"vm\" (ephemeral QEMU MicroVM when [sandbox.qemu] is configured). " +
			"Fails closed if the requested isolation cannot be enforced.",
		Risk: secdomain.RiskExec,
		InputSchema: object([]string{fCommand}, map[string]any{
			fCommand: nonEmpty("The shell command to execute inside the sandbox."),
			"isolation": map[string]any{
				kType: tString, kEnum: []any{isolationKernel, isolationVM},
				kDescription: "Confinement backend: kernel (default) or vm (QEMU MicroVM).",
			},
			"ephemeral": map[string]any{
				kType:        tBoolean,
				kDescription: "Run in a fresh empty temporary directory (true by default) instead of scoping to the thread's cwd.",
			},
			"timeout_seconds": map[string]any{
				kType: tInteger, kMinimum: 1, kMaximum: sandboxMaxTimeoutSec,
				kDescription: "Maximum execution time in seconds (default 60, max 300).",
			},
		}),
	}
}

func (sandboxRun) Action(env domain.Env, input json.RawMessage) (secdomain.Action, error) {
	var in sandboxRunInput
	if err := decode(input, &in); err != nil {
		return secdomain.Action{}, err
	}
	return secdomain.Action{
		ThreadID: env.ThreadID, Tool: toolSandboxRun, Risk: secdomain.RiskExec,
		Target: in.Command, Cwd: realPath(env.Cwd), WriteRoot: realPath(env.WriteRoot),
	}, nil
}

func (sandboxRun) Summary(input json.RawMessage) string {
	var in sandboxRunInput
	_ = json.Unmarshal(input, &in)
	iso := strings.TrimSpace(in.Isolation)
	if iso == "" {
		iso = isolationKernel
	}
	return fmt.Sprintf("sandbox_run(%s): %s", iso, in.Command)
}

func (s sandboxRun) Run(ctx context.Context, env domain.Env, input json.RawMessage) (domain.Result, error) {
	var in sandboxRunInput
	if err := decode(input, &in); err != nil {
		return domain.Result{}, err
	}
	iso := strings.TrimSpace(in.Isolation)
	if iso == "" {
		iso = isolationKernel
	}
	if s.runner == nil {
		return domain.Result{}, fmt.Errorf("%s: sandbox runner is not configured in this daemon", toolSandboxRun)
	}
	switch iso {
	case isolationKernel:
		if !s.runner.CanConfineKernel() {
			return domain.Result{}, errors.New("sandbox_run: kernel confinement is unavailable on this host")
		}
	case isolationVM:
		if !s.runner.CanConfineVM() {
			return domain.Result{}, errors.New("sandbox_run: QEMU MicroVM isolation is not configured or unavailable on this host")
		}
	default:
		return domain.Result{}, fmt.Errorf("%w: unknown isolation %q", domain.ErrInvalidInput, iso)
	}

	ephemeral := true
	if in.Ephemeral != nil {
		ephemeral = *in.Ephemeral
	}
	timeoutS := sandboxDefaultTimeS
	if in.TimeoutSeconds > 0 {
		timeoutS = in.TimeoutSeconds
	}
	res, err := s.runner.RunSandboxed(ctx, ports.SandboxRunRequest{
		Command:        in.Command,
		WorkDir:        env.Cwd,
		Isolation:      iso,
		AllowNetwork:   false,
		Ephemeral:      ephemeral,
		TimeoutSeconds: timeoutS,
	})
	if err != nil {
		return domain.Result{}, err
	}
	return formatSandboxedResult(res, iso), nil
}

func formatSandboxedResult(res ports.SandboxRunResult, isolation string) domain.Result {
	var text strings.Builder
	output := res.Output
	if len(output) > runMaxOutput {
		cut := len(output) - runMaxOutput
		for cut < len(output) && !utf8.RuneStart(output[cut]) {
			cut++
		}
		fmt.Fprintf(&text, "[the first %d bytes of output are not shown]\n", cut)
		output = output[cut:]
	}
	text.WriteString(output)
	if output != "" && !strings.HasSuffix(output, "\n") {
		text.WriteString("\n")
	}
	mech := res.Mechanism
	if mech == "" {
		mech = isolation
	}
	summary := fmt.Sprintf("exit %d [sandbox:%s]", res.ExitCode, mech)
	fmt.Fprintf(&text, "[sandbox: %s · isolation=%s · exit %d]\n", mech, isolation, res.ExitCode)
	return domain.Result{Summary: summary, Text: text.String()}
}
