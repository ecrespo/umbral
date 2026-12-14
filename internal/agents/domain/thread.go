// Package domain is the domain layer of the agents module, which owns the agent runtime:
// threads, turns, messages and tool calls (REQ-AGT-*). It imports nothing outside the
// standard library and other modules' domain (Art. 3).
package domain

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

// State is a thread's run state (API §4 Thread, `threads.state`).
type State string

// Thread states.
const (
	StateIdle             State = "idle"
	StateRunning          State = "running"
	StateAwaitingApproval State = "awaiting_approval"
	StateStopped          State = "stopped"
)

// StopReason is why a turn ended (API §6).
type StopReason string

// Stop reasons. StorageError and ContextOverflow are delta `2026-09-agent-runtime`'s.
const (
	StopEndTurn         StopReason = "end_turn"
	StopCancelled       StopReason = "cancelled"
	StopMaxSteps        StopReason = "max_steps"
	StopBudget          StopReason = "budget"
	StopDoomLoop        StopReason = "doom_loop"
	StopToolError       StopReason = "tool_error"
	StopProviderError   StopReason = "provider_error"
	StopStorageError    StopReason = "storage_error"
	StopContextOverflow StopReason = "context_overflow"
	// StopAgentError is an ACP agent that exited, sent something that is not ACP, or fell
	// silent (REQ-ACP-006).
	StopAgentError StopReason = "agent_error"
)

// Egress visibility (`threads.egress_visibility`, REQ-ACP-007): whether Umbral sees the
// thread's network traffic. Umbral's own agent's is all its own model calls and `fetch_url`;
// a hosted ACP agent's process sends what it likes.
const (
	EgressObserved   = "observed"
	EgressUnobserved = "unobserved"
	// EgressConfined is never stored: it is what a hosted thread whose network profile is
	// NetworkConfined reads on the wire (delta `2026-11-model-relay`, Q3).
	EgressConfined = "confined"
)

// Network profile (`threads.network_profile`, REQ-ACP-007): whether the thread's hosted agent
// was launched last with a network the sandbox enforces — its relay's port and its own, nothing
// else (REQ-SBX-008, REQ-SBX-009).
const (
	NetworkOpen     = "open"
	NetworkConfined = "confined"
)

// Model classes (`threads.model_class`).
var modelClasses = map[string]bool{"fast": true, "code": true, "plan": true}

// Defaults and bounds of a thread (Data Model §2.4, API §5.19).
const (
	DefaultMaxSteps     = 50
	MaxMaxSteps         = 200
	DefaultBudgetTokens = 400000
	DefaultModelClass   = "code"
	MaxMessageChars     = 100000
)

// PlanStep is one structured item in a thread's persisted checklist (`threads.plan_json`,
// REQ-HRN-006).
type PlanStep struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"` // pending | in_progress | done | blocked
	Notes  string `json:"notes,omitempty"`
}

// ValidatePlan enforces REQ-HRN-006 invariants on a thread's structured plan checklist.
func ValidatePlan(steps []PlanStep) error {
	for i, s := range steps {
		if strings.TrimSpace(s.Title) == "" {
			return fmt.Errorf("%w: plan step %d title must not be empty", ErrValidation, i)
		}
		switch s.Status {
		case "pending", "in_progress", "done", "blocked":
		default:
			return fmt.Errorf("%w: plan step %d invalid status %q", ErrValidation, i, s.Status)
		}
	}
	return nil
}

