package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	agentsdomain "github.com/ecrespo/umbral/internal/agents/domain"
	agentsports "github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/config"
	ctxdomain "github.com/ecrespo/umbral/internal/context/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	wtdomain "github.com/ecrespo/umbral/internal/worktrees/domain"

	waitsports "github.com/ecrespo/umbral/internal/waits/ports"
)

// Thread is API Spec §4's Thread.
type Thread struct {
	ID             string  `json:"id"`
	Title          string  `json:"title"`
	Mode           string  `json:"mode"`
	Model          *string `json:"model"`
	ModelClass     string  `json:"model_class"`
	CWD            string  `json:"cwd"`
	State          string  `json:"state"`
	AttentionState string  `json:"attention_state"`
	Ephemeral      bool    `json:"ephemeral"`
	MaxSteps       int     `json:"max_steps"`
	BudgetTokens   int64   `json:"budget_tokens"`
	TokensUsed     int64   `json:"tokens_used"`
	CostMicroUSD   int64   `json:"cost_micro_usd"`
	CreatedAt      int64   `json:"created_at"`
	UpdatedAt      int64   `json:"updated_at"`
	// Stalled is true while the running turn is marked stalled (REQ-AUT-008).
	Stalled bool `json:"stalled"`
	// Queued is true while the thread's turn is held for a slot under `[agents]
	// max_concurrent_turns` (REQ-ORC-002); the thread is `running` meanwhile.
	Queued bool `json:"queued"`
	// WorkspaceID is the workspace the thread was created in (REQ-ORC-003); WorktreeID its
	// latest worktree, whatever its state (REQ-WT-002). Null for none.
	WorkspaceID *string `json:"workspace_id"`
	WorktreeID  *string `json:"worktree_id"`
	// Agent is the `[[acp.agents]]` entry hosting the thread, null for Umbral's own agent
	// (REQ-ACP-001); EgressVisibility is `unobserved` for such a thread, whose own network
	// traffic Umbral does not see (REQ-ACP-007).
	Agent            *string `json:"agent"`
	EgressVisibility string  `json:"egress_visibility"`
	// Sandbox says whether the kernel confines the hosted agent's process, or the shell of
	// Umbral's own thread while it is in `full-auto`: `confined` or `unconfined`. Null for
	// Umbral's own thread in any other mode, which the sandbox does not cover (REQ-SBX-003,
	// REQ-SBX-006).
	Sandbox         *string                 `json:"sandbox"`
	ParentThreadID  *string                 `json:"parent_thread_id,omitempty"`
	Plan            []agentsdomain.PlanStep `json:"plan,omitempty"`
	ExecutionTarget string                  `json:"execution_target,omitempty"`
	AgentProfile    string                  `json:"agent_profile,omitempty"`
	Isolation       string                  `json:"isolation,omitempty"`
	Pinned          bool                    `json:"pinned"`
	BoundPaneIDs    []string                `json:"bound_pane_ids,omitempty"`
	AgentSessionID  *string                 `json:"agent_session_id,omitempty"`
}

// The values of a Thread's `sandbox`.
const (
	threadConfined   = "confined"
	threadUnconfined = "unconfined"
)

type agentSessionFinder interface {
	AgentSessionID(threadID string) (string, bool)
}

// wireThread is toWireThread with what the daemon, not the thread's row, knows: whether a
// hosted agent launched now would be confined, and its live agent PTY session ID if any.
func (s *Server) wireThread(t agentsdomain.Thread) Thread {
	out := toWireThread(t)
	// A hosted agent, and Umbral's own thread while it is in `full-auto`, whose shell is then
	// confined (REQ-SBX-006).
	if t.Agent != "" || t.FullAuto {
		state := threadUnconfined
		if s.cfg.Sandbox.State == SandboxEnforcing {
			state = threadConfined
		}
		out.Sandbox = &state
	}
	if finder, ok := s.cfg.Terminals.(agentSessionFinder); ok {
		if sid, found := finder.AgentSessionID(t.ID); found && sid != "" {
			out.AgentSessionID = &sid
		}
	}
	return out
}

func toWireThread(t agentsdomain.Thread) Thread {
	return Thread{
		ID: t.ID, Title: t.Title, Mode: string(t.WireMode()), Model: emptyAsNull(t.Model), ModelClass: t.ModelClass,
		CWD: t.Cwd, State: string(t.State), AttentionState: t.AttentionState, Ephemeral: t.Ephemeral,
		MaxSteps: t.MaxSteps, BudgetTokens: t.BudgetTokens, TokensUsed: t.TokensUsed, CostMicroUSD: t.CostMicroUSD,
		CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt, Stalled: t.Stalled, Queued: t.Queued,
		WorkspaceID: emptyAsNull(t.WorkspaceID), WorktreeID: emptyAsNull(t.WorktreeID),
		Agent: emptyAsNull(t.Agent), EgressVisibility: t.WireEgress(),
		ParentThreadID: emptyAsNull(t.ParentThreadID), Plan: t.Plan,
		ExecutionTarget: t.EffectiveExecutionTarget(),
		AgentProfile:    t.AgentProfile,
		Isolation:       t.Isolation,
		Pinned:          t.Pinned,
		BoundPaneIDs:    t.BoundPaneIDs,
	}
}

// MessageAttachment is `attachments[]` of a Message.
type MessageAttachment struct {
	Kind           string `json:"kind"`
	Ref            string `json:"ref"`
	Bytes          int64  `json:"bytes"`
	TruncatedBytes int64  `json:"truncated_bytes"`
}

// Message is API Spec §4's Message.
type Message struct {
	ID          string              `json:"id"`
	ThreadID    string              `json:"thread_id"`
	TurnID      string              `json:"turn_id"`
	Role        string              `json:"role"`
	Content     string              `json:"content"`
	Attachments []MessageAttachment `json:"attachments"`
	CreatedAt   int64               `json:"created_at"`
}

func toWireMessage(m agentsdomain.Message) Message {
	out := Message{
		ID: m.ID, ThreadID: m.ThreadID, TurnID: m.TurnID, Role: string(m.Role), Content: m.Content,
		Attachments: []MessageAttachment{}, CreatedAt: m.CreatedAt,
	}
	for _, a := range m.Attachments {
		out.Attachments = append(out.Attachments, MessageAttachment(a))
	}
	return out
}

// ToolCall is API Spec §4's ToolCall.
type ToolCall struct {
	ID            string          `json:"id"`
	ThreadID      string          `json:"thread_id"`
	MessageID     string          `json:"message_id"`
	Tool          string          `json:"tool"`
	Risk          string          `json:"risk"`
	Args          json.RawMessage `json:"args"`
	Status        string          `json:"status"`
	ResultSummary *string         `json:"result_summary"`
	BlockID       *string         `json:"block_id"`
	StartedAt     int64           `json:"started_at"`
	EndedAt       *int64          `json:"ended_at"`
}

func toWireToolCall(c agentsdomain.ToolCall) ToolCall {
	args := c.Args
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	return ToolCall{
		ID: c.ID, ThreadID: c.ThreadID, MessageID: c.MessageID, Tool: c.Tool, Risk: c.Risk, Args: args,
		Status: string(c.Status), ResultSummary: emptyAsNull(c.ResultSummary), BlockID: emptyAsNull(c.BlockID),
		StartedAt: c.StartedAt, EndedAt: c.EndedAt,
	}
}

