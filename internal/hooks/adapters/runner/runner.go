// Package runner executes declarative lifecycle hook handlers (`command`, `prompt`, `wasm`)
// enforcing the JSON stdin/stdout contract, deterministic exit 0/2 semantics, bounded
// timeouts, 64 KiB output caps, scrubbed environment variables, fail_mode handling, and
// security.Redactor scrubbing (DD-039, REQ-HOK-002, REQ-HOK-003, REQ-HOK-006).
package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/hooks/domain"
	"github.com/ecrespo/umbral/internal/hooks/ports"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// PromptRequest is sent to the configured multi-provider LLM router for `type = "prompt"` hooks
// (REQ-HOK-003, REQ-AGP-002).
type PromptRequest struct {
	Model      string
	ModelClass string
	LocalOnly  bool
	System     string
	UserPrompt string
}

// PromptEvaluator evaluates a prompt hook through Umbral's model gateway (honoring
// `local_only`, `router.offline`, and `egress_log`).
type PromptEvaluator interface {
	Evaluate(ctx context.Context, req PromptRequest) (string, error)
}

// WasmExecutor invokes a registered wazero WASM plugin for `type = "wasm"` hooks (REQ-HOK-003).
type WasmExecutor interface {
	RunPlugin(ctx context.Context, pluginName string, inputJSON []byte) (stdout, stderr string, exitCode int, err error)
}

// Config configures the hook execution engine.
type Config struct {
	Prompt      PromptEvaluator
	Wasm        WasmExecutor
	Redact      func(string) string
	SandboxWrap func(ctx context.Context, cmd *exec.Cmd, cwd string) error
	Now         func() time.Time
}

// Engine implements ports.Runner.
type Engine struct {
	cfg Config
}

var _ ports.Runner = (*Engine)(nil)

// New constructs a hook execution engine with default redaction and clock.
func New(cfg Config) *Engine {
	if cfg.Redact == nil {
		redactor := secdomain.BuiltinRules().Redactor()
		cfg.Redact = func(s string) string { return redactor.Redact(s).Text }
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Engine{cfg: cfg}
}

// Execute runs a single declarative hook handler within its configured timeout and output bounds.
func (e *Engine) Execute(ctx context.Context, h domain.Hook, payload domain.Payload) (domain.ExecResult, error) {
	start := e.cfg.Now()
	timeout := time.Duration(h.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = time.Duration(domain.DefaultTimeoutMs) * time.Millisecond
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Scrub all payload text fields before sending on stdin or to a prompt hook (REQ-HOK-006).
	cleanPayload := e.redactPayload(payload)
	if cleanPayload.SchemaVersion == 0 {
		cleanPayload.SchemaVersion = domain.SchemaVersion
	}
	if cleanPayload.Event == "" {
		cleanPayload.Event = h.Event
	}
	if cleanPayload.TimestampMs == 0 {
		cleanPayload.TimestampMs = start.UnixMilli()
	}
	stdinBytes, err := json.Marshal(cleanPayload)
	if err != nil {
		return e.applyError(h, start, fmt.Errorf("marshal hook payload: %w", err)), err
	}

	var res domain.ExecResult
	var execErr error
	switch h.HandlerType {
	case domain.HandlerCommand:
		res, execErr = e.runCommand(runCtx, h, cleanPayload, stdinBytes, start)
	case domain.HandlerPrompt:
		res, execErr = e.runPrompt(runCtx, h, stdinBytes, start)
	case domain.HandlerWasm:
		res, execErr = e.runWasm(runCtx, h, stdinBytes, start)
	default:
		execErr = fmt.Errorf("unsupported hook handler type %q", h.HandlerType)
		res = e.applyError(h, start, execErr)
	}
	return res, execErr
}

func (e *Engine) redactPayload(p domain.Payload) domain.Payload {
	r := e.cfg.Redact
	p.ToolOutput = r(p.ToolOutput)
	p.UserPrompt = r(p.UserPrompt)
	p.Reason = r(p.Reason)
	if len(p.ToolInput) > 0 {
		redacted := r(string(p.ToolInput))
		if json.Valid([]byte(redacted)) {
			p.ToolInput = json.RawMessage(redacted)
		}
	}
	return p
}

func (e *Engine) runCommand(ctx context.Context, h domain.Hook, payload domain.Payload, stdinBytes []byte, start time.Time) (domain.ExecResult, error) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd.exe", "/C", h.Command) //nolint:gosec // G204: trusted declarative hook command
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", h.Command) //nolint:gosec // G204: trusted declarative hook command
	}
	cwd := payload.WorktreePath
	if strings.TrimSpace(cwd) == "" {
		cwd = payload.Cwd
	}
	if strings.TrimSpace(cwd) == "" {
		cwd = h.RepoRoot
	}
	if strings.TrimSpace(cwd) != "" {
		cmd.Dir = cwd
	}
	cmd.Env = scrubbedHookEnv(h, payload)
	cmd.Stdin = bytes.NewReader(stdinBytes)
	stdoutBuf := &cappedBuffer{limit: domain.MaxOutputBytes}
	stderrBuf := &cappedBuffer{limit: domain.MaxOutputBytes}
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	if e.cfg.SandboxWrap != nil {
		if err := e.cfg.SandboxWrap(ctx, cmd, cwd); err != nil {
			return e.applyError(h, start, err), err
		}
	}

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return e.applyProcessOutcome(h, start, -1, stdoutBuf.String(), stderrBuf.String(), fmt.Errorf("hook timed out after %dms", h.TimeoutMs)), ctx.Err()
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			return e.applyProcessOutcome(h, start, -1, stdoutBuf.String(), stderrBuf.String(), err), err
		}
	}
	return e.applyProcessOutcome(h, start, exitCode, stdoutBuf.String(), stderrBuf.String(), nil), nil
}

