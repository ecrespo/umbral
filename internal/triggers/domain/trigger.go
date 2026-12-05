// Package domain holds the pure-Go types, filter matching, template rendering, and
// guardrail invariants for Loop 3 opt-in local event triggers (REQ-TRG-001, REQ-TRG-002).
package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// Sentinel errors returned by internal/triggers.
var (
	ErrNotFound   = errors.New("triggers: not found")
	ErrConflict   = errors.New("triggers: conflict")
	ErrValidation = errors.New("triggers: validation error")
)

// Kind identifies which local event source feeds a trigger (REQ-TRG-001).
type Kind string

// Supported trigger event kinds.
const (
	KindBlockFailed Kind = "block_failed"
	KindGitHook     Kind = "git_hook"
	KindFSWatch     Kind = "fs_watch"
	KindCron        Kind = "cron"
)

// RunStatus records the outcome of one trigger evaluation attempt in `trigger_runs`.
type RunStatus string

// Recorded trigger evaluation outcomes.
const (
	RunLaunched       RunStatus = "launched"
	RunRateLimited    RunStatus = "rate_limited"
	RunSkippedOffline RunStatus = "skipped_offline"
	RunBudgetExceeded RunStatus = "budget_exceeded"
	RunError          RunStatus = "error"
)

// Guardrail defaults and bounds (Data Model §2.18, REQ-TRG-002).
const (
	DefaultMaxCostMicroUSD = 100000 // $0.10
	DefaultRateLimitPerHr  = 10
	MinRateLimitPerHr      = 1
	MaxRateLimitPerHr      = 120
	DefaultDedupWindowS    = 60
	DefaultMaxSteps        = 15
	MaxTriggerSteps        = 50
)

// Filter narrows which incoming events fire a trigger. Stored in `triggers.filter_json`.
type Filter struct {
	ExitCode     *int   `json:"exit_code,omitempty"`
	CommandRegex string `json:"command_regex,omitempty"`
	PathGlob     string `json:"path_glob,omitempty"`
	BranchRegex  string `json:"branch_regex,omitempty"`
	Schedule     string `json:"schedule,omitempty"`
	CWD          string `json:"cwd,omitempty"`
	DedupWindowS int    `json:"dedup_window_s,omitempty"`
	MaxSteps     int    `json:"max_steps,omitempty"`
	LocalOnly    bool   `json:"local_only,omitempty"`
}

// Trigger is one persisted opt-in Loop 3 trigger (`triggers` table).
type Trigger struct {
	ID              string         `json:"id"`
	Name            string         `json:"name"`
	Kind            Kind           `json:"kind"`
	Filter          Filter         `json:"filter"`
	PromptTemplate  string         `json:"prompt_template"`
	WorkspaceID     string         `json:"workspace_id,omitempty"`
	Mode            secdomain.Mode `json:"mode"`
	MaxCostMicroUSD int64          `json:"max_cost_micro_usd"`
	RateLimitPerHr  int            `json:"rate_limit_per_hr"`
	Enabled         bool           `json:"enabled"`
	CreatedAt       int64          `json:"created_at"`
}

// TriggerRun is one audit log row in `trigger_runs` (REQ-TRG-002).
type TriggerRun struct {
	ID        string    `json:"id"`
	TriggerID string    `json:"trigger_id"`
	ThreadID  string    `json:"thread_id,omitempty"`
	Status    RunStatus `json:"status"`
	Reason    string    `json:"reason,omitempty"`
	CreatedAt int64     `json:"created_at"`
}

// CreateParams configures a new opt-in trigger. Created disabled by default (REQ-TRG-002).
type CreateParams struct {
	Name            string
	Kind            Kind
	Filter          Filter
	PromptTemplate  string
	WorkspaceID     string
	Mode            secdomain.Mode
	MaxCostMicroUSD *int64
	RateLimitPerHr  int
}