// The payloads of §6's thread notifications.
type threadDeltaPayload struct {
	ThreadID string `json:"thread_id"`
	TurnID   string `json:"turn_id"`
	Kind     string `json:"kind"`
	Text     string `json:"text"`
}

type turnUsage struct {
	InTokens     int64 `json:"in_tokens"`
	OutTokens    int64 `json:"out_tokens"`
	CostMicroUSD int64 `json:"cost_micro_usd"`
}

type turnFinishedPayload struct {
	ThreadID   string    `json:"thread_id"`
	TurnID     string    `json:"turn_id"`
	StopReason string    `json:"stop_reason"`
	Usage      turnUsage `json:"usage"`
}

type attentionChangedPayload struct {
	ThreadID       string `json:"thread_id"`
	AttentionState string `json:"attention_state"`
}

// threadStalledPayload is §6's `thread.stalled` (REQ-AUT-008).
type threadStalledPayload struct {
	ThreadID  string `json:"thread_id"`
	TurnID    string `json:"turn_id"`
	IdleMS    int64  `json:"idle_ms"`
	LastEvent string `json:"last_event"`
}

type contextCompactedPayload struct {
	ThreadID     string `json:"thread_id"`
	BeforeTokens int64  `json:"before_tokens"`
	AfterTokens  int64  `json:"after_tokens"`
}

// fieldThreadID is the parameter every thread method but create names.
const fieldThreadID = "thread_id"

// hasThreads is `threads`'s availability.
func hasThreads(cfg Config) bool { return cfg.Threads != nil }

func threads(c *conn) (agentsports.Threads, error) {
	if c.server.cfg.Threads == nil {
		return nil, fmt.Errorf("%w: the agent runtime is not wired in", ErrNotImplemented)
	}
	return c.server.cfg.Threads, nil
}

// threadMethods is §5.19–§5.23. §2's `cli` row gives `umb` thread.create, thread.send,
// thread.cancel and thread.get — what `umb ai` and `umb thread` need: start a thread, read what
// it answered, stop it — and not list, update or focus: `umb` must not, for one, switch a
// thread to `auto-edit`, and it views nothing.
func threadMethods() map[string]method {
	return map[string]method{
		"thread.create": {handle: handleThreadCreate, params: createThreadParams{}, result: createThreadResult{}},
		"thread.send":   {handle: handleThreadSend, params: sendParams{}, result: sendResult{}},
		"thread.cancel": {handle: handleThreadCancel, params: cancelThreadParams{}, result: cancelResult{}},
		"thread.get":    {handle: handleThreadGet, kinds: treeClients, params: getThreadParams{}, result: threadResult{}},
		"thread.list":   {handle: handleThreadList, kinds: interactiveClients, params: listThreadsParams{}, result: threadListResult{}},
		"thread.update": {handle: handleThreadUpdate, userOnly: true, kinds: interactiveClients, params: updateThreadParams{}, result: Thread{}},
		"thread.focus":  {handle: handleThreadFocus, kinds: interactiveClients, params: focusThreadParams{}, result: emptyResult{}},
		"thread.delete": {handle: handleThreadDelete, userOnly: true, kinds: treeClients, params: threadIDParams{}, result: threadDeleteResult{}},
		// The take-over chord's two halves (REQ-FTU-002): refused to an agent's terminal, which
		// must not hand itself its terminal back.
		"thread.take_over":      {handle: handleThreadTakeOver, userOnly: true, kinds: interactiveClients, available: hasTerminals, params: threadIDParams{}, result: takeOverResult{}},
		"thread.hand_back":      {handle: handleThreadHandBack, userOnly: true, kinds: interactiveClients, available: hasTerminals, params: threadIDParams{}, result: emptyResult{}},
		"thread.plan.get":       {handle: handleThreadPlanGet, kinds: treeClients, params: threadIDParams{}, result: threadPlanResult{}},
		"thread.fork":           {handle: handleThreadFork, kinds: treeClients, params: forkThreadParams{}, result: Thread{}},
		"thread.compact":        {handle: handleThreadCompact, userOnly: true, kinds: treeClients, params: compactThreadParams{}, result: compactThreadResult{}},
		"thread.context":        {handle: handleThreadContext, kinds: treeClients, params: threadIDParams{}, result: threadContextResult{}},
		"thread.panes.list":     {handle: handleThreadPanesList, kinds: treeClients, params: threadIDParams{}, result: threadPanesResult{}},
		"thread.panes.attach":   {handle: handleThreadPanesAttach, userOnly: true, kinds: treeClients, params: threadPanesAttachParams{}, result: threadPanesResult{}},
		"thread.panes.detach":   {handle: handleThreadPanesDetach, userOnly: true, kinds: treeClients, params: threadPanesDetachParams{}, result: threadPanesResult{}},
		"thread.artifacts.list": {handle: handleThreadArtifactsList, kinds: treeClients, params: threadIDParams{}, result: threadArtifactsResult{}},
	}
}

type compactThreadParams struct {
	ThreadID string `json:"thread_id"`
	Focus    string `json:"focus,omitempty" api:"optional"`
}

type compactThreadResult struct {
	BeforeTokens   int64  `json:"before_tokens"`
	AfterTokens    int64  `json:"after_tokens"`
	Compacted      bool   `json:"compacted"`
	SummaryPreview string `json:"summary_preview,omitempty"`
}

