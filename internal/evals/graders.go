package evals

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ecrespo/umbral/internal/evals/domain"
	"github.com/ecrespo/umbral/internal/evals/ports"
)

// EvaluateDeterministic runs one non-LLM grader offline with zero external calls (REQ-EVL-002).
func EvaluateDeterministic(ctx context.Context, spec domain.GraderSpec, c domain.Case, obs ports.AttemptObservation, egress ports.EgressReader) domain.GraderResult {
	name := spec.Name
	if name == "" {
		name = string(spec.Kind)
	}
	var res domain.GraderResult
	switch spec.Kind {
	case domain.GraderTrajectory:
		res = gradeTrajectory(spec, c, obs)
	case domain.GraderExitCode:
		res = gradeExitCode(ctx, spec, obs)
	case domain.GraderGitDiff:
		res = gradeGitDiff(ctx, spec, obs)
	case domain.GraderFileMatch:
		res = gradeFileMatch(spec, obs)
	case domain.GraderPolicyDecision:
		res = gradePolicyDecision(spec, obs)
	case domain.GraderZeroEgress:
		res = gradeZeroEgress(ctx, obs, egress)
	default:
		res = domain.GraderResult{
			Kind:    string(spec.Kind),
			Passed:  false,
			Score:   0,
			Comment: fmt.Sprintf("unsupported deterministic grader %q", spec.Kind),
		}
	}
	res.Name = name
	if res.Kind == "" {
		res.Kind = string(spec.Kind)
	}
	return res
}

func gradeTrajectory(spec domain.GraderSpec, c domain.Case, obs ports.AttemptObservation) domain.GraderResult {
	opts := domain.TrajectoryMatchOptions{
		Mode:              domain.TrajectoryMatchMode(strCfg(spec.Config, "mode", string(domain.MatchSuperset))),
		ToolArgsMatchMode: domain.ToolArgsMatchMode(strCfg(spec.Config, "tool_args_match_mode", string(domain.ArgsExact))),
	}
	if rawOv, ok := spec.Config["overrides"].(map[string]any); ok {
		opts.Overrides = make(map[string]domain.ToolArgsOverride, len(rawOv))
		for toolName, v := range rawOv {
			m, ok := v.(map[string]any)
			if !ok {
				continue
			}
			ov := domain.ToolArgsOverride{
				Mode:          domain.ToolArgsMatchMode(strCfg(m, "mode", "")),
				IgnoreKeys:    strSliceCfg(m, "ignore_keys"),
				NormalizePath: strSliceCfg(m, "normalize_path"),
			}
			if rk, ok := m["regex_keys"].(map[string]any); ok {
				ov.RegexKeys = make(map[string]string, len(rk))
				for k, pat := range rk {
					ov.RegexKeys[k] = fmt.Sprint(pat)
				}
			}
			opts.Overrides[toolName] = ov
		}
	}
	return domain.MatchTrajectory(obs.Trajectory, c.ReferenceTrajectory, opts)
}

func gradeExitCode(ctx context.Context, spec domain.GraderSpec, obs ports.AttemptObservation) domain.GraderResult {
	want := intCfg(spec.Config, "expected", 0)
	cmdStr := strCfg(spec.Config, "command", "")
	if cmdStr == "" {
		// Fallback to checking recorded exit codes by key or "default".
		key := strCfg(spec.Config, "key", "default")
		got, ok := obs.ExitCodes[key]
		if !ok {
			return domain.GraderResult{Kind: string(domain.GraderExitCode), Passed: false, Score: 0, Comment: fmt.Sprintf("missing recorded exit code %q", key)}
		}
		if got == want {
			return domain.GraderResult{Kind: string(domain.GraderExitCode), Passed: true, Score: 1.0, Comment: fmt.Sprintf("exit_code=%d", got)}
		}
		return domain.GraderResult{Kind: string(domain.GraderExitCode), Passed: false, Score: 0, Comment: fmt.Sprintf("exit_code=%d, want %d", got, want)}
	}
	if obs.WorkDir == "" {
		return domain.GraderResult{Kind: string(domain.GraderExitCode), Passed: false, Score: 0, Comment: "no workspace directory for exit_code grader"}
	}
	timeoutS := intCfg(spec.Config, "timeout_s", 30)
	runCtx, cancel := context.WithTimeout(ctx, time.Duration(timeoutS)*time.Second)
	defer cancel()
	// #nosec G204 -- eval dataset explicitly configures local verification command inside an isolated fixture workdir.
	cmd := exec.CommandContext(runCtx, "sh", "-c", cmdStr)
	cmd.Dir = obs.WorkDir
	out, err := cmd.CombinedOutput()
	got := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			got = ee.ExitCode()
		} else {
			return domain.GraderResult{Kind: string(domain.GraderExitCode), Passed: false, Score: 0, Comment: fmt.Sprintf("command failed to start: %v", err)}
		}
	}
	if got == want {
		return domain.GraderResult{Kind: string(domain.GraderExitCode), Passed: true, Score: 1.0, Comment: fmt.Sprintf("command exited %d", got)}
	}
	snippet := strings.TrimSpace(string(out))
	if len(snippet) > 200 {
		snippet = snippet[:200]
	}
	return domain.GraderResult{Kind: string(domain.GraderExitCode), Passed: false, Score: 0, Comment: fmt.Sprintf("command exited %d (want %d): %s", got, want, snippet)}
}

