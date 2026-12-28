package ports

import (
	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/bus"
)

// Event kinds published by the agents module; the names are API §6's notification methods.
const (
	KindThreadDelta           bus.Kind = "thread.delta"
	KindThreadToolCall        bus.Kind = "thread.tool_call"
	KindThreadTurnFinished    bus.Kind = "thread.turn_finished"
	KindContextCompacted      bus.Kind = "context.compacted"
	KindApprovalRequested     bus.Kind = "approval.requested"
	KindAttentionChanged      bus.Kind = "thread.attention_changed"
	KindThreadStalled         bus.Kind = "thread.stalled"
	KindThreadPlanUpdated     bus.Kind = "thread.plan_updated"
	KindThreadUpdated         bus.Kind = "thread.updated"
	KindThreadDeleted         bus.Kind = "thread.deleted"
	KindThreadPanesChanged    bus.Kind = "thread.panes_changed"
	KindThreadArtifactCreated bus.Kind = "thread.artifact_created"
	KindThreadAutoContinued   bus.Kind = "thread.auto_continued"
)

// ThreadAttentionChanged is a thread's attention state after a change (REQ-AGT-016),
// published after the write.
type ThreadAttentionChanged struct {
	ThreadID       string
	AttentionState string
}

// EventKind implements bus.Event.
func (ThreadAttentionChanged) EventKind() bus.Kind { return KindAttentionChanged }

// ApprovalRequested is a turn paused on a decision (REQ-AGT-004).
type ApprovalRequested struct {
	Approval domain.Approval
}

// EventKind implements bus.Event.
func (ApprovalRequested) EventKind() bus.Kind { return KindApprovalRequested }

// ThreadStalled is a running turn that produced nothing for its stall window (REQ-AUT-008).
// It is announced once per stall; the turn keeps running. LastEvent is the last activity
// seen: turn_started, text, reasoning, tool_call, tool_result, output or approval.
type ThreadStalled struct {
	ThreadID  string
	TurnID    string
	IdleMS    int64
	LastEvent string
}

// EventKind implements bus.Event.
func (ThreadStalled) EventKind() bus.Kind { return KindThreadStalled }

// ThreadDelta is a chunk of the model's answer (REQ-AGT-001). Kind is "text" or "reasoning".
type ThreadDelta struct {
	ThreadID string
	TurnID   string
	Kind     string
	Text     string
}

// EventKind implements bus.Event.
func (ThreadDelta) EventKind() bus.Kind { return KindThreadDelta }

// ThreadToolCall is a tool call, published on every status change.
type ThreadToolCall struct {
	Call domain.ToolCall
}

// EventKind implements bus.Event.
func (ThreadToolCall) EventKind() bus.Kind { return KindThreadToolCall }

// TurnFinished is a turn's end (REQ-AGT-008, REQ-LLM-005).
type TurnFinished struct {
	ThreadID   string
	TurnID     string
	StopReason domain.StopReason
	Usage      domain.Usage
	// EndState is what the end left for a wait to observe: `stopped` after a cancel, else
	// the attention state written with it. A wait pinned to this turn reads it here,
	// because the store may already show the next turn (DD-011). It is not on the wire.
	EndState string
}

// EventKind implements bus.Event.
func (TurnFinished) EventKind() bus.Kind { return KindThreadTurnFinished }

// ThreadPlanUpdated reports an updated structured checklist on a thread (REQ-HRN-006).
type ThreadPlanUpdated struct {
	ThreadID string
	Steps    []domain.PlanStep
}

// EventKind implements bus.Event.
func (ThreadPlanUpdated) EventKind() bus.Kind { return KindThreadPlanUpdated }

// ContextCompacted announces context compaction.
type ContextCompacted struct {
	ThreadID     string
	BeforeTokens int64
	AfterTokens  int64
}

// EventKind implements bus.Event.
func (ContextCompacted) EventKind() bus.Kind { return KindContextCompacted }

// ThreadUpdated announces metadata changes on a thread (auto-title, rename, pin, mode, model; REQ-ORC-007).
type ThreadUpdated struct {
	Thread domain.Thread
}

// EventKind implements bus.Event.
func (ThreadUpdated) EventKind() bus.Kind { return KindThreadUpdated }

// ThreadDeleted announces that a thread has been deleted (REQ-ORC-007).
type ThreadDeleted struct {
	ThreadID string
}

// EventKind implements bus.Event.
func (ThreadDeleted) EventKind() bus.Kind { return KindThreadDeleted }

// ThreadPanesChanged announces an updated 1:N binding set between a thread and terminal panes (REQ-ORC-006).
type ThreadPanesChanged struct {
	ThreadID string
	PaneIDs  []string
}

// EventKind implements bus.Event.
func (ThreadPanesChanged) EventKind() bus.Kind { return KindThreadPanesChanged }

// ThreadArtifactCreated announces a newly published downloadable deliverable on a thread (DD-043, REQ-AGT-020).
type ThreadArtifactCreated struct {
	ThreadID string
	Artifact domain.Artifact
}

// EventKind implements bus.Event.
func (ThreadArtifactCreated) EventKind() bus.Kind { return KindThreadArtifactCreated }

// ThreadAutoContinued announces that `[agents] auto_continue` automatically forked a thread
// into a fresh budget and started its continuation turn (DD-046, REQ-HRN-009).
type ThreadAutoContinued struct {
	ParentThreadID string
	ChildThreadID  string
	RootThreadID   string
	Hop            int
	MaxHops        int
	Reason         string
}

// EventKind implements bus.Event.
func (ThreadAutoContinued) EventKind() bus.Kind { return KindThreadAutoContinued }