func handleThreadCompact(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Threads == nil {
		return nil, fmt.Errorf("%w: thread.compact", ErrNotImplemented)
	}
	ct, ok := c.server.cfg.Threads.(agentsports.CompactThreads)
	if !ok {
		return nil, fmt.Errorf("%w: thread.compact", ErrNotImplemented)
	}
	var p compactThreadParams
	if err := decode(raw, &p, "thread.compact"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ThreadID) == "" {
		return nil, ValidationError("thread_id is required", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	res, err := ct.Compact(ctx, agentsports.CompactParams{ThreadID: p.ThreadID, Focus: p.Focus})
	if err != nil {
		return nil, err
	}
	return compactThreadResult{
		BeforeTokens:   res.BeforeTokens,
		AfterTokens:    res.AfterTokens,
		Compacted:      res.Compacted,
		SummaryPreview: res.SummaryPreview,
	}, nil
}

// ContextCategory is one token-usage bucket in `thread.context` (API §5.60, REQ-CTX-008).
type ContextCategory struct {
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	Tokens  int64   `json:"tokens"`
	Percent float64 `json:"percent"`
}

// ContextFileEntry is one loaded skill, rules file, or workspace item in `thread.context`.
type ContextFileEntry struct {
	Kind           string `json:"kind"`
	Name           string `json:"name"`
	Path           string `json:"path"`
	Detail         string `json:"detail,omitempty"`
	Tokens         int64  `json:"tokens"`
	Lines          int    `json:"lines,omitempty"`
	TruncatedBytes int64  `json:"truncated_bytes,omitempty"`
}

// ContextSubagentEntry summarizes one child subagent thread in `thread.context` (REQ-AGP-006).
type ContextSubagentEntry struct {
	ThreadID     string `json:"thread_id"`
	Title        string `json:"title"`
	AgentProfile string `json:"agent_profile,omitempty"`
	Model        string `json:"model"`
	ModelClass   string `json:"model_class,omitempty"`
	WorktreeID   string `json:"worktree_id,omitempty"`
	State        string `json:"state"`
	TokensUsed   int64  `json:"tokens_used"`
	CostMicroUSD int64  `json:"cost_micro_usd"`
}

type threadContextResult struct {
	ThreadID              string                 `json:"thread_id"`
	AgentProfile          string                 `json:"agent_profile,omitempty"`
	Model                 string                 `json:"model"`
	ModelClass            string                 `json:"model_class"`
	WindowTokens          int64                  `json:"window_tokens"`
	UsedTokens            int64                  `json:"used_tokens"`
	FreeTokens            int64                  `json:"free_tokens"`
	UsedPercent           float64                `json:"used_percent"`
	ReserveTokens         int64                  `json:"reserve_tokens"`
	AutoCompactTokens     int64                  `json:"auto_compact_tokens"`
	AutoCompactPercent    float64                `json:"auto_compact_percent"`
	AutoCompactConfigured bool                   `json:"auto_compact_configured"`
	ThreadBudgetTokens    int64                  `json:"thread_budget_tokens"`
	ThreadTokensUsed      int64                  `json:"thread_tokens_used"`
	Categories            []ContextCategory      `json:"categories"`
	SkillFiles            []ContextFileEntry     `json:"skill_files"`
	SystemFiles           []ContextFileEntry     `json:"system_files"`
	WorkspaceFiles        []ContextFileEntry     `json:"workspace_files"`
	Subagents             []ContextSubagentEntry `json:"subagents,omitempty"`
}

func handleThreadContext(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Threads == nil {
		return nil, fmt.Errorf("%w: thread.context", ErrNotImplemented)
	}
	it, ok := c.server.cfg.Threads.(agentsports.InspectContextThreads)
	if !ok {
		return nil, fmt.Errorf("%w: thread.context", ErrNotImplemented)
	}
	var p threadIDParams
	if err := decode(raw, &p, "thread.context"); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.ThreadID) == "" {
		return nil, ValidationError("thread_id is required", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	res, err := it.InspectContext(ctx, p.ThreadID)
	if err != nil {
		return nil, err
	}
	cats := make([]ContextCategory, 0, len(res.Categories))
	for _, cat := range res.Categories {
		cats = append(cats, ContextCategory{
			Key:     cat.Key,
			Label:   cat.Label,
			Tokens:  cat.Tokens,
			Percent: cat.Percent,
		})
	}
	subs := make([]ContextSubagentEntry, 0, len(res.Subagents))
	for _, s := range res.Subagents {
		subs = append(subs, ContextSubagentEntry{
			ThreadID:     s.ThreadID,
			Title:        s.Title,
			AgentProfile: s.AgentProfile,
			Model:        s.Model,
			ModelClass:   s.ModelClass,
			WorktreeID:   s.WorktreeID,
			State:        s.State,
			TokensUsed:   s.TokensUsed,
			CostMicroUSD: s.CostMicroUSD,
		})
	}
	return threadContextResult{
		ThreadID:              res.ThreadID,
		AgentProfile:          res.AgentProfile,
		Model:                 res.Model,
		ModelClass:            res.ModelClass,
		WindowTokens:          res.WindowTokens,
		UsedTokens:            res.UsedTokens,
		FreeTokens:            res.FreeTokens,
		UsedPercent:           res.UsedPercent,
		ReserveTokens:         res.ReserveTokens,
		AutoCompactTokens:     res.AutoCompactTokens,
		AutoCompactPercent:    res.AutoCompactPercent,
		AutoCompactConfigured: res.AutoCompactConfigured,
		ThreadBudgetTokens:    res.ThreadBudgetTokens,
		ThreadTokensUsed:      res.ThreadTokensUsed,
		Categories:            cats,
		SkillFiles:            wireContextFiles(res.SkillFiles),
		SystemFiles:           wireContextFiles(res.SystemFiles),
		WorkspaceFiles:        wireContextFiles(res.WorkspaceFiles),
		Subagents:             subs,
	}, nil
}

func wireContextFiles(in []agentsports.ContextFileEntry) []ContextFileEntry {
	out := make([]ContextFileEntry, 0, len(in))
	for _, f := range in {
		out = append(out, ContextFileEntry{
			Kind:           f.Kind,
			Name:           f.Name,
			Path:           f.Path,
			Detail:         f.Detail,
			Tokens:         f.Tokens,
			Lines:          f.Lines,
			TruncatedBytes: f.TruncatedBytes,
		})
	}
	return out
}

type forkThreadParams struct {
	ThreadID string `json:"thread_id"`
	Step     int    `json:"step,omitempty"`
	Title    string `json:"title,omitempty"`
}

func handleThreadFork(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Threads == nil {
		return nil, fmt.Errorf("%w: thread.fork", ErrNotImplemented)
	}
	ft, ok := c.server.cfg.Threads.(agentsports.ForkThreads)
	if !ok {
		return nil, fmt.Errorf("%w: thread.fork", ErrNotImplemented)
	}
	var p forkThreadParams
	if err := decode(raw, &p, "thread.fork"); err != nil {
		return nil, err
	}
	if p.ThreadID == "" {
		return nil, ValidationError("thread_id is required", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	if p.Step < 0 {
		return nil, ValidationError("step must be >= 0", ErrorField{Field: "step", Issue: "range"})
	}
	th, err := ft.Fork(ctx, agentsports.ForkParams{ThreadID: p.ThreadID, Step: p.Step, Title: p.Title})
	if err != nil {
		return nil, err
	}
	return c.server.wireThread(th), nil
}

type threadPlanResult struct {
	ThreadID string                  `json:"thread_id"`
	Steps    []agentsdomain.PlanStep `json:"steps"`
}

func handleThreadPlanGet(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	if c.server.cfg.Threads == nil {
		return nil, fmt.Errorf("%w: thread.plan.get", ErrNotImplemented)
	}
	pt, ok := c.server.cfg.Threads.(agentsports.PlanThreads)
	if !ok {
		return nil, fmt.Errorf("%w: thread.plan.get", ErrNotImplemented)
	}
	var p threadIDParams
	if err := decode(raw, &p, "thread.plan.get"); err != nil {
		return nil, err
	}
	if p.ThreadID == "" {
		return nil, ValidationError("thread_id is required", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	steps, err := pt.Plan(ctx, p.ThreadID)
	if err != nil {
		return nil, err
	}
	if steps == nil {
		steps = []agentsdomain.PlanStep{}
	}
	return threadPlanResult{ThreadID: p.ThreadID, Steps: steps}, nil
}

// hasTerminals is take-over's availability: the agent runtime and the sessions module's
// terminal owner.
func hasTerminals(cfg Config) bool { return cfg.Threads != nil && cfg.Terminals != nil }

type threadIDParams struct {
	ThreadID string `json:"thread_id"`
}

// takeOverResult is thread.take_over's answer: the session the client now types into.
type takeOverResult struct {
	SessionID string `json:"session_id"`
}

// terminalThread reads a take-over's thread id and checks the thread exists.
func terminalThread(ctx context.Context, c *conn, raw json.RawMessage, method string) (string, error) {
	svc, err := threads(c)
	if err != nil {
		return "", err
	}
	if c.server.cfg.Terminals == nil {
		return "", fmt.Errorf("%w: the sessions module is not wired in", ErrNotImplemented)
	}
	var p threadIDParams
	if err := decode(raw, &p, method); err != nil {
		return "", err
	}
	if p.ThreadID == "" {
		return "", ValidationError("thread_id is required", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	if _, err := svc.Get(ctx, p.ThreadID); err != nil {
		return "", err
	}
	return p.ThreadID, nil
}

// handleThreadTakeOver is thread.take_over (REQ-FTU-002): the thread's PTY's input moves to the
// user at once, and the agent's next terminal_interact call reads taken_over.
func handleThreadTakeOver(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	threadID, err := terminalThread(ctx, c, raw, "thread.take_over")
	if err != nil {
		return nil, err
	}
	sessionID, err := c.server.cfg.Terminals.TakeOver(ctx, threadID, c.connectionID)
	if err != nil {
		return nil, err
	}
	c.holdsTerminal.Store(true)
	return takeOverResult{SessionID: sessionID}, nil
}

// handleThreadHandBack is thread.hand_back: the input goes back to the agent.
func handleThreadHandBack(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	threadID, err := terminalThread(ctx, c, raw, "thread.hand_back")
	if err != nil {
		return nil, err
	}
	if err := c.server.cfg.Terminals.HandBack(ctx, threadID); err != nil {
		return nil, err
	}
	return emptyResult{}, nil
}

type createThreadParams struct {
	Mode         string `json:"mode" api:"optional"`
	Model        string `json:"model" api:"optional"`
	ModelClass   string `json:"model_class" api:"optional"`
	CWD          string `json:"cwd"`
	Title        string `json:"title" api:"optional"`
	Ephemeral    bool   `json:"ephemeral" api:"optional"`
	MaxSteps     int    `json:"max_steps" api:"optional"`
	BudgetTokens int64  `json:"budget_tokens" api:"optional"`
	// Workspace is the workspace the thread belongs to (REQ-ORC-003); Worktree makes its
	// worktree with it (REQ-WT-001).
	Workspace string `json:"workspace" api:"optional"`
	Worktree  bool   `json:"worktree" api:"optional"`
	// Agent hosts the thread in an `[[acp.agents]]` entry (REQ-ACP-001).
	Agent string `json:"agent" api:"optional"`
	// ExecutionTarget selects where agent tools execute ("local" or "ssh:<name>", DD-032).
	ExecutionTarget string `json:"execution_target" api:"optional"`
	// AgentProfile selects a declarative agent profile (DD-038, REQ-AGP-001/002).
	AgentProfile string `json:"agent_profile" api:"optional"`
	// Isolation selects "inherit" or "worktree" (DD-039, REQ-WT-009).
	Isolation string `json:"isolation" api:"optional"`
	// PaneIDs optionally links one or more user terminal panes to this thread on creation (DD-042, REQ-ORC-006).
	PaneIDs []string `json:"pane_ids" api:"optional"`
}

func handleThreadCreate(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := threads(c)
	if err != nil {
		return nil, err
	}
	var p createThreadParams
	if err := decode(raw, &p, "thread.create"); err != nil {
		return nil, err
	}
	if p.CWD == "" && !strings.HasPrefix(p.ExecutionTarget, "ssh:") {
		return nil, ValidationError("cwd is required", ErrorField{Field: "cwd", Issue: requiredTag})
	}
	if p.Worktree && !hasWorktrees(c.server.cfg) {
		return nil, fmt.Errorf("%w: thread.create's worktree: the worktree engine is not wired in", ErrNotImplemented)
	}
	if p.Workspace != "" {
		if err := openWorkspace(ctx, c, p.Workspace); err != nil {
			return nil, err
		}
	}
	t, err := svc.Create(ctx, agentsdomain.CreateParams{
		Mode: secdomain.Mode(p.Mode), Model: p.Model, ModelClass: p.ModelClass, Cwd: p.CWD, Title: p.Title,
		Ephemeral: p.Ephemeral, MaxSteps: p.MaxSteps, BudgetTokens: p.BudgetTokens,
		Workspace: p.Workspace, Worktree: p.Worktree, Agent: p.Agent,
		ExecutionTarget: p.ExecutionTarget, AgentProfile: p.AgentProfile, Isolation: p.Isolation,
		PaneIDs: p.PaneIDs,
	})
	if err != nil {
		return nil, err
	}
	result := createThreadResult{Thread: c.server.wireThread(t)}
	if t.WorktreeRefusal != nil {
		var data errorData
		worktreeErrorData(t.WorktreeRefusal, &data)
		// The engine's own refusal, without the runtime's wrapping, is what the user reads.
		msg := t.WorktreeRefusal.Error()
		var refusal *wtdomain.Refusal
		if errors.As(t.WorktreeRefusal, &refusal) {
			msg = refusal.Error()
		}
		result.WorktreeRefused = &WorktreeRefusal{Reason: data.Reason, Message: msg}
	}
	if t.AgentUnavailable != nil {
		result.AgentUnavailable = agentUnavailable(t.AgentUnavailable)
	}
	return result, nil
}

// agentUnavailable is `agent_unavailable` of thread.create: why the thread's agent did not
// start once the thread was written. A refusal keeps its reason; anything else is
// `launch_failed`.
func agentUnavailable(err error) *AgentUnavailable {
	var refusal *agentsports.AgentRefusal
	if errors.As(err, &refusal) {
		return &AgentUnavailable{Reason: refusal.Reason, Message: refusal.Detail}
	}
	return &AgentUnavailable{Reason: reasonLaunchFailed, Message: err.Error()}
}

// reasonLaunchFailed is an agent that could not be started or did not complete its handshake.
const reasonLaunchFailed = "launch_failed"

// AgentUnavailable is `agent_unavailable` of thread.create (REQ-ACP-001): the thread exists,
// its agent is not running, and the next thread.send launches it again.
type AgentUnavailable struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// createThreadResult is thread.create's answer: the Thread, and why it has no worktree when
// one was asked for and git refused it (§5.19, REQ-WT-008).
type createThreadResult struct {
	Thread
	WorktreeRefused  *WorktreeRefusal  `json:"worktree_refused,omitempty"`
	AgentUnavailable *AgentUnavailable `json:"agent_unavailable,omitempty"`
}

// WorktreeRefusal is `worktree_refused` of thread.create: the reason worktree.create would have
// answered in `data.reason`, and its message.
type WorktreeRefusal struct {
	Reason  string `json:"reason"`
	Message string `json:"message"`
}

// openWorkspace refuses a workspace that is not open: a thread belongs to one the user can see.
func openWorkspace(ctx context.Context, c *conn, id string) error {
	if c.server.cfg.Workspaces == nil {
		return fmt.Errorf("%w: thread.create's workspace: the workspace tree is not wired in", ErrNotImplemented)
	}
	open, err := c.server.cfg.Workspaces.ListWorkspaces(ctx)
	if err != nil {
		return err
	}
	for _, w := range open {
		if w.ID == id {
			return nil
		}
	}
	return ValidationError(fmt.Sprintf("workspace %q is not open", id), ErrorField{Field: "workspace", Issue: "unknown"})
}

// sendAttachment is one of thread.send's attachments: a `ref`, or for `stdin` the data
// inline (API §5.20). DataB64 is a pointer because an empty stdin is still data, and only
// an absent field is no data.
type sendAttachment struct {
	Kind      string  `json:"kind"`
	Ref       string  `json:"ref" api:"optional"`
	DataB64   *string `json:"data_b64" api:"optional"`
	Truncated bool    `json:"truncated" api:"optional"`
}

// kindStdin, kindImage, kindAudio, and kindVideo are the attachment kinds that may carry
// inline data_b64.
const (
	kindStdin = "stdin"
	kindImage = "image"
	kindAudio = "audio"
	kindVideo = "video"

	issueUnsupported = "unsupported"
	issueTooLarge    = "too_large"
	issueInvalid     = "invalid"
)

type sendParams struct {
	ThreadID    string           `json:"thread_id"`
	Text        string           `json:"text"`
	Attachments []sendAttachment `json:"attachments" api:"optional"`
	ClientMsgID string           `json:"client_msg_id" api:"optional"`
	Wait        json.RawMessage  `json:"wait" api:"optional"`
}

// sendWait is thread.send's optional `wait` (API §5.20).
type sendWait struct {
	Until     []string `json:"until"`
	TimeoutMS int64    `json:"timeout_ms"`
}

type sendResult struct {
	TurnID    string `json:"turn_id"`
	MessageID string `json:"message_id"`
	// FinalState is present only when the send brought a wait (API §5.20).
	FinalState *string `json:"final_state,omitempty" api:"optional"`
}

func handleThreadSend(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := threads(c)
	if err != nil {
		return nil, err
	}
	var p sendParams
	if err := decode(raw, &p, "thread.send"); err != nil {
		return nil, err
	}
	if p.ThreadID == "" {
		return nil, ValidationError("thread_id is required", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	// A wait is validated and subscribed before anything is sent, so an invalid one sends
	// nothing and a valid one misses none of the turn's events (REQ-AUT-001).
	var wait waitsports.ThreadWait
	if len(p.Wait) > 0 && string(p.Wait) != jsonNull {
		if c.server.cfg.Waits == nil {
			return nil, fmt.Errorf("%w: thread.send's wait: the wait engine is not wired in", ErrNotImplemented)
		}
		var w sendWait
		if err := decode(p.Wait, &w, "thread.send's wait"); err != nil {
			return nil, err
		}
		if wait, err = c.server.cfg.Waits.Thread(ctx, c.connectionID, p.ThreadID, w.Until, w.TimeoutMS); err != nil {
			return nil, err
		}
	}
	fromAgent := c.fromAgent()
	refs, err := sendAttachments(p.Attachments, fromAgent)
	if err != nil {
		if wait != nil {
			wait.Close()
		}
		return nil, err
	}
	if fromAgent && len(refs) > 0 {
		if err := validateAgentAttachments(ctx, svc, p.ThreadID, refs); err != nil {
			if wait != nil {
				wait.Close()
			}
			return nil, err
		}
	}
	res, err := svc.Send(ctx, agentsports.SendParams{
		ThreadID: p.ThreadID, Text: p.Text, Attachments: refs, ClientMsgID: p.ClientMsgID,
		RejectBlocked: wait != nil, Tainted: fromAgent && len(refs) > 0,
	})
	if err != nil {
		if wait != nil {
			wait.Close()
		}
		return nil, err
	}
	if wait == nil {
		return sendResult{TurnID: res.TurnID, MessageID: res.MessageID}, nil
	}
	// One ordered submission (DD-011): the wait is pinned to the turn this send started — or
	// the one its repeated client_msg_id names — before the next request is read.
	wait.Pin(res.TurnID)
	return deferred(func(ctx context.Context) (any, error) {
		got, err := wait.Wait(ctx)
		if err != nil {
			return nil, err
		}
		state := string(got.State)
		return sendResult{TurnID: res.TurnID, MessageID: res.MessageID, FinalState: &state}, nil
	}), nil
}

// Strict attachment bounds for agent-terminal peers (REQ-SEC-031).
const (
	maxAgentAttachments = 8
	maxAgentStdinBytes  = 64 << 10
)

// sendAttachments checks thread.send's attachments and decodes a `stdin` one's data. A
// `stdin` attachment carries `data_b64` and nothing else, at most MaxStdinBytes of it once
// decoded (or maxAgentStdinBytes from an agent-terminal peer), and comes once per message;
// every other kind carries a `ref` and nothing else.
func sendAttachments(in []sendAttachment, fromAgent bool) ([]agentsports.AttachmentRef, error) {
	if fromAgent && len(in) > maxAgentAttachments {
		return nil, ValidationError(fmt.Sprintf("an agent terminal may attach at most %d items", maxAgentAttachments),
			ErrorField{Field: "attachments", Issue: "too_many"})
	}
	stdinLimit := agentsports.MaxStdinBytes
	if fromAgent {
		stdinLimit = maxAgentStdinBytes
	}
	refs := make([]agentsports.AttachmentRef, 0, len(in))
	stdin := false
	imageCount := 0
	audioCount := 0
	videoCount := 0
	var imageTotalBytes int64
	var mediaTotalBytes int64
	for i, a := range in {
		field := fmt.Sprintf("attachments[%d]", i)
		if a.Kind == kindImage || a.Kind == kindAudio || a.Kind == kindVideo {
			var (
				maxCount int
				maxBytes int64
				sniff    func([]byte) (string, error)
				issueTag string
				curCount int
			)
			switch a.Kind {
			case kindImage:
				imageCount++
				curCount = imageCount
				maxCount = ctxdomain.MaxTurnImages
				maxBytes = ctxdomain.MaxImageBytes
				sniff = ctxdomain.SniffImageMIME
				issueTag = "unsupported_image"
			case kindAudio:
				audioCount++
				curCount = audioCount
				maxCount = ctxdomain.MaxTurnAudio
				maxBytes = ctxdomain.MaxAudioBytes
				sniff = ctxdomain.SniffAudioMIME
				issueTag = "unsupported_audio"
			case kindVideo:
				videoCount++
				curCount = videoCount
				maxCount = ctxdomain.MaxTurnVideo
				maxBytes = ctxdomain.MaxVideoBytes
				sniff = ctxdomain.SniffVideoMIME
				issueTag = "unsupported_video"
			}
			if curCount > maxCount {
				return nil, ValidationError(fmt.Sprintf("a message may attach at most %d %s items", maxCount, a.Kind),
					ErrorField{Field: field, Issue: "too_many"})
			}
			if a.Truncated {
				return nil, ValidationError(fmt.Sprintf("a %s attachment cannot be truncated", a.Kind), ErrorField{Field: field, Issue: issueUnsupported})
			}
			if a.DataB64 != nil {
				if int64(base64.StdEncoding.DecodedLen(len(*a.DataB64))) > maxBytes+2 {
					return nil, ValidationError(fmt.Sprintf("%s is over %d bytes", a.Kind, maxBytes),
						ErrorField{Field: field, Issue: issueTooLarge})
				}
				data, err := base64.StdEncoding.DecodeString(*a.DataB64)
				if err != nil {
					return nil, ValidationError("data_b64 is not base64", ErrorField{Field: field + "." + fieldDataB64, Issue: issueInvalid})
				}
				mime, err := sniff(data)
				if err != nil {
					return nil, ValidationError(err.Error(), ErrorField{Field: field, Issue: issueTag})
				}
				if a.Kind == kindImage {
					imageTotalBytes += int64(len(data))
					if imageTotalBytes > ctxdomain.MaxTurnImageTotalBytes {
						return nil, ValidationError(fmt.Sprintf("total image attachments exceed %d bytes", ctxdomain.MaxTurnImageTotalBytes),
							ErrorField{Field: field, Issue: issueTooLarge})
					}
				}
				mediaTotalBytes += int64(len(data))
				if mediaTotalBytes > ctxdomain.MaxTurnMediaTotalBytes {
					return nil, ValidationError(fmt.Sprintf("total media attachments exceed %d bytes", ctxdomain.MaxTurnMediaTotalBytes),
						ErrorField{Field: field, Issue: issueTooLarge})
				}
				refLabel := a.Ref
				if refLabel == "" {
					refLabel = a.Kind
				}
				refs = append(refs, agentsports.AttachmentRef{Kind: a.Kind, Ref: refLabel, Data: data, MimeType: mime})
				continue
			}
			if a.Ref == "" {
				return nil, ValidationError(fmt.Sprintf("a %s attachment needs ref or data_b64", a.Kind), ErrorField{Field: field, Issue: issueUnsupported})
			}
			refs = append(refs, agentsports.AttachmentRef{Kind: a.Kind, Ref: a.Ref})
			continue
		}
		if a.Kind != kindStdin {
			if a.DataB64 != nil || a.Truncated || a.Ref == "" {
				return nil, ValidationError("only stdin and media attachments carry data; any other needs a ref",
					ErrorField{Field: field, Issue: issueUnsupported})
			}
			refs = append(refs, agentsports.AttachmentRef{Kind: a.Kind, Ref: a.Ref})
			continue
		}
		switch {
		case stdin:
			return nil, ValidationError("a message has at most one stdin attachment", ErrorField{Field: field, Issue: "duplicate"})
		case a.DataB64 == nil || a.Ref != "":
			return nil, ValidationError("a stdin attachment carries data_b64 and no ref", ErrorField{Field: field, Issue: issueUnsupported})
		case base64.StdEncoding.DecodedLen(len(*a.DataB64)) > stdinLimit+2:
			// Refused before decoding: a frame can hold 64 MiB.
			return nil, ValidationError(fmt.Sprintf("stdin is over %d bytes", stdinLimit), ErrorField{Field: field, Issue: issueTooLarge})
		}
		data, err := base64.StdEncoding.DecodeString(*a.DataB64)
		if err != nil {
			return nil, ValidationError("data_b64 is not base64", ErrorField{Field: field + "." + fieldDataB64, Issue: issueInvalid})
		}
		if len(data) > stdinLimit {
			return nil, ValidationError(fmt.Sprintf("stdin is over %d bytes", stdinLimit), ErrorField{Field: field, Issue: issueTooLarge})
		}
		if data == nil {
			data = []byte{}
		}
		stdin = true
		refs = append(refs, agentsports.AttachmentRef{Kind: kindStdin, Data: data, Truncated: a.Truncated})
	}
	return refs, nil
}

func isFileBackedMedia(r agentsports.AttachmentRef) bool {
	return (r.Kind == kindImage || r.Kind == kindAudio || r.Kind == kindVideo) && len(r.Data) == 0
}

// validateAgentAttachments enforces REQ-SEC-031: file, directory, and file-backed media
// attachments submitted by an agent-terminal peer must resolve inside the thread's CWD and
// must never target Umbral state/config/runtime directories or user credential stores (~/.ssh, ~/.gnupg).
func validateAgentAttachments(ctx context.Context, svc agentsports.Threads, threadID string, refs []agentsports.AttachmentRef) error {
	needsFS := false
	for _, r := range refs {
		if r.Kind == "file" || r.Kind == "dir" || isFileBackedMedia(r) {
			needsFS = true
			break
		}
	}
	if !needsFS {
		return nil
	}
	th, err := svc.Get(ctx, threadID)
	if err != nil {
		return err
	}
	if th.Cwd == "" {
		return fmt.Errorf("%w: thread has no cwd for agent attachment scope", ErrPermissionDenied)
	}
	realCWD := resolveAboveSymlinks(th.Cwd)
	protected := agentProtectedAttachmentDirs()
	for _, r := range refs {
		if r.Kind != "file" && r.Kind != "dir" && !isFileBackedMedia(r) {
			continue
		}
		if strings.ContainsRune(r.Ref, '\x00') {
			return ValidationError("attachment ref contains NUL byte", ErrorField{Field: "attachments", Issue: "nul_byte"})
		}
		candidate := r.Ref
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(th.Cwd, candidate)
		}
		resolved := resolveAboveSymlinks(candidate)
		if !isPathWithin(realCWD, resolved) {
			return fmt.Errorf("%w: agent attachment %q escapes thread cwd", ErrPermissionDenied, r.Ref)
		}
		for _, dir := range protected {
			if isPathWithin(dir, resolved) {
				return fmt.Errorf("%w: agent attachment %q targets protected state or credentials", ErrPermissionDenied, r.Ref)
			}
		}
	}
	return nil
}

func agentProtectedAttachmentDirs() []string {
	var raw []string
	if d, err := config.Dir(); err == nil && d != "" {
		raw = append(raw, d)
	}
	if d, err := config.RuntimeDir(); err == nil && d != "" {
		raw = append(raw, d)
	}
	if xdgData := os.Getenv("XDG_DATA_HOME"); xdgData != "" {
		raw = append(raw, filepath.Join(xdgData, "umbral"))
	} else if home, err := os.UserHomeDir(); err == nil && home != "" {
		raw = append(raw, filepath.Join(home, ".local", "share", "umbral"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		raw = append(raw, filepath.Join(home, ".ssh"), filepath.Join(home, ".gnupg"))
	}
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		out = append(out, resolveAboveSymlinks(p))
	}
	return out
}

func resolveAboveSymlinks(path string) string {
	path = filepath.Clean(path)
	var rest []string
	for d := path; ; {
		if real, err := filepath.EvalSymlinks(d); err == nil {
			return filepath.Join(append([]string{real}, rest...)...)
		}
		parent := filepath.Dir(d)
		if parent == d {
			return path
		}
		rest = append([]string{filepath.Base(d)}, rest...)
		d = parent
	}
}

func isPathWithin(root, target string) bool {
	if root == "" || target == "" {
		return false
	}
	r, t := filepath.Clean(root), filepath.Clean(target)
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		r, t = strings.ToLower(r), strings.ToLower(t)
	}
	rel, err := filepath.Rel(r, t)
	return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))))
}

type getThreadParams struct {
	ThreadID        string `json:"thread_id"`
	IncludeMessages bool   `json:"include_messages" api:"optional"`
	Limit           int    `json:"limit" api:"optional"`
	Cursor          string `json:"cursor" api:"optional"`
}

// ThreadArtifact is API §4 / §5.66's downloadable deliverable produced by a thread (DD-043).
type ThreadArtifact struct {
	ID          string `json:"id"`
	ThreadID    string `json:"thread_id"`
	MessageID   string `json:"message_id,omitempty"`
	Title       string `json:"title"`
	Kind        string `json:"kind"`
	MimeType    string `json:"mime_type"`
	Filename    string `json:"filename"`
	StoragePath string `json:"storage_path"`
	SourcePath  string `json:"source_path,omitempty"`
	Bytes       int64  `json:"bytes"`
	SHA256      string `json:"sha256"`
	CreatedAt   int64  `json:"created_at"`
}

type threadArtifactsResult struct {
	ThreadID  string           `json:"thread_id"`
	Artifacts []ThreadArtifact `json:"artifacts"`
}

type threadArtifactCreatedPayload struct {
	ThreadID string         `json:"thread_id"`
	Artifact ThreadArtifact `json:"artifact"`
}

type threadAutoContinuedPayload struct {
	ParentThreadID string `json:"parent_thread_id"`
	ChildThreadID  string `json:"child_thread_id"`
	RootThreadID   string `json:"root_thread_id"`
	Hop            int    `json:"hop"`
	MaxHops        int    `json:"max_hops"`
	Reason         string `json:"reason"`
}

func toWireArtifact(a agentsdomain.Artifact) ThreadArtifact {
	return ThreadArtifact{
		ID:          a.ID,
		ThreadID:    a.ThreadID,
		MessageID:   a.MessageID,
		Title:       a.Title,
		Kind:        string(a.Kind),
		MimeType:    a.MimeType,
		Filename:    a.Filename,
		StoragePath: a.StoragePath,
		SourcePath:  a.SourcePath,
		Bytes:       a.Bytes,
		SHA256:      a.SHA256,
		CreatedAt:   a.CreatedAt,
	}
}

func toWireArtifacts(in []agentsdomain.Artifact) []ThreadArtifact {
	out := make([]ThreadArtifact, 0, len(in))
	for _, a := range in {
		out = append(out, toWireArtifact(a))
	}
	return out
}

// threadResult is thread.get's answer: the Thread and, when asked for, a page of its
// messages, oldest first (API §5.23), plus any published deliverables (API §5.66).
type threadResult struct {
	Thread
	Messages   *[]Message       `json:"messages,omitempty"`
	NextCursor *string          `json:"next_cursor,omitempty"`
	Artifacts  []ThreadArtifact `json:"artifacts,omitempty"`
}

const (
	defaultMessagePage = 100
	maxMessagePage     = 1000
)

func handleThreadGet(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := threads(c)
	if err != nil {
		return nil, err
	}
	var p getThreadParams
	if err := decode(raw, &p, "thread.get"); err != nil {
		return nil, err
	}
	if p.ThreadID == "" {
		return nil, ValidationError("thread_id is required", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	if p.Limit < 0 || p.Limit > maxMessagePage {
		return nil, ValidationError(fmt.Sprintf("limit must be 1-%d", maxMessagePage), ErrorField{Field: "limit", Issue: "out_of_range"})
	}
	t, err := svc.Get(ctx, p.ThreadID)
	if err != nil {
		return nil, err
	}
	out := threadResult{Thread: c.server.wireThread(t)}
	if ops, ok := svc.(agentsports.ArtifactOps); ok {
		if arts, aerr := ops.ListArtifacts(ctx, p.ThreadID); aerr == nil && len(arts) > 0 {
			out.Artifacts = toWireArtifacts(arts)
		}
	}
	if !p.IncludeMessages {
		return out, nil
	}
	msgs, err := svc.Messages(ctx, p.ThreadID)
	if err != nil {
		return nil, err
	}
	start := 0
	if p.Cursor != "" {
		start = -1
		for i, m := range msgs {
			if m.ID == p.Cursor {
				start = i + 1
				break
			}
		}
		if start < 0 {
			return nil, ValidationError("cursor names no message of this thread", ErrorField{Field: "cursor", Issue: "unknown"})
		}
	}
	limit := p.Limit
	if limit == 0 {
		limit = defaultMessagePage
	}
	end := min(start+limit, len(msgs))
	page := make([]Message, 0, end-start)
	for _, m := range msgs[start:end] {
		page = append(page, toWireMessage(m))
	}
	out.Messages = &page
	if end < len(msgs) {
		next := msgs[end-1].ID
		out.NextCursor = &next
	}
	return out, nil
}

type listThreadsParams struct {
	WorkspaceID string `json:"workspace_id" api:"optional"`
	TabID       string `json:"tab_id" api:"optional"`
	PaneID      string `json:"pane_id" api:"optional"`
}

type threadListResult struct {
	Items []Thread `json:"items"`
}

func handleThreadList(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := threads(c)
	if err != nil {
		return nil, err
	}
	var p listThreadsParams
	if len(raw) > 0 && string(raw) != jsonNull {
		if err := decode(raw, &p, "thread.list"); err != nil {
			return nil, err
		}
	}
	var list []agentsdomain.Thread
	if ops, ok := svc.(agentsports.ThreadPaneOps); ok && (p.WorkspaceID != "" || p.TabID != "" || p.PaneID != "") {
		list, err = ops.ListThreadsFiltered(ctx, p.WorkspaceID, p.TabID, p.PaneID)
	} else {
		list, err = svc.List(ctx)
	}
	if err != nil {
		return nil, err
	}
	out := threadListResult{Items: make([]Thread, 0, len(list))}
	for _, t := range list {
		out.Items = append(out.Items, c.server.wireThread(t))
	}
	return out, nil
}

type updateThreadParams struct {
	ThreadID     string  `json:"thread_id"`
	Mode         *string `json:"mode" api:"optional"`
	Model        *string `json:"model" api:"optional"`
	Title        *string `json:"title" api:"optional"`
	BudgetTokens *int64  `json:"budget_tokens" api:"optional"`
	AgentProfile *string `json:"agent_profile" api:"optional"`
	Pinned       *bool   `json:"pinned" api:"optional"`
}

func handleThreadUpdate(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := threads(c)
	if err != nil {
		return nil, err
	}
	var p updateThreadParams
	if err := decode(raw, &p, "thread.update"); err != nil {
		return nil, err
	}
	if p.ThreadID == "" {
		return nil, ValidationError("thread_id is required", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	up := agentsdomain.UpdateParams{
		Model: p.Model, Title: p.Title, BudgetTokens: p.BudgetTokens,
		AgentProfile: p.AgentProfile, Pinned: p.Pinned,
	}
	if p.Mode != nil {
		mode := secdomain.Mode(*p.Mode)
		up.Mode = &mode
	}
	t, err := svc.Update(ctx, p.ThreadID, up)
	if err != nil {
		return nil, err
	}
	return c.server.wireThread(t), nil
}

// --- thread.panes.* & thread.delete (API v1.83 §5.65, DD-042, REQ-ORC-006, REQ-ORC-007) ---

// BoundPaneWire is API §5.65's wire representation of one user terminal pane linked to a thread.
type BoundPaneWire struct {
	PaneID         string `json:"pane_id"`
	TabID          string `json:"tab_id"`
	SessionID      string `json:"session_id,omitempty"`
	Label          string `json:"label"`
	CWD            string `json:"cwd"`
	Role           string `json:"role"`
	AttentionState string `json:"attention_state,omitempty"`
	CreatedAt      int64  `json:"created_at"`
}

type threadPanesResult struct {
	ThreadID string          `json:"thread_id"`
	Panes    []BoundPaneWire `json:"panes"`
}

type threadPanesAttachParams struct {
	ThreadID      string   `json:"thread_id"`
	PaneIDs       []string `json:"pane_ids"`
	PrimaryPaneID string   `json:"primary_pane_id" api:"optional"`
}

type threadPanesDetachParams struct {
	ThreadID string   `json:"thread_id"`
	PaneIDs  []string `json:"pane_ids"`
}

type threadDeleteResult struct {
	Deleted bool `json:"deleted"`
}

type threadDeletedPayload struct {
	ThreadID string `json:"thread_id"`
}

type threadPanesChangedPayload struct {
	ThreadID string   `json:"thread_id"`
	PaneIDs  []string `json:"pane_ids"`
}

func toWireBoundPanes(in []agentsdomain.BoundPane) []BoundPaneWire {
	out := make([]BoundPaneWire, 0, len(in))
	for _, bp := range in {
		out = append(out, BoundPaneWire{
			PaneID:         bp.PaneID,
			TabID:          bp.TabID,
			SessionID:      bp.SessionID,
			Label:          bp.Label,
			CWD:            bp.CWD,
			Role:           bp.Role,
			AttentionState: bp.AttentionState,
			CreatedAt:      bp.CreatedAt,
		})
	}
	return out
}

func threadPaneOps(c *conn) (agentsports.ThreadPaneOps, error) {
	svc, err := threads(c)
	if err != nil {
		return nil, err
	}
	ops, ok := svc.(agentsports.ThreadPaneOps)
	if !ok {
		return nil, fmt.Errorf("%w: thread pane bindings are not wired in", ErrNotImplemented)
	}
	return ops, nil
}

func handleThreadPanesList(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	ops, err := threadPaneOps(c)
	if err != nil {
		return nil, err
	}
	var p threadIDParams
	if err := decode(raw, &p, "thread.panes.list"); err != nil {
		return nil, err
	}
	if p.ThreadID == "" {
		return nil, ValidationError("thread_id is required", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	panes, err := ops.ListBoundPanes(ctx, p.ThreadID)
	if err != nil {
		return nil, err
	}
	return threadPanesResult{ThreadID: p.ThreadID, Panes: toWireBoundPanes(panes)}, nil
}

func handleThreadArtifactsList(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := threads(c)
	if err != nil {
		return nil, err
	}
	ops, ok := svc.(agentsports.ArtifactOps)
	if !ok {
		return nil, fmt.Errorf("%w: thread artifacts are not wired in", ErrNotImplemented)
	}
	var p threadIDParams
	if err := decode(raw, &p, "thread.artifacts.list"); err != nil {
		return nil, err
	}
	if p.ThreadID == "" {
		return nil, ValidationError("thread_id is required", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	arts, err := ops.ListArtifacts(ctx, p.ThreadID)
	if err != nil {
		return nil, err
	}
	return threadArtifactsResult{ThreadID: p.ThreadID, Artifacts: toWireArtifacts(arts)}, nil
}

func handleThreadPanesAttach(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	ops, err := threadPaneOps(c)
	if err != nil {
		return nil, err
	}
	var p threadPanesAttachParams
	if err := decode(raw, &p, "thread.panes.attach"); err != nil {
		return nil, err
	}
	if p.ThreadID == "" {
		return nil, ValidationError("thread_id is required", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	panes, err := ops.AttachPanes(ctx, p.ThreadID, p.PaneIDs, p.PrimaryPaneID)
	if err != nil {
		return nil, err
	}
	return threadPanesResult{ThreadID: p.ThreadID, Panes: toWireBoundPanes(panes)}, nil
}

func handleThreadPanesDetach(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	ops, err := threadPaneOps(c)
	if err != nil {
		return nil, err
	}
	var p threadPanesDetachParams
	if err := decode(raw, &p, "thread.panes.detach"); err != nil {
		return nil, err
	}
	if p.ThreadID == "" {
		return nil, ValidationError("thread_id is required", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	panes, err := ops.DetachPanes(ctx, p.ThreadID, p.PaneIDs)
	if err != nil {
		return nil, err
	}
	return threadPanesResult{ThreadID: p.ThreadID, Panes: toWireBoundPanes(panes)}, nil
}

func handleThreadDelete(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	ops, err := threadPaneOps(c)
	if err != nil {
		return nil, err
	}
	var p threadIDParams
	if err := decode(raw, &p, "thread.delete"); err != nil {
		return nil, err
	}
	if p.ThreadID == "" {
		return nil, ValidationError("thread_id is required", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	deleted, err := ops.DeleteThread(ctx, p.ThreadID)
	if err != nil {
		return nil, err
	}
	return threadDeleteResult{Deleted: deleted}, nil
}

// focusThreadParams is the schema's view of thread.focus: a pointer for its null, and
// required because a missing member is not a request to unfocus.
type focusThreadParams struct {
	ThreadID *string `json:"thread_id" api:"required"`
}

// handleThreadFocus is §5.23's thread.focus (REQ-AGT-016): the connection now views the
// thread, or none for null. The member is required, null included, so a client that forgot
// it is told rather than read as unfocusing.
func handleThreadFocus(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := threads(c)
	if err != nil {
		return nil, err
	}
	var p struct {
		ThreadID json.RawMessage `json:"thread_id"`
	}
	if err := decode(raw, &p, "thread.focus"); err != nil {
		return nil, err
	}
	if len(p.ThreadID) == 0 {
		return nil, ValidationError("thread_id is required; null focuses no thread", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	var id *string
	if err := json.Unmarshal(p.ThreadID, &id); err != nil {
		return nil, ValidationError("thread_id must be a string or null", ErrorField{Field: fieldThreadID, Issue: "type"})
	}
	threadID := ""
	if id != nil {
		threadID = *id
	}
	// Set first: the runtime may record the view and then fail to mark the thread seen, and
	// a view whose connection never forgets it would make every later turn end `idle`.
	c.viewing = true
	if err := svc.Focus(ctx, c.connectionID, threadID); err != nil {
		return nil, err
	}
	return emptyResult{}, nil
}

type cancelThreadParams struct {
	ThreadID string `json:"thread_id"`
}

// cancelResult is thread.cancel's answer: when the turn ended, null when none was running.
type cancelResult struct {
	StoppedAt *int64 `json:"stopped_at"`
}

// handleThreadCancel is §5.21 (REQ-AGT-007): it returns once the turn has ended.
func handleThreadCancel(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	svc, err := threads(c)
	if err != nil {
		return nil, err
	}
	var p cancelThreadParams
	if err := decode(raw, &p, "thread.cancel"); err != nil {
		return nil, err
	}
	if p.ThreadID == "" {
		return nil, ValidationError("thread_id is required", ErrorField{Field: fieldThreadID, Issue: requiredTag})
	}
	at, err := svc.Cancel(ctx, p.ThreadID)
	if err != nil {
		return nil, err
	}
	return cancelResult{StoppedAt: at}, nil
}

// agentsDomainError maps the agent runtime's sentinels onto §3 (API §5.20, §5.22).
func agentsDomainError(err error) (int, string, bool) {
	switch {
	case errors.Is(err, agentsdomain.ErrNotFound):
		return codeNotFound, domainNotFound, true
	case errors.Is(err, agentsdomain.ErrValidation), errors.Is(err, agentsports.ErrAgentRefused):
		return codeValidationError, domainValidationError, true
	case errors.Is(err, agentsdomain.ErrPermissionDenied):
		return codePermissionDenied, domainPermissionDenied, true
	case errors.Is(err, agentsdomain.ErrConflict):
		return codeConflict, domainConflict, true
	case errors.Is(err, agentsdomain.ErrBudgetExceeded):
		return codeBudgetExceeded, domainBudgetExceeded, true
	case errors.Is(err, agentsdomain.ErrProviderUnavailable):
		return codeProviderUnavailable, domainProviderUnavailable, true
	case errors.Is(err, agentsdomain.ErrThreadBlocked):
		return codeThreadBlocked, domainThreadBlocked, true
	default:
		return 0, "", false
	}
}