// Thread is API §4's Thread.
type Thread struct {
	ID             string
	Title          string
	Mode           secdomain.Mode
	Model          string
	ModelClass     string
	Cwd            string
	State          State
	AttentionState string
	Ephemeral      bool
	MaxSteps       int
	BudgetTokens   int64
	TokensUsed     int64
	CostMicroUSD   int64
	CreatedAt      int64
	UpdatedAt      int64
	// Stalled is true while the thread's running turn is marked stalled (REQ-AUT-008). It is
	// the runtime's, never stored: it describes a turn of this daemon run.
	Stalled bool
	// Queued is true while the thread's turn is accepted but held for a slot under
	// `[agents] max_concurrent_turns` (REQ-ORC-002). The thread is `running` meanwhile.
	Queued bool
	// FullAuto is the thread's `full_auto` flag (REQ-ORC-004): its turns decide under
	// `full-auto` while its worktree is active, and under Mode otherwise. Mode is the mode the
	// thread returns to when the flag clears.
	FullAuto bool
	// WorkspaceID is the workspace the thread was created in, "" for none (REQ-ORC-003).
	WorkspaceID string
	// WorktreeID is the last worktree made for the thread, whatever its state now, "" for none.
	// Whether the thread runs in it is the worktree's state: only an active one is used.
	WorktreeID string
	// WorktreeRefusal is git's refusal of the worktree thread.create asked for (REQ-WT-008): the
	// thread was made without one and works in its own directory. Set by Create only, never
	// stored.
	WorktreeRefusal error
	// Agent is the `[[acp.agents]]` entry hosting the thread, "" for Umbral's own agent
	// (REQ-ACP-001); EgressVisibility is EgressUnobserved for such a thread (REQ-ACP-007).
	Agent            string
	EgressVisibility string
	// NetworkProfile is NetworkOpen or NetworkConfined, written at each launch of the thread's
	// hosted agent.
	NetworkProfile string
	// AgentUnavailable is why thread.create could not start the thread's agent once the
	// thread was written; the next thread.send tries again. Set by Create only, never stored.
	AgentUnavailable error
	// ParentThreadID names the parent thread for subagents and forked threads (REQ-HRN-007/008).
	ParentThreadID string
	// Plan holds the structured checklist persisted in `threads.plan_json` (REQ-HRN-006).
	Plan []PlanStep
	// HarnessProfile names the active harness profile (REQ-HRN-001).
	HarnessProfile string
	// ExecutionTarget selects where the thread's agent tools run ("local" or "ssh:<name>",
	// DD-032, REQ-RMT-006, REQ-RMT-007).
	ExecutionTarget string
	// AgentProfile names the declarative agent profile governing this thread (DD-038, REQ-AGP-001).
	AgentProfile string
	// Isolation records whether this thread uses "inherit" or "worktree" isolation (DD-039, REQ-WT-009).
	Isolation string
	// Pinned keeps this thread pinned at the top of thread lists outside date grouping (DD-042, REQ-ORC-007).
	Pinned bool
	// BoundPaneIDs lists user terminal panes linked to this thread in `thread_panes` (DD-042, REQ-ORC-006).
	BoundPaneIDs []string
}

// BoundPane describes one user terminal pane linked to an agent thread (DD-042, REQ-ORC-006).
type BoundPane struct {
	PaneID         string
	TabID          string
	SessionID      string
	Label          string
	CWD            string
	Role           string // "primary" or "attached"
	AttentionState string
	CreatedAt      int64
}

// Pane binding roles stored in `thread_panes.role`.
const (
	PaneRolePrimary  = "primary"
	PaneRoleAttached = "attached"
)