// Validate normalizes defaults and enforces every REQ-TRG-002 guardrail on CreateParams.
func (p CreateParams) Validate() (CreateParams, error) {
	p.Name = strings.TrimSpace(p.Name)
	if len(p.Name) < 1 || len(p.Name) > 64 {
		return p, fmt.Errorf("%w: trigger name must be 1..64 characters", ErrValidation)
	}
	switch p.Kind {
	case KindBlockFailed, KindGitHook, KindFSWatch, KindCron:
	default:
		return p, fmt.Errorf("%w: invalid trigger kind %q", ErrValidation, p.Kind)
	}
	p.PromptTemplate = strings.TrimSpace(p.PromptTemplate)
	if p.PromptTemplate == "" {
		return p, fmt.Errorf("%w: prompt_template must not be empty", ErrValidation)
	}
	if p.Mode == "" {
		p.Mode = secdomain.ModeAsk
	}
	// REQ-TRG-002: triggers NEVER grant full-auto or bypass policy floor.
	switch p.Mode {
	case secdomain.ModeAsk, secdomain.ModeNormal, secdomain.ModeAutoEdit:
	default:
		return p, fmt.Errorf("%w: trigger mode %q is not allowed (must be ask, normal, or auto-edit; full-auto is forbidden)", ErrValidation, p.Mode)
	}
	if p.MaxCostMicroUSD == nil {
		d := int64(DefaultMaxCostMicroUSD)
		p.MaxCostMicroUSD = &d
	}
	if *p.MaxCostMicroUSD < 0 {
		return p, fmt.Errorf("%w: max_cost_micro_usd must be >= 0", ErrValidation)
	}
	if p.RateLimitPerHr == 0 {
		p.RateLimitPerHr = DefaultRateLimitPerHr
	}
	if p.RateLimitPerHr < MinRateLimitPerHr || p.RateLimitPerHr > MaxRateLimitPerHr {
		return p, fmt.Errorf("%w: rate_limit_per_hr must be %d..%d", ErrValidation, MinRateLimitPerHr, MaxRateLimitPerHr)
	}
	if p.Filter.CommandRegex != "" {
		if _, err := regexp.Compile(p.Filter.CommandRegex); err != nil {
			return p, fmt.Errorf("%w: invalid command_regex: %w", ErrValidation, err)
		}
	}
	if p.Filter.BranchRegex != "" {
		if _, err := regexp.Compile(p.Filter.BranchRegex); err != nil {
			return p, fmt.Errorf("%w: invalid branch_regex: %w", ErrValidation, err)
		}
	}
	if p.Filter.DedupWindowS < 0 {
		return p, fmt.Errorf("%w: dedup_window_s must be >= 0", ErrValidation)
	}
	if p.Filter.MaxSteps < 0 || p.Filter.MaxSteps > MaxTriggerSteps {
		return p, fmt.Errorf("%w: max_steps must be 0..%d", ErrValidation, MaxTriggerSteps)
	}
	if p.Kind == KindCron && strings.TrimSpace(p.Filter.Schedule) == "" {
		return p, fmt.Errorf("%w: cron trigger requires filter.schedule", ErrValidation)
	}
	return p, nil
}

// EffectiveDedupWindowS returns the deduplication window in seconds.
func (f Filter) EffectiveDedupWindowS() int {
	if f.DedupWindowS <= 0 {
		return DefaultDedupWindowS
	}
	return f.DedupWindowS
}

// EffectiveMaxSteps returns the bounded step cap for triggered threads.
func (f Filter) EffectiveMaxSteps() int {
	if f.MaxSteps <= 0 {
		return DefaultMaxSteps
	}
	if f.MaxSteps > MaxTriggerSteps {
		return MaxTriggerSteps
	}
	return f.MaxSteps
}

// MarshalFilter encodes Filter as valid JSON for `triggers.filter_json`.
func MarshalFilter(f Filter) (string, error) {
	b, err := json.Marshal(f)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// Event is one normalized local signal fed into the trigger engine.
type Event struct {
	Kind        Kind
	WorkspaceID string
	CWD         string
	Command     string
	ExitCode    int
	BlockID     string
	Path        string
	Branch      string
	Hook        string
	DedupKey    string
	Summary     string
}

// Matches reports whether ev satisfies Trigger's kind, workspace, and filter predicates.
func (t Trigger) Matches(ev Event) bool {
	if t.Kind != ev.Kind {
		return false
	}
	if t.WorkspaceID != "" && ev.WorkspaceID != "" && t.WorkspaceID != ev.WorkspaceID {
		return false
	}
	if t.Filter.ExitCode != nil && ev.ExitCode != *t.Filter.ExitCode {
		return false
	}
	if t.Filter.CommandRegex != "" {
		re, err := regexp.Compile(t.Filter.CommandRegex)
		if err != nil || !re.MatchString(ev.Command) {
			return false
		}
	}
	if t.Filter.BranchRegex != "" {
		re, err := regexp.Compile(t.Filter.BranchRegex)
		if err != nil || !re.MatchString(ev.Branch) {
			return false
		}
	}
	if t.Filter.PathGlob != "" {
		ok, err := filepath.Match(t.Filter.PathGlob, filepath.Base(ev.Path))
		if err != nil || !ok {
			okFull, errFull := filepath.Match(t.Filter.PathGlob, ev.Path)
			if errFull != nil || !okFull {
				return false
			}
		}
	}
	return true
}

// RenderPrompt expands safe placeholder tokens in PromptTemplate using ev fields.
func (t Trigger) RenderPrompt(ev Event) string {
	r := strings.NewReplacer(
		"{{command}}", ev.Command,
		"{{exit_code}}", strconv.Itoa(ev.ExitCode),
		"{{cwd}}", ev.CWD,
		"{{block_id}}", ev.BlockID,
		"{{path}}", ev.Path,
		"{{branch}}", ev.Branch,
		"{{hook}}", ev.Hook,
		"{{summary}}", ev.Summary,
	)
	return r.Replace(t.PromptTemplate)
}
