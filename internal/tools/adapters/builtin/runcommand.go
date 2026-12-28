package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	sessionsports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

const (
	sandboxModeAuto = "auto"
	sandboxModeOn   = "on"
	sandboxModeOff  = "off"
)

// run_command's limits: how long a command may run unless it asks for less or more, and how
// much of its output goes back to the model — the tail, where errors are.
const (
	runDefaultTimeout = 120 * time.Second
	runMaxTimeout     = 600
	runMaxOutput      = 64 << 10
)

// runCommand is run_command: one command line in the thread's own PTY, recorded as a block
// with origin agent (REQ-AGT-003). The terminal is the sessions module's; without one the
// tool runs nothing.
type runCommand struct {
	term    sessionsports.AgentTerminal
	sandbox ports.SandboxRunner
	remote  ports.TargetExecutor
}

type runInput struct {
	Command        string `json:"command"`
	Cwd            string `json:"cwd"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	Sandbox        string `json:"sandbox"`
}

func (runCommand) Spec() domain.Spec {
	return domain.Spec{
		Name: "run_command",
		Description: "Run one shell command line in this thread's terminal and return its exit code and output " +
			"(the last 64 KiB). The shell keeps its state between calls, the working directory included. " +
			"One line only: join steps with && or ;. Pass cwd to run inside an attached workspace folder. " +
			"Set sandbox=\"on\" to require kernel confinement on demand.",
		Risk: secdomain.RiskExec,
		InputSchema: object([]string{fCommand}, map[string]any{
			fCommand: nonEmpty("Single-line shell command with NO newline characters (join steps with && or ;). For multi-line bodies (e.g. gh pr create, git commit), pipe printf 'line1\\nline2\\n' into --body-file - / -F - or write a file with write_file first and pass --body-file / -F."),
			"cwd":    str("Optional working directory to execute the command in (e.g., an attached workspace repository folder)."),
			"timeout_seconds": map[string]any{
				kType: tInteger, kMinimum: 1, kMaximum: runMaxTimeout,
				kDescription: "Stop the command after this many seconds; 120 by default.",
			},
			"sandbox": map[string]any{
				kType: tString, kEnum: []any{sandboxModeAuto, sandboxModeOn, sandboxModeOff},
				kDescription: "On-demand confinement: auto (default; escalates when turn is tainted), on (require kernel sandbox, fail-closed), or off.",
			},
		}),
	}
}

func effectiveRunCwd(env domain.Env, requested string) (string, error) {
	req := strings.TrimSpace(requested)
	if env.IsRemote() {
		if strings.ContainsAny(req, "\r\n\x00") {
			return "", fmt.Errorf("%w: cwd contains control characters", domain.ErrInvalidInput)
		}
		return resolve(env, req), nil
	}
	if req == "" {
		return realPath(env.Cwd), nil
	}
	if strings.ContainsAny(req, "\r\n\x00") {
		return "", fmt.Errorf("%w: cwd contains control characters", domain.ErrInvalidInput)
	}
	p := req
	if !filepath.IsAbs(p) {
		p = filepath.Join(env.Cwd, p)
	}
	res, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("%w: cwd %q does not exist", domain.ErrInvalidInput, requested)
	}
	info, err := os.Stat(res)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%w: cwd %q is not a directory", domain.ErrInvalidInput, requested)
	}
	return filepath.Clean(res), nil
}

func wrapCommandWithCwd(cwd, cmd string) string {
	if runtime.GOOS == "windows" {
		quoted := strings.ReplaceAll(cwd, "'", "''")
		return fmt.Sprintf("Set-Location -LiteralPath '%s'; %s", quoted, cmd)
	}
	quoted := "'" + strings.ReplaceAll(cwd, "'", `'\''`) + "'"
	return fmt.Sprintf("cd -- %s && %s", quoted, cmd)
}

func (runCommand) Action(env domain.Env, input json.RawMessage) (secdomain.Action, error) {
	var in runInput
	if err := decode(input, &in); err != nil {
		return secdomain.Action{}, err
	}
	cwd, err := effectiveRunCwd(env, in.Cwd)
	if err != nil {
		return secdomain.Action{}, err
	}
	return secdomain.Action{
		ThreadID: env.ThreadID, Tool: "run_command", Risk: secdomain.RiskExec, Target: in.Command,
		Cwd: cwd, WriteRoot: realPath(env.WriteRoot), WriteRoots: realPaths(env.WriteRoots),
	}, nil
}

func (runCommand) Summary(input json.RawMessage) string {
	var in runInput
	_ = json.Unmarshal(input, &in)
	return in.Command
}

func (r runCommand) Run(ctx context.Context, env domain.Env, input json.RawMessage) (domain.Result, error) {
	var in runInput
	if err := decode(input, &in); err != nil {
		return domain.Result{}, err
	}
	cwd, err := effectiveRunCwd(env, in.Cwd)
	if err != nil {
		return domain.Result{}, err
	}
	mode := strings.TrimSpace(in.Sandbox)
	if mode == "" {
		mode = sandboxModeAuto
	}
	if env.IsRemote() {
		if mode == sandboxModeOn {
			return domain.Result{}, errors.New("run_command: sandbox=\"on\" requires local OS confinement and is unavailable on remote SSH targets")
		}
		if r.remote == nil {
			return domain.Result{}, errors.New("run_command: remote SSH target executor is not configured")
		}
		timeoutS := int(runDefaultTimeout.Seconds())
		if in.TimeoutSeconds > 0 {
			timeoutS = in.TimeoutSeconds
		}
		res, err := r.remote.RunCommand(ctx, env.ExecutionTarget, cwd, in.Command, timeoutS)
		if err != nil {
			return domain.Result{}, domain.Taint(err)
		}
		text := fmt.Sprintf("[remote %s] exit %d\n%s", env.ExecutionTarget, res.ExitCode, res.Output)
		if res.Truncated {
			text += "\n[output truncated]"
		}
		return domain.Result{
			Summary: fmt.Sprintf("[%s] exit %d: %s", env.ExecutionTarget, res.ExitCode, in.Command),
			Text:    text,
			Tainted: true,
		}, nil
	}
	// On-demand sandbox ("on") fails closed if unavailable (REQ-SBX-010).
	// Auto mode escalates tainted turns to kernel confinement where available (REQ-SBX-011).
	if mode == sandboxModeOn || (mode == sandboxModeAuto && env.Tainted && r.sandbox != nil && r.sandbox.CanConfineKernel()) {
		if r.sandbox == nil || !r.sandbox.CanConfineKernel() {
			return domain.Result{}, errors.New("run_command: sandbox=\"on\" was requested, but kernel confinement is unavailable on this host")
		}
		timeoutS := int(runDefaultTimeout.Seconds())
		if in.TimeoutSeconds > 0 {
			timeoutS = in.TimeoutSeconds
		}
		res, err := r.sandbox.RunSandboxed(ctx, ports.SandboxRunRequest{
			Command:        in.Command,
			WorkDir:        cwd,
			Isolation:      isolationKernel,
			Ephemeral:      false,
			TimeoutSeconds: timeoutS,
		})
		if err != nil {
			return domain.Result{}, err
		}
		return formatSandboxedResult(res, isolationKernel), nil
	}
	if r.term == nil {
		return domain.Result{}, errors.New("run_command has no terminal in this daemon")
	}
	if env.ThreadID == "" {
		return domain.Result{}, fmt.Errorf("%w: run_command runs in a thread's terminal and this call has no thread", domain.ErrInvalidEnv)
	}
	timeout := runDefaultTimeout
	if in.TimeoutSeconds > 0 {
		timeout = time.Duration(in.TimeoutSeconds) * time.Second
	}
	runCtx, cancel := context.WithTimeout(fullAuto(ctx, env), timeout)
	defer cancel()

	cmdLine := in.Command
	if strings.TrimSpace(in.Cwd) != "" {
		cmdLine = wrapCommandWithCwd(cwd, in.Command)
	}
	run, err := r.term.RunForThread(runCtx, env.ThreadID, cwd, cmdLine)
	timedOut := err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded)
	if err != nil && !timedOut {
		if errors.Is(err, sessdomain.ErrValidation) && strings.ContainsAny(in.Command, "\r\n") {
			return domain.Result{}, fmt.Errorf("%w — retry on ONE line without literal newlines: e.g. pipe printf 'line1\\nline2\\n' into `gh pr create --base <branch> --title '...' --body-file -` or `git commit -F -`, or write a temp file with write_file first", err)
		}
		return domain.Result{}, err
	}

	var text strings.Builder
	output := run.Output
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
	var summary string
	switch {
	case timedOut:
		summary = fmt.Sprintf("stopped after %v", timeout)
		fmt.Fprintf(&text, "[stopped: the command ran longer than %v]\n", timeout)
	case run.Block.ExitCode != nil:
		summary = fmt.Sprintf("exit %d", *run.Block.ExitCode)
		fmt.Fprintf(&text, "[exit %d]\n", *run.Block.ExitCode)
	default:
		summary = "ended without an exit code"
		fmt.Fprintf(&text, "[the command ended without an exit code: %s]\n", run.Block.State)
	}
	return domain.Result{Summary: summary, Text: text.String(), BlockID: run.Block.ID}, nil
}

// fullAuto tells the terminal that the turn making this call decides under `full-auto`, so
// the command's shell is the confined one where a sandbox enforces (REQ-SBX-006).
func fullAuto(ctx context.Context, env domain.Env) context.Context {
	if env.FullAuto {
		return sessdomain.WithFullAuto(ctx)
	}
	return ctx
}