func (e *Engine) runPrompt(ctx context.Context, h domain.Hook, stdinBytes []byte, start time.Time) (domain.ExecResult, error) {
	if e.cfg.Prompt == nil {
		err := errors.New("prompt hook evaluator is not configured")
		return e.applyError(h, start, err), err
	}
	sys := "You are an Umbral declarative lifecycle hook gate. " +
		"Evaluate the event JSON below against the policy instructions and reply ONLY with valid JSON: " +
		`{"decision":"allow"|"deny"|"block"|"ask","reason":"short reason","system_message":"optional note"}.`
	userPrompt := fmt.Sprintf("Policy instructions:\n%s\n\nEvent payload JSON:\n%s", h.PromptTemplate, string(stdinBytes))
	raw, err := e.cfg.Prompt.Evaluate(ctx, PromptRequest{
		Model:      h.Model,
		ModelClass: h.ModelClass,
		LocalOnly:  h.LocalOnly,
		System:     sys,
		UserPrompt: userPrompt,
	})
	if err != nil {
		return e.applyError(h, start, err), err
	}
	clean := stripCodeFence(strings.TrimSpace(raw))
	return e.applyProcessOutcome(h, start, 0, clean, "", nil), nil
}

func (e *Engine) runWasm(ctx context.Context, h domain.Hook, stdinBytes []byte, start time.Time) (domain.ExecResult, error) {
	if e.cfg.Wasm == nil {
		err := errors.New("wasm hook executor is not configured")
		return e.applyError(h, start, err), err
	}
	stdout, stderr, exitCode, err := e.cfg.Wasm.RunPlugin(ctx, h.WasmPlugin, stdinBytes)
	if err != nil {
		return e.applyProcessOutcome(h, start, exitCode, stdout, stderr, err), err
	}
	return e.applyProcessOutcome(h, start, exitCode, stdout, stderr, nil), nil
}

