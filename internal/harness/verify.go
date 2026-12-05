package harness

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/harness/domain"
	"github.com/ecrespo/umbral/internal/harness/ports"
)

// LocalCommandRunner executes bounded shell verification commands inside workDir.
type LocalCommandRunner struct {
	Timeout time.Duration
}

// Run executes command in workDir with a strict context deadline.
func (r LocalCommandRunner) Run(ctx context.Context, workDir, command string) (int, string, error) {
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = time.Duration(domain.DefaultVerifyTimeoutS) * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// #nosec G204 -- verification commands come strictly from operator-configured [harness] profile.
	cmd := exec.CommandContext(runCtx, "sh", "-c", command)
	cmd.Dir = workDir
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out), nil
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode(), string(out), nil
	}
	return -1, string(out), err
}

// VerificationMiddleware implements Loop 2 pre-stop deterministic verification: before
// accepting end_turn, it runs configured project verifiers (build/test/lint) and feeds
// concrete failure diagnostics back into Loop 1 up to maxRetries times (REQ-HRN-005).
type VerificationMiddleware struct {
	ports.BaseMiddleware
	runner     ports.CommandRunner
	commands   []string
	maxRetries int
}

// NewVerificationMiddleware constructs a Loop 2 VerificationMiddleware.
func NewVerificationMiddleware(runner ports.CommandRunner, commands []string, maxRetries int) *VerificationMiddleware {
	copied := make([]string, 0, len(commands))
	for _, cmd := range commands {
		if s := strings.TrimSpace(cmd); s != "" {
			copied = append(copied, s)
		}
	}
	if maxRetries < 0 {
		maxRetries = 0
	}
	return &VerificationMiddleware{
		runner:     runner,
		commands:   copied,
		maxRetries: maxRetries,
	}
}

// Name implements ports.Middleware.
func (*VerificationMiddleware) Name() string { return "verification" }

// BeforeStop executes all configured verifiers unless disabled or in read-only ask mode.
func (m *VerificationMiddleware) BeforeStop(ctx context.Context, tc *domain.TurnContext, _ string) (domain.StopVerdict, error) {
	if m.runner == nil || len(m.commands) == 0 || tc == nil || tc.CWD == "" {
		return domain.StopVerdict{Allow: true}, nil
	}
	// Never execute verification commands unasked in read-only `ask` mode (Art. 5).
	if tc.Mode == "ask" {
		return domain.StopVerdict{Allow: true, SpanAttrs: map[string]any{"skipped": "ask_mode"}}, nil
	}

	for _, cmd := range m.commands {
		exitCode, out, err := m.runner.Run(ctx, tc.CWD, cmd)
		if err != nil {
			return domain.StopVerdict{Allow: true, SpanAttrs: map[string]any{"command": cmd, "error": err.Error()}}, nil //nolint:nilerr // verifier launch failure is recorded in span attrs without deadlocking the turn
		}
		if exitCode == 0 {
			continue
		}
		tc.VerifyTries++
		snippet := strings.TrimSpace(out)
		if len(snippet) > 1500 {
			snippet = snippet[len(snippet)-1500:]
		}
		attrs := map[string]any{
			"verified":  false,
			"command":   cmd,
			"exit_code": exitCode,
			"attempt":   tc.VerifyTries,
		}
		if tc.VerifyTries > m.maxRetries {
			attrs["retries_exhausted"] = true
			return domain.StopVerdict{Allow: true, SpanAttrs: attrs}, nil
		}
		feedback := fmt.Sprintf(
			"Pre-stop verification failed (attempt %d/%d): `%s` exited %d.\nOutput:\n%s\n\nFix the failure and re-verify before completing the turn.",
			tc.VerifyTries, m.maxRetries, cmd, exitCode, snippet,
		)
		return domain.StopVerdict{
			Allow:     false,
			Feedback:  feedback,
			SpanAttrs: attrs,
		}, nil
	}

	return domain.StopVerdict{
		Allow:     true,
		SpanAttrs: map[string]any{"verified": true, "commands": len(m.commands)},
	}, nil
}
