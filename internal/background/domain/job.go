// Package domain holds the pure-Go types, state machine, and safety guardrails for
// Umbral's Phase F3a Background Agents queue (DD-020, REQ-BKG-001..003).
package domain

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// Sentinel errors returned by internal/background.
var (
	ErrNotFound         = errors.New("background: job not found")
	ErrValidation       = errors.New("background: validation error")
	ErrConflict         = errors.New("background: invalid job state transition")
	ErrWorktreeRequired = errors.New("background: git worktree isolation is required")
	ErrSandboxRequired  = errors.New("background: full-auto requires an active enforcing OS sandbox")
)

// Status is a background job's lifecycle state (`background_jobs.status`).
type Status string

// Background job lifecycle states.
const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusPaused    Status = "paused"
	StatusCompleted Status = "completed"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
)

// Defaults and bounds (Data Model §2.19, REQ-BKG-001).
const (
	DefaultMaxSteps        = 30
	MaxJobSteps            = 200
	DefaultBudgetTokens    = 200000
	DefaultMaxCostMicroUSD = 500000 // $0.50
	DefaultTimeoutS        = 600    // 10m
	MinTimeoutS            = 10
	MaxTimeoutS            = 86400 // 24h
)

// Job is one persisted background agent job (`background_jobs`).
type Job struct {
	ID              string         `json:"id"`
	Title           string         `json:"title"`
	Prompt          string         `json:"prompt"`
	CWD             string         `json:"cwd"`
	WorkspaceID     string         `json:"workspace_id,omitempty"`
	ThreadID        string         `json:"thread_id,omitempty"`
	WorktreeID      string         `json:"worktree_id,omitempty"`
	Mode            secdomain.Mode `json:"mode"`
	Status          Status         `json:"status"`
	MaxSteps        int            `json:"max_steps"`
	BudgetTokens    int64          `json:"budget_tokens"`
	MaxCostMicroUSD int64          `json:"max_cost_micro_usd"`
	TimeoutS        int            `json:"timeout_s"`
	Error           string         `json:"error,omitempty"`
	CreatedAt       int64          `json:"created_at"`
	StartedAt       *int64         `json:"started_at,omitempty"`
	EndedAt         *int64         `json:"ended_at,omitempty"`
	UpdatedAt       int64          `json:"updated_at"`
}

// Terminal reports whether the job has reached a final state.
func (j Job) Terminal() bool {
	return j.Status == StatusCompleted || j.Status == StatusFailed || j.Status == StatusCancelled
}

// SubmitParams configures a new background job.
type SubmitParams struct {
	Title           string
	Prompt          string
	CWD             string
	WorkspaceID     string
	Mode            secdomain.Mode
	MaxSteps        int
	BudgetTokens    int64
	MaxCostMicroUSD *int64
	TimeoutS        int
}

// Validate normalizes defaults and enforces REQ-BKG-001 & REQ-BKG-003 invariants.
// sandboxEnforcing indicates whether kernel OS sandbox confinement is actively enforcing.
func (p SubmitParams) Validate(sandboxEnforcing bool) (SubmitParams, error) {
	p.Prompt = strings.TrimSpace(p.Prompt)
	if p.Prompt == "" {
		return p, fmt.Errorf("%w: prompt must not be empty", ErrValidation)
	}
	p.Title = strings.TrimSpace(p.Title)
	if p.Title == "" {
		first, _, _ := strings.Cut(p.Prompt, "\n")
		if len(first) > 80 {
			first = string([]rune(first)[:min(len([]rune(first)), 80)])
		}
		p.Title = first
	}
	if len(p.Title) > 120 {
		return p, fmt.Errorf("%w: title must be <= 120 characters", ErrValidation)
	}
	if !filepath.IsAbs(p.CWD) {
		return p, fmt.Errorf("%w: cwd must be an absolute path", ErrValidation)
	}
	if p.Mode == "" {
		p.Mode = secdomain.ModeAutoEdit
	}
	switch p.Mode {
	case secdomain.ModeAsk, secdomain.ModeNormal, secdomain.ModeAutoEdit:
	case secdomain.ModeFullAuto:
		if !sandboxEnforcing {
			return p, ErrSandboxRequired
		}
	default:
		return p, fmt.Errorf("%w: invalid mode %q", ErrValidation, p.Mode)
	}
	if p.MaxSteps == 0 {
		p.MaxSteps = DefaultMaxSteps
	}
	if p.MaxSteps < 1 || p.MaxSteps > MaxJobSteps {
		return p, fmt.Errorf("%w: max_steps must be 1..%d", ErrValidation, MaxJobSteps)
	}
	if p.BudgetTokens == 0 {
		p.BudgetTokens = DefaultBudgetTokens
	}
	if p.BudgetTokens <= 0 {
		return p, fmt.Errorf("%w: budget_tokens must be positive", ErrValidation)
	}
	if p.MaxCostMicroUSD == nil {
		d := int64(DefaultMaxCostMicroUSD)
		p.MaxCostMicroUSD = &d
	}
	if *p.MaxCostMicroUSD < 0 {
		return p, fmt.Errorf("%w: max_cost_micro_usd must be >= 0", ErrValidation)
	}
	if p.TimeoutS == 0 {
		p.TimeoutS = DefaultTimeoutS
	}
	if p.TimeoutS < MinTimeoutS || p.TimeoutS > MaxTimeoutS {
		return p, fmt.Errorf("%w: timeout_s must be %d..%d", ErrValidation, MinTimeoutS, MaxTimeoutS)
	}
	return p, nil
}