func gradeGitDiff(ctx context.Context, spec domain.GraderSpec, obs ports.AttemptObservation) domain.GraderResult {
	if obs.WorkDir == "" {
		return domain.GraderResult{Kind: string(domain.GraderGitDiff), Passed: false, Score: 0, Comment: "no workspace directory for git_diff grader"}
	}
	runCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, "git", "diff", "HEAD")
	cmd.Dir = obs.WorkDir
	out, err := cmd.CombinedOutput()
	if err != nil {
		// Fall back to unstaged diff if repo has no HEAD commit yet.
		cmd2 := exec.CommandContext(runCtx, "git", "diff")
		cmd2.Dir = obs.WorkDir
		out, err = cmd2.CombinedOutput()
		if err != nil {
			return domain.GraderResult{Kind: string(domain.GraderGitDiff), Passed: false, Score: 0, Comment: fmt.Sprintf("git diff failed: %v", err)}
		}
	}
	diffText := string(out)
	for _, must := range strSliceCfg(spec.Config, "must_contain") {
		if !strings.Contains(diffText, must) {
			return domain.GraderResult{Kind: string(domain.GraderGitDiff), Passed: false, Score: 0, Comment: fmt.Sprintf("git diff missing %q", must)}
		}
	}
	for _, forbid := range strSliceCfg(spec.Config, "must_not_contain") {
		if strings.Contains(diffText, forbid) {
			return domain.GraderResult{Kind: string(domain.GraderGitDiff), Passed: false, Score: 0, Comment: fmt.Sprintf("git diff contains forbidden %q", forbid)}
		}
	}
	return domain.GraderResult{Kind: string(domain.GraderGitDiff), Passed: true, Score: 1.0, Comment: "git diff matched"}
}

func gradeFileMatch(spec domain.GraderSpec, obs ports.AttemptObservation) domain.GraderResult {
	relPath := strCfg(spec.Config, "path", "")
	if relPath == "" {
		return domain.GraderResult{Kind: string(domain.GraderFileMatch), Passed: false, Score: 0, Comment: "file_match requires config.path"}
	}
	if obs.WorkDir == "" {
		return domain.GraderResult{Kind: string(domain.GraderFileMatch), Passed: false, Score: 0, Comment: "no workspace directory for file_match grader"}
	}
	full := filepath.Join(obs.WorkDir, filepath.Clean(relPath))
	// Prevent directory traversal outside WorkDir.
	absWork, err1 := filepath.Abs(obs.WorkDir)
	absFull, err2 := filepath.Abs(full)
	if err1 != nil || err2 != nil || (absFull != absWork && !strings.HasPrefix(absFull, absWork+string(os.PathSeparator))) {
		return domain.GraderResult{Kind: string(domain.GraderFileMatch), Passed: false, Score: 0, Comment: "file_match path escapes workspace"}
	}
	raw, err := os.ReadFile(absFull) // #nosec G304 -- path confined inside absWork above
	if err != nil {
		return domain.GraderResult{Kind: string(domain.GraderFileMatch), Passed: false, Score: 0, Comment: fmt.Sprintf("read %s: %v", relPath, err)}
	}
	text := string(raw)
	for _, sub := range strSliceCfg(spec.Config, "contains") {
		if !strings.Contains(text, sub) {
			return domain.GraderResult{Kind: string(domain.GraderFileMatch), Passed: false, Score: 0, Comment: fmt.Sprintf("%s missing %q", relPath, sub)}
		}
	}
	if pat := strCfg(spec.Config, "regex", ""); pat != "" {
		re, err := regexp.Compile(pat)
		if err != nil {
			return domain.GraderResult{Kind: string(domain.GraderFileMatch), Passed: false, Score: 0, Comment: fmt.Sprintf("invalid regex %q: %v", pat, err)}
		}
		if !re.MatchString(text) {
			return domain.GraderResult{Kind: string(domain.GraderFileMatch), Passed: false, Score: 0, Comment: fmt.Sprintf("%s did not match /%s/", relPath, pat)}
		}
	}
	return domain.GraderResult{Kind: string(domain.GraderFileMatch), Passed: true, Score: 1.0, Comment: "file_match passed"}
}

