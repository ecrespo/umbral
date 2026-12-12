// Package domain holds the pure-Go types and profile invariants for Umbral's composable
// Agent Harness (DD-018, REQ-HRN-001…005).
package domain

import (
	"errors"
	"fmt"
	"strings"

	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
)

// Sentinel errors returned by internal/harness.
var (
	ErrInvalidProfile = errors.New("harness: invalid profile")
)

// StopReason constants produced by harness middlewares (aligned with agents/domain.StopReason).
const (
	StopDoomLoop = "doom_loop"
)

// Default harness bounds.
const (
	DefaultDoomLoopThreshold     = 3
	DefaultDoomLoopWindow        = 8
	DefaultToolRepairConsecutive = 2
	DefaultToolRepairPerTurn     = 6
	DefaultReadOnlyParallelLimit = 4
	DefaultOffloadThresholdBytes = 16 * 1024 // 16 KiB
	DefaultVerifyTimeoutS        = 60
	DefaultMaxVerifyRetries      = 2
	DefaultMaxSubagentDepth      = 2
)

// Profile configures the Loop 1 and Loop 2 harness middlewares for a thread or daemon
// (`[harness]` in config.toml, REQ-HRN-001).
type Profile struct {
	Name                  string
	DoomLoopThreshold     int
	DoomLoopWindow        int
	ToolRepairConsecutive int
	ToolRepairPerTurn     int
	ReadOnlyParallelLimit int
	OffloadThresholdBytes int
	VerifyCommands        []string
	VerifyTimeoutS        int
	MaxVerifyRetries      int
	RubricModel           string
	RubricPrompt          string
	MaxSubagentDepth      int
}

// DefaultProfile returns safe, offline-first Loop 1/2 defaults.
func DefaultProfile() Profile {
	return Profile{
		Name:                  "default",
		DoomLoopThreshold:     DefaultDoomLoopThreshold,
		DoomLoopWindow:        DefaultDoomLoopWindow,
		ToolRepairConsecutive: DefaultToolRepairConsecutive,
		ToolRepairPerTurn:     DefaultToolRepairPerTurn,
		ReadOnlyParallelLimit: DefaultReadOnlyParallelLimit,
		OffloadThresholdBytes: DefaultOffloadThresholdBytes,
		VerifyTimeoutS:        DefaultVerifyTimeoutS,
		MaxVerifyRetries:      DefaultMaxVerifyRetries,
		MaxSubagentDepth:      DefaultMaxSubagentDepth,
	}
}

// Validate checks every numeric bound on Profile.
func (p Profile) Validate() error {
	if p.DoomLoopThreshold < 0 || p.DoomLoopThreshold > 32 {
		return fmt.Errorf("%w: doom_loop_threshold must be 0..32", ErrInvalidProfile)
	}
	if p.DoomLoopWindow < 0 || p.DoomLoopWindow > 64 {
		return fmt.Errorf("%w: doom_loop_window must be 0..64", ErrInvalidProfile)
	}
	if p.ToolRepairConsecutive < 1 || p.ToolRepairConsecutive > 10 {
		return fmt.Errorf("%w: tool_repair_consecutive must be 1..10", ErrInvalidProfile)
	}
	if p.ToolRepairPerTurn < p.ToolRepairConsecutive || p.ToolRepairPerTurn > 32 {
		return fmt.Errorf("%w: tool_repair_per_turn must be >= tool_repair_consecutive and <= 32", ErrInvalidProfile)
	}
	if p.ReadOnlyParallelLimit < 1 || p.ReadOnlyParallelLimit > 16 {
		return fmt.Errorf("%w: readonly_parallel_limit must be 1..16", ErrInvalidProfile)
	}
	if p.OffloadThresholdBytes < 0 || p.OffloadThresholdBytes > 4*1024*1024 {
		return fmt.Errorf("%w: offload_threshold_bytes must be 0..4MiB", ErrInvalidProfile)
	}
	if p.VerifyTimeoutS < 5 || p.VerifyTimeoutS > 600 {
		return fmt.Errorf("%w: verify_timeout_s must be 5..600", ErrInvalidProfile)
	}
	if p.MaxVerifyRetries < 0 || p.MaxVerifyRetries > 10 {
		return fmt.Errorf("%w: max_verify_retries must be 0..10", ErrInvalidProfile)
	}
	for _, cmd := range p.VerifyCommands {
		if strings.TrimSpace(cmd) == "" {
			return fmt.Errorf("%w: verify command must not be empty", ErrInvalidProfile)
		}
	}
	return nil
}

// TurnContext carries immutable turn identity and mutable turn-scoped harness state.
type TurnContext struct {
	ThreadID     string
	TurnID       string
	AgentProfile string
	Model        string
	CWD          string
	WriteRoot    string
	Mode         string
	Profile      Profile
	StepIndex    int
	VerifyTries  int
	SystemPrompt string
	History      []llmdomain.Message
}

// StepContext carries the mutable model request and response around one Loop 1 step.
type StepContext struct {
	Turn             *TurnContext
	StepIndex        int
	Request          llmdomain.Request
	ResponseText     string
	ToolCalls        []llmdomain.ToolCall
	InjectedMessages []llmdomain.Message
	AbortStopReason  string
}

// ToolEvent carries one tool call's metadata and result through BeforeTool and AfterTool.
// Note: PolicyDecision is read-only; harness middlewares are strictly subordinate to
// security.Decide() and may never widen or override a policy refusal (REQ-HRN-001, Art. 5).
type ToolEvent struct {
	Turn              *TurnContext
	StepIndex         int
	CallID            string
	Tool              string
	Risk              string
	ArgsJSON          string
	PolicyDecision    string
	Status            string
	ResultText        string
	ResultSummary     string
	OffloadRef        string
	Tainted           bool
	InvalidArgs       bool
	Error             string
	InjectedDirective string
	AbortStopReason   string
	// HookBlocked, HookDecision, HookReason, and UpdatedArgsJSON carry subordinate outcomes
	// from declarative lifecycle hooks (DD-039, REQ-HOK-002/004). They may tighten
	// `allow -> ask/deny` or block execution, and never widen PolicyDecision.
	HookBlocked     bool
	HookDecision    string
	HookReason      string
	UpdatedArgsJSON string
}

// StopVerdict is returned by BeforeStop hooks (Loop 2 pre-stop verification gate).
type StopVerdict struct {
	Allow      bool
	Feedback   string
	StopReason string
	SpanAttrs  map[string]any
}