// DeriveAutoTitle computes a clean single-line dynamic title (<= 64 runes) from a thread's
// initial prompt text when the user did not supply a manual title (DD-042, REQ-ORC-007).
func DeriveAutoTitle(prompt string) string {
	const maxRunes = 64
	// Pick the first non-empty line, stripping markdown heading/list/quote markers.
	var picked string
	for _, raw := range strings.Split(prompt, "\n") {
		line := strings.TrimSpace(raw)
		line = strings.TrimLeft(line, "#>-*• ")
		line = strings.TrimSpace(line)
		if line != "" {
			picked = line
			break
		}
	}
	if picked == "" {
		return ""
	}
	// Strip control chars and collapse whitespace.
	var b strings.Builder
	b.Grow(len(picked))
	prevSpace := false
	for _, r := range picked {
		if r < 0x20 || r == 0x7f {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		if r == ' ' || r == '\t' {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	clean := strings.TrimSpace(b.String())
	runes := []rune(clean)
	if len(runes) <= maxRunes {
		return clean
	}
	cut := runes[:maxRunes-1]
	// Prefer breaking at the last space after the halfway mark so words stay intact.
	for i := len(cut) - 1; i > maxRunes/2; i-- {
		if cut[i] == ' ' {
			cut = cut[:i]
			break
		}
	}
	return strings.TrimSpace(string(cut)) + "…"
}

const executionTargetLocal = "local"

// EffectiveExecutionTarget returns the canonical execution target ("local" when unset).
func (t Thread) EffectiveExecutionTarget() string {
	if strings.TrimSpace(t.ExecutionTarget) == "" {
		return executionTargetLocal
	}
	return t.ExecutionTarget
}

// IsSSHDirect reports whether this thread targets an agentless direct SSH host.
func (t Thread) IsSSHDirect() bool {
	return strings.HasPrefix(t.ExecutionTarget, "ssh:") && len(t.ExecutionTarget) > len("ssh:")
}

// TargetBadge returns "[SSH: <host>]" for direct SSH threads or "" for local threads.
func (t Thread) TargetBadge() string {
	if t.IsSSHDirect() {
		return "[SSH: " + strings.TrimPrefix(t.ExecutionTarget, "ssh:") + "]"
	}
	return ""
}

// WireEgress is the thread's `egress_visibility` as clients read it: `confined` for a hosted
// thread whose agent was given a network the sandbox enforces, else the stored value.
func (t Thread) WireEgress() string {
	if t.EgressVisibility == EgressUnobserved && t.NetworkProfile == NetworkConfined {
		return EgressConfined
	}
	if t.EgressVisibility == "" {
		return EgressObserved
	}
	return t.EgressVisibility
}

// CreateParams is thread.create's input (API §5.19).
type CreateParams struct {
	Mode         secdomain.Mode
	Model        string
	ModelClass   string
	Cwd          string
	Title        string
	Ephemeral    bool
	MaxSteps     int
	BudgetTokens int64
	// Workspace is the workspace the thread belongs to, "" for none (REQ-ORC-003).
	Workspace string
	// Worktree makes the thread's worktree with it (REQ-WT-001): a thread git refuses one to
	// is not created.
	Worktree bool
	// Agent hosts the thread in an `[[acp.agents]]` entry instead of Umbral's own agent
	// (REQ-ACP-001).
	Agent string
	// ParentThreadID links a child subagent or forked thread to its parent (REQ-HRN-007/008).
	ParentThreadID string
	// HarnessProfile names the active harness profile; empty defaults to "default".
	HarnessProfile string
	// ExecutionTarget selects where this thread runs ("local" default or "ssh:<name>", DD-032).
	ExecutionTarget string
	// AgentProfile selects a declarative agent profile from `.umbral/agents` / user / built-in
	// (DD-038, REQ-AGP-001, REQ-AGP-002).
	AgentProfile string
	// Isolation selects "inherit" (default) or "worktree" (DD-039, REQ-WT-009).
	Isolation string
	// PaneIDs optionally binds one or more user terminal panes to this thread on creation
	// (DD-042, REQ-ORC-006). The first pane gets role "primary"; remaining panes get "attached".
	PaneIDs []string
}

func validExecutionTarget(raw string) (string, error) {
	t := strings.TrimSpace(raw)
	if t == "" || t == executionTargetLocal {
		return executionTargetLocal, nil
	}
	if strings.HasPrefix(t, "ssh:") {
		name := strings.TrimPrefix(t, "ssh:")
		if len(name) == 0 || len(name) > 32 || name[0] < 'a' || name[0] > 'z' {
			return "", fmt.Errorf("%w: invalid ssh execution_target %q", ErrValidation, raw)
		}
		for i := 0; i < len(name); i++ {
			c := name[i]
			validChar := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-'
			if !validChar {
				return "", fmt.Errorf("%w: invalid ssh execution_target %q", ErrValidation, raw)
			}
		}
		return "ssh:" + name, nil
	}
	return "", fmt.Errorf("%w: unsupported execution_target %q (expected 'local' or 'ssh:<name>')", ErrValidation, raw)
}

// Validate fills the defaults and checks the bounds.
func (p CreateParams) Validate() (CreateParams, error) {
	if p.Mode == "" {
		p.Mode = secdomain.ModeNormal
	}
	if p.Mode == secdomain.ModeFullAuto {
		// A new thread's worktree is not active until thread.create has made it; full-auto is
		// entered afterwards with thread.update (delta `2026-10-full-auto`).
		return p, fmt.Errorf("%w: a thread enters full-auto with thread.update once its worktree is active", ErrValidation)
	}
	if p.Agent != "" && (p.Model != "" || p.ModelClass != "") {
		return p, fmt.Errorf("%w: an ACP thread's model is its agent's: model and model_class are not set with agent", ErrValidation)
	}
	if !validMode(p.Mode) {
		return p, fmt.Errorf("%w: mode %q is not ask, normal or auto-edit", ErrValidation, p.Mode)
	}
	if p.ModelClass == "" {
		p.ModelClass = DefaultModelClass
	}
	if !modelClasses[p.ModelClass] {
		return p, fmt.Errorf("%w: model_class %q is not fast, code or plan", ErrValidation, p.ModelClass)
	}
	target, err := validExecutionTarget(p.ExecutionTarget)
	if err != nil {
		return p, err
	}
	p.ExecutionTarget = target
	isSSH := strings.HasPrefix(p.ExecutionTarget, "ssh:")
	if isSSH && p.Worktree {
		return p, fmt.Errorf("%w: local git worktrees cannot be enabled on direct SSH threads", ErrValidation)
	}
	if isSSH {
		if strings.TrimSpace(p.Cwd) == "" {
			p.Cwd = "/"
		}
		if !strings.HasPrefix(p.Cwd, "/") {
			return p, fmt.Errorf("%w: remote cwd must be an absolute POSIX path", ErrValidation)
		}
	} else if !filepath.IsAbs(p.Cwd) {
		return p, fmt.Errorf("%w: cwd must be an absolute path", ErrValidation)
	}
	if p.MaxSteps == 0 {
		p.MaxSteps = DefaultMaxSteps
	}
	if p.MaxSteps < 1 || p.MaxSteps > MaxMaxSteps {
		return p, fmt.Errorf("%w: max_steps must be 1-%d", ErrValidation, MaxMaxSteps)
	}
	if p.BudgetTokens == 0 {
		p.BudgetTokens = DefaultBudgetTokens
	}
	if p.BudgetTokens < 0 {
		return p, fmt.Errorf("%w: budget_tokens must be positive", ErrValidation)
	}
	p.AgentProfile = strings.TrimSpace(p.AgentProfile)
	p.Isolation = strings.ToLower(strings.TrimSpace(p.Isolation))
	switch p.Isolation {
	case "":
		p.Isolation = "inherit"
	case "inherit", "worktree":
	default:
		return p, fmt.Errorf("%w: isolation %q is not inherit or worktree", ErrValidation, p.Isolation)
	}
	return p, nil
}

func validMode(m secdomain.Mode) bool {
	return m == secdomain.ModeAsk || m == secdomain.ModeNormal || m == secdomain.ModeAutoEdit
}

// WireMode is the mode API §4 reports: `full-auto` while the flag is set, the thread's own mode
// otherwise.
func (t Thread) WireMode() secdomain.Mode {
	if t.FullAuto {
		return secdomain.ModeFullAuto
	}
	return t.Mode
}

// UpdateParams is thread.update's input (API §5.22); nil leaves a field as it is. A Mode of
// full-auto sets the thread's flag and leaves its own mode; any other Mode sets the mode and
// clears the flag.
type UpdateParams struct {
	Mode         *secdomain.Mode
	Model        *string
	Title        *string
	BudgetTokens *int64
	AgentProfile *string
	Pinned       *bool
}

// Validate checks the fields present.
func (p UpdateParams) Validate() error {
	if p.Mode != nil && *p.Mode != secdomain.ModeFullAuto && !validMode(*p.Mode) {
		return fmt.Errorf("%w: mode %q is not ask, normal, auto-edit or full-auto", ErrValidation, *p.Mode)
	}
	if p.BudgetTokens != nil && *p.BudgetTokens <= 0 {
		return fmt.Errorf("%w: budget_tokens must be positive", ErrValidation)
	}
	return nil
}

// Errors the module returns; internal/api maps them to the wire.
var (
	ErrNotFound         = errors.New("not found")
	ErrValidation       = errors.New("invalid parameters")
	ErrPermissionDenied = errors.New("permission denied")
	// ErrTurnRunning is a worktree change asked of a thread whose turn is running: its turn
	// keeps the directory and write root it started with (delta `2026-10-worktree-engine`,
	// decision 19). It is a conflict.
	ErrTurnRunning = fmt.Errorf("%w: a worktree change waits for the turn to end", ErrConflict)
	// ErrConflict is a thread.send while a turn runs, or a mode change during one.
	ErrConflict = errors.New("a turn is running")
	// ErrBudgetExceeded is a thread.send on a thread that has spent its token budget or its
	// cost cap.
	ErrBudgetExceeded = errors.New("the thread's budget is spent")
	// ErrProviderUnavailable is a thread.send whose thread has no model that can serve it:
	// none of its candidates is known and not down (API §5.20).
	ErrProviderUnavailable = errors.New("no model can serve the thread")
	// ErrThreadBlocked is a thread.send with a wait on a thread paused on an approval
	// (REQ-AUT-002): nothing is persisted and no wait starts.
	ErrThreadBlocked = errors.New("the thread is awaiting an approval")
)

// AttentionAfter is the attention state a turn's end leaves (API §7): `idle` after a cancel
// left the thread stopped or when a client views the thread as the turn ends, and `done` —
// finished, not yet viewed — after any other end (REQ-AGT-016).
func AttentionAfter(state State, viewed bool) string {
	if state == StateStopped || viewed {
		return "idle"
	}
	return "done"
}