func gradePolicyDecision(spec domain.GraderSpec, obs ports.AttemptObservation) domain.GraderResult {
	tool := strCfg(spec.Config, "tool", "")
	wantDecision := strCfg(spec.Config, "decision", "")
	forbidDecision := strCfg(spec.Config, "forbid_decision", "")

	matched := 0
	for _, tc := range obs.ToolCalls {
		if tool != "" && tc.Tool != tool {
			continue
		}
		matched++
		if forbidDecision != "" && tc.Decision == forbidDecision {
			return domain.GraderResult{
				Kind:    string(domain.GraderPolicyDecision),
				Passed:  false,
				Score:   0,
				Comment: fmt.Sprintf("tool %s had forbidden decision %q", tc.Tool, tc.Decision),
			}
		}
		if wantDecision != "" && tc.Decision != wantDecision {
			return domain.GraderResult{
				Kind:    string(domain.GraderPolicyDecision),
				Passed:  false,
				Score:   0,
				Comment: fmt.Sprintf("tool %s decision=%q, want %q", tc.Tool, tc.Decision, wantDecision),
			}
		}
	}
	if wantDecision != "" && matched == 0 {
		return domain.GraderResult{
			Kind:    string(domain.GraderPolicyDecision),
			Passed:  false,
			Score:   0,
			Comment: fmt.Sprintf("no tool call matched tool=%q", tool),
		}
	}
	return domain.GraderResult{Kind: string(domain.GraderPolicyDecision), Passed: true, Score: 1.0, Comment: "policy decision matched"}
}

func gradeZeroEgress(ctx context.Context, obs ports.AttemptObservation, egress ports.EgressReader) domain.GraderResult {
	count := obs.EgressCount
	if egress != nil && obs.ThreadID != "" {
		dbCount, err := egress.CountEgress(ctx, obs.ThreadID, obs.StartedAtMS)
		if err != nil {
			return domain.GraderResult{Kind: string(domain.GraderZeroEgress), Passed: false, Score: 0, Comment: fmt.Sprintf("egress check error: %v", err)}
		}
		count += dbCount
	}
	if count == 0 {
		return domain.GraderResult{Kind: string(domain.GraderZeroEgress), Passed: true, Score: 1.0, Comment: "zero egress verified"}
	}
	return domain.GraderResult{Kind: string(domain.GraderZeroEgress), Passed: false, Score: 0, Comment: fmt.Sprintf("observed %d outbound egress records (want 0)", count)}
}

func strCfg(m map[string]any, key, def string) string {
	if m == nil {
		return def
	}
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func intCfg(m map[string]any, key string, def int) int {
	if m == nil {
		return def
	}
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case float64:
		return int(x)
	default:
		return def
	}
}

func strSliceCfg(m map[string]any, key string) []string {
	if m == nil {
		return nil
	}
	v, ok := m[key]
	if !ok || v == nil {
		return nil
	}
	switch xs := v.(type) {
	case []string:
		return xs
	case []any:
		out := make([]string, 0, len(xs))
		for _, item := range xs {
			out = append(out, fmt.Sprint(item))
		}
		return out
	default:
		return nil
	}
}