// applyProcessOutcome translates exit code, stdout JSON, stderr, and runner errors into
// REQ-HOK-002 / REQ-HOK-006 semantics with redaction applied to every string field.
func (e *Engine) applyProcessOutcome(h domain.Hook, start time.Time, exitCode int, stdout, stderr string, runErr error) domain.ExecResult {
	r := e.cfg.Redact
	stdoutRed := r(truncateBytes(stdout, domain.MaxOutputBytes))
	stderrRed := r(truncateBytes(stderr, domain.MaxOutputBytes))
	dur := e.cfg.Now().Sub(start).Milliseconds()

	res := domain.ExecResult{
		HookID:         h.ID,
		HookName:       h.Name,
		Event:          h.Event,
		ExitCode:       exitCode,
		DurationMs:     dur,
		StdoutRedacted: stdoutRed,
		StderrRedacted: stderrRed,
	}

	if runErr != nil {
		reason := r(runErr.Error())
		if h.FailMode == domain.FailClosed {
			res.Decision = domain.DecisionBlock
			res.Blocked = true
			res.Reason = reason
		} else {
			res.Decision = domain.DecisionAllow
			res.Blocked = false
			res.Reason = "hook failed (fail_mode=open): " + reason
		}
		return res
	}

	switch exitCode {
	case 0:
		var out domain.Output
		trimmed := strings.TrimSpace(stdoutRed)
		if trimmed != "" && json.Unmarshal([]byte(trimmed), &out) == nil {
			dec := out.Decision
			if dec == "" {
				dec = domain.DecisionAllow
			}
			res.Decision = dec
			res.Reason = r(strings.TrimSpace(out.Reason))
			res.SystemMessage = r(strings.TrimSpace(out.SystemMessage))
			if len(out.UpdatedInput) > 0 && json.Valid(out.UpdatedInput) {
				res.UpdatedInput = out.UpdatedInput
			}
			res.Blocked = dec == domain.DecisionDeny || dec == domain.DecisionBlock
		} else {
			res.Decision = domain.DecisionAllow
			res.Blocked = false
		}
	case 2:
		// Deterministic block/deny feeding sanitized stderr back as rejection reason (REQ-HOK-002).
		res.Decision = domain.DecisionBlock
		res.Blocked = true
		reason := strings.TrimSpace(stderrRed)
		if reason == "" {
			reason = fmt.Sprintf("blocked by hook %q (exit 2)", h.Name)
		}
		res.Reason = reason
	default:
		reason := fmt.Sprintf("hook %q exited with status %d", h.Name, exitCode)
		if msg := strings.TrimSpace(stderrRed); msg != "" {
			reason += ": " + msg
		}
		if h.FailMode == domain.FailClosed {
			res.Decision = domain.DecisionBlock
			res.Blocked = true
			res.Reason = reason
		} else {
			res.Decision = domain.DecisionAllow
			res.Blocked = false
			res.Reason = "non-blocking failure (fail_mode=open): " + reason
		}
	}
	return res
}

func (e *Engine) applyError(h domain.Hook, start time.Time, err error) domain.ExecResult {
	return e.applyProcessOutcome(h, start, -1, "", "", err)
}

var safeEnvKeys = map[string]bool{
	"PATH":       true,
	"HOME":       true,
	"USER":       true,
	"LOGNAME":    true,
	"TMPDIR":     true,
	"TEMP":       true,
	"TMP":        true,
	"LANG":       true,
	"LC_ALL":     true,
	"SHELL":      true,
	"SYSTEMROOT": true,
	"COMSPEC":    true,
	"PATHEXT":    true,
	"GOPATH":     true,
	"GOROOT":     true,
	"GOCACHE":    true,
	"GOMODCACHE": true,
	// Propagated only during Go unit test helper execution.
	"GO_WANT_HOOK_HELPER": true,
}

func scrubbedHookEnv(h domain.Hook, p domain.Payload) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(k)
		if safeEnvKeys[upper] || strings.HasPrefix(upper, "UMBRAL_HOOK_TEST_") {
			env = append(env, kv)
		}
	}
	env = append(env,
		"UMBRAL_HOOK_EVENT="+string(h.Event),
		"UMBRAL_HOOK_NAME="+h.Name,
		"UMBRAL_THREAD_ID="+p.ThreadID,
		"UMBRAL_AGENT_PROFILE="+p.AgentProfile,
		"UMBRAL_WORKTREE_PATH="+p.WorktreePath,
	)
	return env
}

type cappedBuffer struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	origLen := len(p)
	if c.limit <= 0 {
		return origLen, nil
	}
	rem := c.limit - c.buf.Len()
	if rem <= 0 {
		c.truncated = true
		return origLen, nil
	}
	if len(p) > rem {
		p = p[:rem]
		c.truncated = true
	}
	_, _ = c.buf.Write(p)
	return origLen, nil
}

func (c *cappedBuffer) String() string {
	return c.buf.String()
}

func truncateBytes(s string, limit int) string {
	if limit <= 0 || len(s) <= limit {
		return s
	}
	return s[:limit]
}

func stripCodeFence(s string) string {
	if !strings.HasPrefix(s, "```") {
		return s
	}
	lines := strings.Split(s, "\n")
	if len(lines) < 3 {
		return s
	}
	end := len(lines) - 1
	if strings.TrimSpace(lines[end]) == "```" {
		return strings.TrimSpace(strings.Join(lines[1:end], "\n"))
	}
	return s
}
