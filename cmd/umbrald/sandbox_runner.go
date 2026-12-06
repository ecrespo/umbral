package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	sandboxdomain "github.com/ecrespo/umbral/internal/sandbox/domain"
	sandboxports "github.com/ecrespo/umbral/internal/sandbox/ports"
	toolsports "github.com/ecrespo/umbral/internal/tools/ports"
)

// vmSandboxRunner is satisfied by the optional cross-OS QEMU MicroVM adapter (T-SBX-03).
type vmSandboxRunner interface {
	Available() bool
	Mechanism() string
	Run(ctx context.Context, workDir, command string, timeout time.Duration) (exitCode int, output string, err error)
}

// daemonSandboxRunner implements toolsports.SandboxRunner for on-demand confinement
// (`run_command` sandbox="on", taint-triggered escalation, and `sandbox_run`, REQ-SBX-010..013).
type daemonSandboxRunner struct {
	confiner   acpConfiner
	sandbox    sandboxports.Sandbox
	runtimeDir string
	vm         vmSandboxRunner
}

func newDaemonSandboxRunner(sb sandboxports.Sandbox, confiner acpConfiner, runtimeDir string, vm vmSandboxRunner) toolsports.SandboxRunner {
	return &daemonSandboxRunner{
		confiner:   confiner,
		sandbox:    sb,
		runtimeDir: runtimeDir,
		vm:         vm,
	}
}

func (r *daemonSandboxRunner) CanConfineKernel() bool {
	return r.sandbox != nil && r.sandbox.Status().Enforcing()
}

func (r *daemonSandboxRunner) CanConfineVM() bool {
	return r.vm != nil && r.vm.Available()
}

func (r *daemonSandboxRunner) RunSandboxed(ctx context.Context, req toolsports.SandboxRunRequest) (toolsports.SandboxRunResult, error) {
	timeout := 60 * time.Second
	if req.TimeoutSeconds > 0 {
		timeout = time.Duration(req.TimeoutSeconds) * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Create an ephemeral workspace directory when requested (or when WorkDir is empty).
	workDir := resolved(req.WorkDir)
	var cleanupDir string
	if req.Ephemeral || workDir == "" {
		tmp, err := os.MkdirTemp("", "umbral-sandbox-*")
		if err != nil {
			return toolsports.SandboxRunResult{}, fmt.Errorf("sandbox_run: create ephemeral dir: %w", err)
		}
		cleanupDir = tmp
		workDir = resolved(tmp)
		defer func() { _ = os.RemoveAll(cleanupDir) }()
	}

	if req.Isolation == "vm" {
		if !r.CanConfineVM() {
			return toolsports.SandboxRunResult{}, errors.New("sandbox_run: QEMU MicroVM isolation is unavailable")
		}
		code, out, err := r.vm.Run(runCtx, workDir, req.Command, timeout)
		if err != nil {
			return toolsports.SandboxRunResult{}, err
		}
		return toolsports.SandboxRunResult{
			ExitCode:  code,
			Output:    out,
			Mechanism: r.vm.Mechanism(),
			Confined:  true,
		}, nil
	}

	if !r.CanConfineKernel() {
		return toolsports.SandboxRunResult{}, errors.New("sandbox_run: kernel confinement is unavailable on this host")
	}

	// Build a confined isolation root for temporary files and a strict AgentProfile.
	isoBase := filepath.Join(r.runtimeDir, "sandbox-runs")
	if err := os.MkdirAll(isoBase, 0o700); err != nil {
		return toolsports.SandboxRunResult{}, fmt.Errorf("sandbox_run: mkdir isolation root: %w", err)
	}
	isoRoot, err := os.MkdirTemp(isoBase, "run-*")
	if err != nil {
		return toolsports.SandboxRunResult{}, fmt.Errorf("sandbox_run: create isolation root: %w", err)
	}
	defer func() { _ = os.RemoveAll(isoRoot) }()
	isoTmp := filepath.Join(isoRoot, "tmp")
	if err := os.MkdirAll(isoTmp, 0o700); err != nil {
		return toolsports.SandboxRunResult{}, fmt.Errorf("sandbox_run: create tmp: %w", err)
	}

	agent := sandboxdomain.Agent{
		WorkDir:     workDir,
		OwnWorktree: filepath.Dir(filepath.Dir(workDir)) == r.confiner.worktrees,
		Root:        resolved(isoRoot),
		Extra:       r.confiner.extra,
		Protected:   r.confiner.protected,
	}
	agent, err = r.confiner.withGit(agent)
	if err != nil {
		return toolsports.SandboxRunResult{}, err
	}
	profile, err := sandboxdomain.AgentProfile(agent)
	if err != nil {
		return toolsports.SandboxRunResult{}, err
	}
	st := r.sandbox.Status()
	if !req.AllowNetwork && st.Network {
		// Empty Net disables all network sockets on kernels that support network confinement.
		profile.Net = &sandboxdomain.Net{}
	}

	shellArgv := sandboxShellArgv(req.Command)
	wrapped, err := r.sandbox.Command(profile, shellArgv)
	if err != nil {
		return toolsports.SandboxRunResult{}, err
	}
	if len(wrapped) == 0 {
		return toolsports.SandboxRunResult{}, errors.New("sandbox_run: empty confined argv")
	}

	cmd := exec.CommandContext(runCtx, wrapped[0], wrapped[1:]...) // #nosec G204 -- user/agent command confined by sandbox profile
	cmd.Dir = workDir
	cmd.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + resolved(isoRoot),
		"TMPDIR=" + resolved(isoTmp),
		"TEMP=" + resolved(isoTmp),
		"TMP=" + resolved(isoTmp),
	}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf

	runErr := cmd.Run()
	exitCode := 0
	if runErr != nil {
		var ee *exec.ExitError
		if errors.As(runErr, &ee) {
			exitCode = ee.ExitCode()
		} else if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
			exitCode = 124
			fmt.Fprintf(&buf, "\n[stopped: timed out after %v]\n", timeout)
		} else {
			return toolsports.SandboxRunResult{}, fmt.Errorf("sandbox_run: %w", runErr)
		}
	}

	return toolsports.SandboxRunResult{
		ExitCode:  exitCode,
		Output:    buf.String(),
		Mechanism: st.Mechanism,
		Confined:  true,
	}, nil
}

func sandboxShellArgv(command string) []string {
	if runtime.GOOS == "windows" {
		return []string{"cmd.exe", "/C", command}
	}
	return []string{"/bin/sh", "-c", command}
}
