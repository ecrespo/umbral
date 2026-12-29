// Package daemon adapts the JSON-RPC client to the narrow view the TUI model needs.
//
// It is the only place in the client that knows method names and parameter shapes, which
// is what lets the model be tested against a fake instead of a socket.
package daemon

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/ecrespo/umbral/internal/client"
	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	"github.com/ecrespo/umbral/internal/tui/ports"
)

// paramSessionID is the parameter name every session-scoped method takes (API Spec §5).
const paramSessionID = "session_id"

// paramThreadID names the thread every thread method but create takes.
const paramThreadID = "thread_id"

// snapshotFormat is the only format this client can replay (API Spec §5.11).
const snapshotFormat = "vt"

// errUnsupportedSnapshot is returned when the daemon sends a snapshot in a format this
// client cannot replay.
var errUnsupportedSnapshot = errors.New("tui: unsupported snapshot format")

// checkSnapshotFormat guards the replay. It is separate so that it can be tested without
// a socket: feeding an unknown format to a VT parser would draw garbage instead of
// reporting the mismatch, which is a failure nobody would recognise as one.
func checkSnapshotFormat(format string) error {
	if format != snapshotFormat {
		return fmt.Errorf("%w: the daemon sent %q and this client replays %q",
			errUnsupportedSnapshot, format, snapshotFormat)
	}
	return nil
}

// Daemon wraps a streaming client.
type Daemon struct {
	mu     sync.Mutex
	stream *client.Stream
	// redial dials the daemon again when the stream ends because it went away, as on a live
	// handoff (REQ-HND-001); nil leaves the end final.
	redial func(context.Context) (*client.Stream, error)
	events chan ports.Event
	// ctx ends with Close, which stops a redial in progress.
	ctx    context.Context
	cancel context.CancelFunc
}

// New starts translating the stream's notifications into events. It takes ownership: Close
// ends both.
//
// The buffer is one larger than the stream's, so the terminal event always has a slot.
// Reporting "you fell behind" on a channel that is full because the reader fell behind
// would park this goroutine forever, and the overflow the code detects would never reach
// the user.
func New(stream *client.Stream) *Daemon { return NewReconnecting(stream, nil) }

// NewReconnecting is New for a client that follows its daemon across a handoff: when the
// daemon closes the stream, redial is called within client.RedialWindow, the new stream
// replaces the old and EventReconnected tells the model to attach its panes again from fresh
// snapshots. Overflow is not followed: it is this client falling behind, not the daemon going.
func NewReconnecting(stream *client.Stream, redial func(context.Context) (*client.Stream, error)) *Daemon {
	ctx, cancel := context.WithCancel(context.Background())
	d := &Daemon{
		stream: stream,
		redial: redial,
		events: make(chan ports.Event, client.NotificationBuffer+1),
		ctx:    ctx, cancel: cancel,
	}
	go d.translate()
	return d
}

// Events is the channel the model listens on.
func (d *Daemon) Events() <-chan ports.Event { return d.events }

// Close ends the connection, and a redial in progress.
func (d *Daemon) Close() error {
	d.cancel()
	return d.current().Close()
}

// current is the stream calls go to: the one the latest connection opened.
func (d *Daemon) current() *client.Stream {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.stream
}

// CreateSession starts a shell in the daemon's default directory (API Spec §5.9).
func (d *Daemon) CreateSession(ctx context.Context, size sessdomain.Size) (sessdomain.Session, error) {
	return d.CreateSessionInCWD(ctx, size, "")
}

// CreateSessionInCWD starts a shell in cwd when non-empty (API Spec §5.9, REQ-TUI-014).
func (d *Daemon) CreateSessionInCWD(ctx context.Context, size sessdomain.Size, cwd string) (sessdomain.Session, error) {
	var out struct {
		ID          string `json:"id"`
		Shell       string `json:"shell"`
		CWD         string `json:"cwd"`
		Cols        uint16 `json:"cols"`
		Rows        uint16 `json:"rows"`
		State       string `json:"state"`
		Integration string `json:"integration"`
		InputOwner  string `json:"input_owner"`
		CreatedAt   int64  `json:"created_at"`
	}
	params := map[string]any{"cols": size.Cols, "rows": size.Rows}
	if dir := strings.TrimSpace(cwd); dir != "" {
		params["cwd"] = dir
	}
	if err := d.current().Call(ctx, "session.create", params, &out); err != nil {
		return sessdomain.Session{}, err
	}
	return sessdomain.Session{
		ID:          out.ID,
		Shell:       out.Shell,
		CWD:         out.CWD,
		Size:        sessdomain.Size{Cols: out.Cols, Rows: out.Rows},
		State:       sessdomain.State(out.State),
		Integration: sessdomain.Integration(out.Integration),
		InputOwner:  sessdomain.InputOwner(out.InputOwner),
		CreatedAt:   epochMS(out.CreatedAt),
	}, nil
}

// ListSessions returns every session held by the daemon (API Spec §5.10).
func (d *Daemon) ListSessions(ctx context.Context) ([]sessdomain.Session, error) {
	var out struct {
		Items []struct {
			ID          string `json:"id"`
			Shell       string `json:"shell"`
			CWD         string `json:"cwd"`
			Cols        uint16 `json:"cols"`
			Rows        uint16 `json:"rows"`
			State       string `json:"state"`
			Integration string `json:"integration"`
			InputOwner  string `json:"input_owner"`
			CreatedAt   int64  `json:"created_at"`
		} `json:"items"`
	}
	if err := d.current().Call(ctx, "session.list", map[string]any{}, &out); err != nil {
		return nil, err
	}
	items := make([]sessdomain.Session, 0, len(out.Items))
	for _, s := range out.Items {
		items = append(items, sessdomain.Session{
			ID:          s.ID,
			Shell:       s.Shell,
			CWD:         s.CWD,
			Size:        sessdomain.Size{Cols: s.Cols, Rows: s.Rows},
			State:       sessdomain.State(s.State),
			Integration: sessdomain.Integration(s.Integration),
			InputOwner:  sessdomain.InputOwner(s.InputOwner),
			CreatedAt:   epochMS(s.CreatedAt),
		})
	}
	return items, nil
}

// ThreadMessages reads persisted messages for threadID via `thread.get` (API Spec §5.23).
func (d *Daemon) ThreadMessages(ctx context.Context, threadID string, limit int) ([]ports.ThreadMessage, error) {
	params := map[string]any{
		paramThreadID:      threadID,
		"include_messages": true,
	}
	if limit > 0 {
		params["limit"] = limit
	}
	var out struct {
		Messages []struct {
			ID        string `json:"id"`
			Role      string `json:"role"`
			Content   string `json:"content"`
			CreatedAt int64  `json:"created_at"`
		} `json:"messages"`
	}
	if err := d.current().Call(ctx, "thread.get", params, &out); err != nil {
		return nil, notImplementedIsEmpty(err)
	}
	msgs := make([]ports.ThreadMessage, 0, len(out.Messages))
	for _, m := range out.Messages {
		msgs = append(msgs, ports.ThreadMessage{
			ID: m.ID, Role: m.Role, Content: m.Content, CreatedAt: m.CreatedAt,
		})
	}
	return msgs, nil
}

// Subscribe attaches and returns the snapshot plus the seq it is current as of
// (API Spec §5.11, REQ-TERM-004).
func (d *Daemon) Subscribe(ctx context.Context, sessionID string) ([]byte, uint64, error) {
	var out struct {
		Snapshot struct {
			Format  string `json:"format"`
			DataB64 string `json:"data_b64"`
		} `json:"snapshot"`
		Seq uint64 `json:"seq"`
	}
	params := map[string]any{paramSessionID: sessionID}
	if err := d.current().Call(ctx, "session.subscribe", params, &out); err != nil {
		return nil, 0, err
	}
	if err := checkSnapshotFormat(out.Snapshot.Format); err != nil {
		return nil, 0, err
	}
	raw, err := base64.StdEncoding.DecodeString(out.Snapshot.DataB64)
	if err != nil {
		return nil, 0, fmt.Errorf("tui: the snapshot is not base64: %w", err)
	}
	return raw, out.Seq, nil
}

// Input sends keystrokes (API Spec §5.13).
func (d *Daemon) Input(ctx context.Context, sessionID string, data []byte) error {
	params := map[string]any{
		paramSessionID: sessionID,
		"data_b64":     base64.StdEncoding.EncodeToString(data),
	}
	return d.current().Call(ctx, "session.input", params, nil)
}

// Resize tells the daemon a pane changed size (API Spec §5.14, REQ-TERM-007).
func (d *Daemon) Resize(ctx context.Context, sessionID string, size sessdomain.Size) error {
	params := map[string]any{
		paramSessionID: sessionID,
		"cols":         size.Cols,
		"rows":         size.Rows,
	}
	return d.current().Call(ctx, "session.resize", params, nil)
}

// Blocks lists a session's blocks, newest first (API Spec §5.16).
func (d *Daemon) Blocks(ctx context.Context, sessionID string, limit int) ([]sessdomain.Block, error) {
	var out struct {
		Items []struct {
			ID         string `json:"id"`
			SessionID  string `json:"session_id"`
			Origin     string `json:"origin"`
			Command    string `json:"command"`
			CWD        string `json:"cwd"`
			Host       string `json:"host"`
			State      string `json:"state"`
			ExitCode   *int   `json:"exit_code"`
			StartedAt  int64  `json:"started_at"`
			EndedAt    *int64 `json:"ended_at"`
			DurationMS *int64 `json:"duration_ms"`
		} `json:"items"`
	}
	params := map[string]any{paramSessionID: sessionID, "limit": limit}
	if err := d.current().Call(ctx, "block.list", params, &out); err != nil {
		return nil, err
	}

	blocks := make([]sessdomain.Block, 0, len(out.Items))
	for _, it := range out.Items {
		b := sessdomain.Block{
			ID:        it.ID,
			SessionID: it.SessionID,
			Origin:    sessdomain.BlockOrigin(it.Origin),
			Command:   it.Command,
			CWD:       it.CWD,
			Host:      it.Host,
			State:     sessdomain.BlockState(it.State),
			ExitCode:  it.ExitCode,
			StartedAt: epochMS(it.StartedAt),
		}
		if it.EndedAt != nil {
			t := epochMS(*it.EndedAt)
			b.EndedAt = &t
		}
		blocks = append(blocks, b)
	}
	return blocks, nil
}

// BlockOutput fetches the sanitized plain-text output of blockID (`block.get`, API §5.16).
func (d *Daemon) BlockOutput(ctx context.Context, blockID string) (string, error) {
	var out struct {
		OutputPlain *string `json:"output_plain"`
	}
	params := map[string]any{
		"block_id": blockID,
		"include":  "plain",
	}
	if err := d.current().Call(ctx, "block.get", params, &out); err != nil {
		return "", err
	}
	if out.OutputPlain == nil {
		return "", nil
	}
	return *out.OutputPlain, nil
}

// CreateThread starts a thread in cwd, in workspaceID unless it is "" (API Spec §5.19).
func (d *Daemon) CreateThread(ctx context.Context, cwd, workspaceID string) (string, error) {
	return d.CreateThreadWithModel(ctx, cwd, workspaceID, "")
}

// CreateThreadWithModel starts a thread in cwd with an optional explicit provider/model
// override (API Spec §5.19, REQ-AGT-010).
func (d *Daemon) CreateThreadWithModel(ctx context.Context, cwd, workspaceID, model string) (string, error) {
	return d.CreateThreadWithOptions(ctx, cwd, workspaceID, model, "")
}

// CreateThreadWithOptions starts a thread in cwd with optional explicit model and permission
// mode (`ask`, `normal`, `auto-edit`) overrides (API Spec §5.19).
func (d *Daemon) CreateThreadWithOptions(ctx context.Context, cwd, workspaceID, model, mode string) (string, error) {
	params := map[string]any{"cwd": cwd}
	if workspaceID != "" {
		params["workspace"] = workspaceID
	}
	if model != "" {
		params["model"] = model
	}
	if mode != "" {
		params[paramMode] = mode
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := d.current().Call(ctx, "thread.create", params, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// SetThreadModel switches an existing thread's model for the next turn (API Spec §5.23, REQ-AGT-010).
func (d *Daemon) SetThreadModel(ctx context.Context, threadID, model string) error {
	params := map[string]any{paramThreadID: threadID, "model": model}
	var out map[string]any
	return d.current().Call(ctx, "thread.update", params, &out)
}

// SetThreadMode switches an existing thread's permission mode (`ask`, `normal`, `auto-edit`)
// via `thread.update` (API Spec §5.22).
func (d *Daemon) SetThreadMode(ctx context.Context, threadID, mode string) error {
	params := map[string]any{paramThreadID: threadID, paramMode: mode}
	var out map[string]any
	return d.current().Call(ctx, "thread.update", params, &out)
}

// SetThreadBudget updates a thread's token budget via `thread.update` (API Spec §5.22).
func (d *Daemon) SetThreadBudget(ctx context.Context, threadID string, budgetTokens int64) error {
	params := map[string]any{paramThreadID: threadID, "budget_tokens": budgetTokens}
	var out map[string]any
	return d.current().Call(ctx, "thread.update", params, &out)
}

type wireProjectModelsView struct {
	Root                   string                       `json:"root"`
	SourcePath             string                       `json:"source_path"`
	HasOverride            bool                         `json:"has_override"`
	Policy                 string                       `json:"policy"`
	Offline                *bool                        `json:"offline"`
	MaxCostUSDPerThread    *float64                     `json:"max_cost_usd_per_thread"`
	Classes                map[string][]string          `json:"classes"`
	Roles                  map[string]map[string]string `json:"roles"`
	DefaultModel           string                       `json:"default_model"`
	DefaultProfile         string                       `json:"default_profile"`
	DefaultSubagentProfile string                       `json:"default_subagent_profile"`
	EffectiveModel         string                       `json:"effective_model"`
}

func (w wireProjectModelsView) toPort() ports.ProjectModelsView {
	return ports.ProjectModelsView{
		Root:                   w.Root,
		SourcePath:             w.SourcePath,
		HasOverride:            w.HasOverride,
		Policy:                 w.Policy,
		Offline:                w.Offline,
		MaxCostUSDPerThread:    w.MaxCostUSDPerThread,
		Classes:                w.Classes,
		Roles:                  w.Roles,
		DefaultModel:           w.DefaultModel,
		DefaultProfile:         w.DefaultProfile,
		DefaultSubagentProfile: w.DefaultSubagentProfile,
		EffectiveModel:         w.EffectiveModel,
	}
}

// ProjectModelsGet reads `<repo>/.umbral/models(.local).toml` via `config.project.get` (API §5.67).
func (d *Daemon) ProjectModelsGet(ctx context.Context, cwd string) (ports.ProjectModelsView, error) {
	var out wireProjectModelsView
	if err := d.current().Call(ctx, "config.project.get", map[string]any{paramCWD: cwd}, &out); err != nil {
		return ports.ProjectModelsView{}, err
	}
	return out.toPort(), nil
}

// ProjectModelsUpdate writes or resets `<repo>/.umbral/models(.local).toml` via `config.project.update` (API §5.67).
func (d *Daemon) ProjectModelsUpdate(ctx context.Context, req ports.ProjectModelsUpdate) (ports.ProjectModelsView, error) {
	params := map[string]any{paramCWD: req.CWD}
	if req.Scope != "" {
		params["scope"] = req.Scope
	}
	if req.Policy != nil {
		params["policy"] = *req.Policy
	}
	if req.DefaultModel != nil {
		params["default_model"] = *req.DefaultModel
	}
	if len(req.Classes) > 0 {
		params["classes"] = req.Classes
	}
	if req.Reset {
		params["reset"] = true
	}
	var out wireProjectModelsView
	if err := d.current().Call(ctx, "config.project.update", params, &out); err != nil {
		return ports.ProjectModelsView{}, err
	}
	return out.toPort(), nil
}

// ForkThread creates a child thread copying the conversation history with a fresh token
// budget (`thread.fork`, API Spec §5.54).
func (d *Daemon) ForkThread(ctx context.Context, threadID string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if err := d.current().Call(ctx, "thread.fork", map[string]any{paramThreadID: threadID}, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// Models returns the daemon's discovered model catalog (`model.list`, API Spec §5.26).
func (d *Daemon) Models(ctx context.Context, refresh bool) ([]ports.ModelInfo, error) {
	var out struct {
		Items []struct {
			ID       string `json:"id"`
			Provider string `json:"provider"`
			Local    bool   `json:"local"`
			Health   string `json:"health"`
			Reason   string `json:"reason"`
			Caps     struct {
				ContextWindow int64 `json:"context_window"`
			} `json:"caps"`
		} `json:"items"`
	}
	if err := d.current().Call(ctx, "model.list", map[string]any{"refresh": refresh}, &out); err != nil {
		return nil, err
	}
	items := make([]ports.ModelInfo, 0, len(out.Items))
	for _, m := range out.Items {
		items = append(items, ports.ModelInfo{
			ID:            m.ID,
			Provider:      m.Provider,
			Local:         m.Local,
			Health:        m.Health,
			Reason:        m.Reason,
			ContextWindow: m.Caps.ContextWindow,
		})
	}
	return items, nil
}

// DefaultModel queries `model.route` for the default `code` class and returns the top kept
// candidate (API Spec §5.40). Returns "" when no candidate is configured.
func (d *Daemon) DefaultModel(ctx context.Context) (string, error) {
	var out struct {
		Candidates []struct {
			ModelID string `json:"model_id"`
			Kept    bool   `json:"kept"`
		} `json:"candidates"`
	}
	if err := d.current().Call(ctx, "model.route", map[string]any{"class": "code"}, &out); err != nil {
		return "", err
	}
	for _, c := range out.Candidates {
		if c.Kept && c.ModelID != "" {
			return c.ModelID, nil
		}
	}
	return "", nil
}

// Threads reads the focused workspace and every thread from one `session.snapshot` (API Spec
// §5.3), so the two agree: a listing and a focus read apart could straddle a focus change.
func (d *Daemon) Threads(ctx context.Context) (ports.ThreadList, error) {
	var out wireSnapshot
	if err := d.current().Call(ctx, "session.snapshot", map[string]any{}, &out); err != nil {
		return ports.ThreadList{}, err
	}
	return out.list(), nil
}

// wireThread matches the daemon's wire Thread JSON in `session.snapshot` and `thread.updated`.
type wireThread struct {
	ID             string  `json:"id"`
	Title          string  `json:"title"`
	CWD            string  `json:"cwd"`
	WorkspaceID    *string `json:"workspace_id"`
	WorktreeID     *string `json:"worktree_id"`
	ParentThreadID *string `json:"parent_thread_id"`
	Plan           []struct {
		ID     string `json:"id"`
		Title  string `json:"title"`
		Status string `json:"status"`
		Notes  string `json:"notes"`
	} `json:"plan"`
	Attention    string  `json:"attention_state"`
	State        string  `json:"state"`
	Mode         string  `json:"mode"`
	BudgetTokens int64   `json:"budget_tokens"`
	TokensUsed   int64   `json:"tokens_used"`
	Queued       bool    `json:"queued"`
	Agent        *string `json:"agent"`
	Egress       string  `json:"egress_visibility"`
	Sandbox      *string `json:"sandbox"`
}

func (t wireThread) thread() ports.Thread {
	var plan []ports.PlanStep
	if len(t.Plan) > 0 {
		plan = make([]ports.PlanStep, 0, len(t.Plan))
		for _, s := range t.Plan {
			plan = append(plan, ports.PlanStep{ID: s.ID, Title: s.Title, Status: s.Status, Notes: s.Notes})
		}
	}
	return ports.Thread{
		ID: t.ID, Title: t.Title, CWD: t.CWD, WorkspaceID: deref(t.WorkspaceID), WorktreeID: deref(t.WorktreeID),
		ParentThreadID: deref(t.ParentThreadID), Plan: plan,
		Attention: t.Attention, State: t.State, Mode: t.Mode,
		BudgetTokens: t.BudgetTokens, TokensUsed: t.TokensUsed, Queued: t.Queued,
		Agent: deref(t.Agent), EgressVisibility: t.Egress, Sandbox: deref(t.Sandbox),
	}
}

// wireSnapshot is the part of `session.snapshot`'s result the thread list reads.
type wireSnapshot struct {
	Seq     uint64 `json:"seq"`
	Focused struct {
		WorkspaceID *string `json:"workspace_id"`
	} `json:"focused"`
	Threads []wireThread `json:"threads"`
}

func (w wireSnapshot) list() ports.ThreadList {
	list := ports.ThreadList{Seq: w.Seq, WorkspaceID: deref(w.Focused.WorkspaceID)}
	for _, t := range w.Threads {
		list.Threads = append(list.Threads, t.thread())
	}
	return list
}

// deref reads a nullable string, "" for null.
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Send sends a message with a fresh client_msg_id (API Spec §5.20, REQ-AGT-015).
func (d *Daemon) Send(ctx context.Context, threadID, text string, attachments []ports.Attachment) (string, error) {
	params := map[string]any{paramThreadID: threadID, "text": text, "client_msg_id": newClientMsgID()}
	if len(attachments) > 0 {
		list := make([]map[string]string, 0, len(attachments))
		for _, a := range attachments {
			list = append(list, map[string]string{"kind": a.Kind, "ref": a.Ref})
		}
		params["attachments"] = list
	}
	var out struct {
		TurnID string `json:"turn_id"`
	}
	if err := d.current().Call(ctx, "thread.send", params, &out); err != nil {
		return "", err
	}
	return out.TurnID, nil
}

// Respond answers an approval (API Spec §5.25). One already decided or expired is
// ports.ErrApprovalGone, so the panel can tell it from an answer that never arrived.
func (d *Daemon) Respond(ctx context.Context, approvalID, decision, scope string) error {
	return d.RespondWithPattern(ctx, approvalID, decision, scope, "")
}

// RespondWithPattern answers an approval with an optional safe Exec prefix pattern (API Spec §5.25).
func (d *Daemon) RespondWithPattern(ctx context.Context, approvalID, decision, scope, pattern string) error {
	params := map[string]any{"approval_id": approvalID, "decision": decision, "scope": scope}
	if strings.TrimSpace(pattern) != "" {
		params["pattern"] = strings.TrimSpace(pattern)
	}
	err := d.current().Call(ctx, "approval.respond", params, nil)
	if code := client.DomainCode(err); code == "CONFLICT" || code == "NOT_FOUND" {
		return fmt.Errorf("%w: %w", ports.ErrApprovalGone, err)
	}
	return err
}

// Cancel stops a thread's running turn (API Spec §5.21). A null `stopped_at` is a thread
// with no turn to stop.
func (d *Daemon) Cancel(ctx context.Context, threadID string) (bool, error) {
	var out struct {
		StoppedAt *int64 `json:"stopped_at"`
	}
	if err := d.current().Call(ctx, "thread.cancel", map[string]any{paramThreadID: threadID}, &out); err != nil {
		return false, err
	}
	return out.StoppedAt != nil, nil
}

// TakeOver gives the user the thread's terminal (API Spec §5.43).
func (d *Daemon) TakeOver(ctx context.Context, threadID string) (string, error) {
	var out struct {
		SessionID string `json:"session_id"`
	}
	if err := d.current().Call(ctx, "thread.take_over", map[string]any{paramThreadID: threadID}, &out); err != nil {
		return "", err
	}
	return out.SessionID, nil
}

// HandBack gives the thread's terminal back to its agent (API Spec §5.43).
func (d *Daemon) HandBack(ctx context.Context, threadID string) error {
	return d.current().Call(ctx, "thread.hand_back", map[string]any{paramThreadID: threadID}, nil)
}

// CompactThread compacts an idle thread's context into a persisted checkpoint (`thread.compact`,
// API Spec §5.58, REQ-CTX-004).
func (d *Daemon) CompactThread(ctx context.Context, threadID, focus string) (ports.CompactResult, error) {
	params := map[string]any{paramThreadID: threadID}
	if f := strings.TrimSpace(focus); f != "" {
		params["focus"] = f
	}
	var out struct {
		BeforeTokens   int64  `json:"before_tokens"`
		AfterTokens    int64  `json:"after_tokens"`
		Compacted      bool   `json:"compacted"`
		SummaryPreview string `json:"summary_preview"`
	}
	if err := d.current().Call(ctx, "thread.compact", params, &out); err != nil {
		return ports.CompactResult{}, err
	}
	return ports.CompactResult{
		BeforeTokens:   out.BeforeTokens,
		AfterTokens:    out.AfterTokens,
		Compacted:      out.Compacted,
		SummaryPreview: out.SummaryPreview,
	}, nil
}

// InspectThreadContext reads a live, read-only token breakdown of a thread's context window
// (`thread.context`, API Spec §5.60, REQ-CTX-008).
func (d *Daemon) InspectThreadContext(ctx context.Context, threadID string) (ports.ContextUsage, error) {
	var out struct {
		ThreadID              string  `json:"thread_id"`
		AgentProfile          string  `json:"agent_profile"`
		Model                 string  `json:"model"`
		ModelClass            string  `json:"model_class"`
		WindowTokens          int64   `json:"window_tokens"`
		UsedTokens            int64   `json:"used_tokens"`
		FreeTokens            int64   `json:"free_tokens"`
		UsedPercent           float64 `json:"used_percent"`
		ReserveTokens         int64   `json:"reserve_tokens"`
		AutoCompactTokens     int64   `json:"auto_compact_tokens"`
		AutoCompactPercent    float64 `json:"auto_compact_percent"`
		AutoCompactConfigured bool    `json:"auto_compact_configured"`
		ThreadBudgetTokens    int64   `json:"thread_budget_tokens"`
		ThreadTokensUsed      int64   `json:"thread_tokens_used"`
		Categories            []struct {
			Key     string  `json:"key"`
			Label   string  `json:"label"`
			Tokens  int64   `json:"tokens"`
			Percent float64 `json:"percent"`
		} `json:"categories"`
		SkillFiles     []wireContextFile `json:"skill_files"`
		SystemFiles    []wireContextFile `json:"system_files"`
		WorkspaceFiles []wireContextFile `json:"workspace_files"`
		Subagents      []struct {
			ThreadID     string `json:"thread_id"`
			Title        string `json:"title"`
			AgentProfile string `json:"agent_profile"`
			Model        string `json:"model"`
			ModelClass   string `json:"model_class"`
			WorktreeID   string `json:"worktree_id"`
			State        string `json:"state"`
			TokensUsed   int64  `json:"tokens_used"`
			CostMicroUSD int64  `json:"cost_micro_usd"`
		} `json:"subagents"`
	}
	if err := d.current().Call(ctx, "thread.context", map[string]any{paramThreadID: threadID}, &out); err != nil {
		return ports.ContextUsage{}, err
	}
	cats := make([]ports.ContextCategory, 0, len(out.Categories))
	for _, c := range out.Categories {
		cats = append(cats, ports.ContextCategory{
			Key:     c.Key,
			Label:   c.Label,
			Tokens:  c.Tokens,
			Percent: c.Percent,
		})
	}
	subs := make([]ports.ContextSubagentEntry, 0, len(out.Subagents))
	for _, s := range out.Subagents {
		subs = append(subs, ports.ContextSubagentEntry{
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
	return ports.ContextUsage{
		ThreadID:              out.ThreadID,
		AgentProfile:          out.AgentProfile,
		Model:                 out.Model,
		ModelClass:            out.ModelClass,
		WindowTokens:          out.WindowTokens,
		UsedTokens:            out.UsedTokens,
		FreeTokens:            out.FreeTokens,
		UsedPercent:           out.UsedPercent,
		ReserveTokens:         out.ReserveTokens,
		AutoCompactTokens:     out.AutoCompactTokens,
		AutoCompactPercent:    out.AutoCompactPercent,
		AutoCompactConfigured: out.AutoCompactConfigured,
		ThreadBudgetTokens:    out.ThreadBudgetTokens,
		ThreadTokensUsed:      out.ThreadTokensUsed,
		Categories:            cats,
		SkillFiles:            toPortContextFiles(out.SkillFiles),
		SystemFiles:           toPortContextFiles(out.SystemFiles),
		WorkspaceFiles:        toPortContextFiles(out.WorkspaceFiles),
		Subagents:             subs,
	}, nil
}

type wireContextFile struct {
	Kind           string `json:"kind"`
	Name           string `json:"name"`
	Path           string `json:"path"`
	Detail         string `json:"detail"`
	Tokens         int64  `json:"tokens"`
	Lines          int    `json:"lines"`
	TruncatedBytes int64  `json:"truncated_bytes"`
}

func toPortContextFiles(in []wireContextFile) []ports.ContextFileEntry {
	out := make([]ports.ContextFileEntry, 0, len(in))
	for _, f := range in {
		out = append(out, ports.ContextFileEntry{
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

const (
	paramProviderID = "provider_id"
	paramFlowID     = "flow_id"
)

// AuthStatus returns all configured providers and their live auth status (`auth.status`).
func (d *Daemon) AuthStatus(ctx context.Context) ([]ports.ProviderAuth, error) {
	var out struct {
		Providers []struct {
			ProviderID    string `json:"provider_id"`
			Type          string `json:"type"`
			Kind          string `json:"kind"`
			KeyringPath   string `json:"keyring_path"`
			Authenticated bool   `json:"authenticated"`
			ExpiresAtMs   int64  `json:"expires_at_ms"`
			HasRefresh    bool   `json:"has_refresh"`
			Reason        string `json:"reason"`
		} `json:"providers"`
	}
	if err := d.current().Call(ctx, "auth.status", nil, &out); err != nil {
		return nil, err
	}
	res := make([]ports.ProviderAuth, 0, len(out.Providers))
	for _, p := range out.Providers {
		res = append(res, ports.ProviderAuth{
			ProviderID:    p.ProviderID,
			Type:          p.Type,
			Kind:          p.Kind,
			KeyringPath:   p.KeyringPath,
			Authenticated: p.Authenticated,
			ExpiresAtMs:   p.ExpiresAtMs,
			HasRefresh:    p.HasRefresh,
			Reason:        p.Reason,
		})
	}
	return res, nil
}

// SetProviderKey stores an API key in the OS keyring (`auth.set_key`).
func (d *Daemon) SetProviderKey(ctx context.Context, providerID, secret string) error {
	return d.current().Call(ctx, "auth.set_key", map[string]any{
		paramProviderID: providerID,
		"secret":        secret,
	}, nil)
}

// DeleteProviderKey removes an API key from the OS keyring (`auth.delete_key`).
func (d *Daemon) DeleteProviderKey(ctx context.Context, providerID string) error {
	return d.current().Call(ctx, "auth.delete_key", map[string]any{paramProviderID: providerID}, nil)
}

type wireOAuthFlow struct {
	FlowID          string `json:"flow_id"`
	ProviderID      string `json:"provider_id"`
	Flow            string `json:"flow"`
	State           string `json:"state"`
	AuthURL         string `json:"auth_url"`
	VerificationURI string `json:"verification_uri"`
	UserCode        string `json:"user_code"`
	ExpiresAtMs     int64  `json:"expires_at_ms"`
	Error           string `json:"error"`
}

func (w wireOAuthFlow) toPort() ports.OAuthFlow {
	return ports.OAuthFlow{
		FlowID:          w.FlowID,
		ProviderID:      w.ProviderID,
		Flow:            w.Flow,
		State:           w.State,
		AuthURL:         w.AuthURL,
		VerificationURI: w.VerificationURI,
		UserCode:        w.UserCode,
		ExpiresAtMs:     w.ExpiresAtMs,
		Error:           w.Error,
	}
}

// StartOAuth initiates a daemon-owned OAuth 2.0 login flow (`auth.oauth.start`).
func (d *Daemon) StartOAuth(ctx context.Context, providerID string) (ports.OAuthFlow, error) {
	var out wireOAuthFlow
	if err := d.current().Call(ctx, "auth.oauth.start", map[string]any{paramProviderID: providerID}, &out); err != nil {
		return ports.OAuthFlow{}, err
	}
	return out.toPort(), nil
}

// OAuthStatus polls an active OAuth 2.0 login flow (`auth.oauth.status`).
func (d *Daemon) OAuthStatus(ctx context.Context, flowID string) (ports.OAuthFlow, error) {
	var out wireOAuthFlow
	if err := d.current().Call(ctx, "auth.oauth.status", map[string]any{paramFlowID: flowID}, &out); err != nil {
		return ports.OAuthFlow{}, err
	}
	return out.toPort(), nil
}

// CancelOAuth cancels an in-flight OAuth 2.0 login flow (`auth.oauth.cancel`).
func (d *Daemon) CancelOAuth(ctx context.Context, flowID string) error {
	return d.current().Call(ctx, "auth.oauth.cancel", map[string]any{paramFlowID: flowID}, nil)
}

// LogoutProvider removes a provider's keyring or OAuth credential (`auth.logout`).
func (d *Daemon) LogoutProvider(ctx context.Context, providerID string) error {
	return d.current().Call(ctx, "auth.logout", map[string]any{paramProviderID: providerID}, nil)
}

// TestProvider probes connectivity and model discovery for one provider (`provider.test`).
func (d *Daemon) TestProvider(ctx context.Context, providerID string) (ports.ProviderTestResult, error) {
	var out struct {
		ProviderID  string `json:"provider_id"`
		OK          bool   `json:"ok"`
		ModelsCount int    `json:"models_count"`
		LatencyMs   int64  `json:"latency_ms"`
		Error       string `json:"error"`
	}
	if err := d.current().Call(ctx, "provider.test", map[string]any{paramProviderID: providerID}, &out); err != nil {
		return ports.ProviderTestResult{}, err
	}
	return ports.ProviderTestResult{
		ProviderID:  out.ProviderID,
		OK:          out.OK,
		ModelsCount: out.ModelsCount,
		LatencyMs:   out.LatencyMs,
		Error:       out.Error,
	}, nil
}

// ReloadConfig live-reloads `config.toml` and `models.toml` (`config.reload`).
func (d *Daemon) ReloadConfig(ctx context.Context) error {
	return d.current().Call(ctx, "config.reload", nil, nil)
}

// TraceList lists recent local traces (`trace.list`, REQ-TRC-002).
func (d *Daemon) TraceList(ctx context.Context, limit int) ([]ports.TraceTurn, error) {
	var out struct {
		Traces []struct {
			TurnID       string `json:"turn_id"`
			ThreadID     string `json:"thread_id"`
			TraceID      string `json:"trace_id"`
			Status       string `json:"status"`
			StopReason   string `json:"stop_reason"`
			Steps        int    `json:"steps"`
			InTokens     int    `json:"in_tokens"`
			OutTokens    int    `json:"out_tokens"`
			CostMicroUSD int64  `json:"cost_micro_usd"`
		} `json:"traces"`
	}
	if err := d.current().Call(ctx, "trace.list", map[string]any{"limit": limit}, &out); err != nil {
		return nil, err
	}
	res := make([]ports.TraceTurn, 0, len(out.Traces))
	for _, t := range out.Traces {
		res = append(res, ports.TraceTurn{
			TurnID: t.TurnID, ThreadID: t.ThreadID, TraceID: t.TraceID,
			Status: t.Status, StopReason: t.StopReason, Steps: t.Steps,
			InTokens: t.InTokens, OutTokens: t.OutTokens, CostMicroUSD: t.CostMicroUSD,
		})
	}
	return res, nil
}

// TraceGet loads one redacted trace (`trace.get`, REQ-TRC-002).
func (d *Daemon) TraceGet(ctx context.Context, traceID string) (ports.TraceDetail, error) {
	var out struct {
		Turn struct {
			TurnID       string `json:"turn_id"`
			ThreadID     string `json:"thread_id"`
			TraceID      string `json:"trace_id"`
			Status       string `json:"status"`
			StopReason   string `json:"stop_reason"`
			Steps        int    `json:"steps"`
			InTokens     int    `json:"in_tokens"`
			OutTokens    int    `json:"out_tokens"`
			CostMicroUSD int64  `json:"cost_micro_usd"`
		} `json:"turn"`
		Spans []struct {
			Kind      string `json:"kind"`
			Name      string `json:"name"`
			Status    string `json:"status"`
			AttrsJSON string `json:"attrs_json"`
		} `json:"spans"`
		Annotations []struct {
			ID      string   `json:"id"`
			TraceID string   `json:"trace_id"`
			Label   string   `json:"label"`
			Score   *float64 `json:"score"`
			Comment string   `json:"comment"`
		} `json:"annotations"`
	}
	if err := d.current().Call(ctx, "trace.get", map[string]any{"trace_id": traceID}, &out); err != nil {
		return ports.TraceDetail{}, err
	}
	det := ports.TraceDetail{
		Turn: ports.TraceTurn{
			TurnID: out.Turn.TurnID, ThreadID: out.Turn.ThreadID, TraceID: out.Turn.TraceID,
			Status: out.Turn.Status, StopReason: out.Turn.StopReason, Steps: out.Turn.Steps,
			InTokens: out.Turn.InTokens, OutTokens: out.Turn.OutTokens, CostMicroUSD: out.Turn.CostMicroUSD,
		},
		Spans:       make([]ports.TraceSpan, 0, len(out.Spans)),
		Annotations: make([]ports.TraceAnnotation, 0, len(out.Annotations)),
	}
	for _, sp := range out.Spans {
		det.Spans = append(det.Spans, ports.TraceSpan{
			Kind:   sp.Kind,
			Name:   sp.Name,
			Status: sp.Status,
			Error:  extractSpanError(sp.AttrsJSON),
		})
	}
	for _, a := range out.Annotations {
		det.Annotations = append(det.Annotations, ports.TraceAnnotation{ID: a.ID, TraceID: a.TraceID, Label: a.Label, Score: a.Score, Comment: a.Comment})
	}
	return det, nil
}

// TraceAnnotate labels a trace (`trace.annotate`, REQ-TRC-002).
func (d *Daemon) TraceAnnotate(ctx context.Context, traceID, label string, score *float64, comment string) (ports.TraceAnnotation, error) {
	params := map[string]any{"trace_id": traceID, "label": label, "comment": comment}
	if score != nil {
		params["score"] = *score
	}
	var out struct {
		Annotation struct {
			ID      string   `json:"id"`
			TraceID string   `json:"trace_id"`
			Label   string   `json:"label"`
			Score   *float64 `json:"score"`
			Comment string   `json:"comment"`
		} `json:"annotation"`
	}
	if err := d.current().Call(ctx, "trace.annotate", params, &out); err != nil {
		return ports.TraceAnnotation{}, err
	}
	return ports.TraceAnnotation{
		ID: out.Annotation.ID, TraceID: out.Annotation.TraceID,
		Label: out.Annotation.Label, Score: out.Annotation.Score, Comment: out.Annotation.Comment,
	}, nil
}

// Focus tells the daemon which thread this client views, none for "" (API Spec §5.23).
func (d *Daemon) Focus(ctx context.Context, threadID string) error {
	var id any
	if threadID != "" {
		id = threadID
	}
	return d.current().Call(ctx, "thread.focus", map[string]any{paramThreadID: id}, nil)
}

// Approvals lists the pending approvals of every thread (API Spec §5.24).
func (d *Daemon) Approvals(ctx context.Context) ([]ports.Approval, error) {
	var out struct {
		Items []wireApproval `json:"items"`
	}
	if err := d.current().Call(ctx, "approval.list", map[string]any{}, &out); err != nil {
		return nil, err
	}
	list := make([]ports.Approval, 0, len(out.Items))
	for _, a := range out.Items {
		list = append(list, a.approval())
	}
	return list, nil
}

// McpServers lists the configured MCP servers (API Spec §5.27).
func (d *Daemon) McpServers(ctx context.Context) ([]ports.McpServer, error) {
	var out struct {
		Items []struct {
			Name      string   `json:"name"`
			Transport string   `json:"transport"`
			Trust     string   `json:"trust"`
			State     string   `json:"state"`
			LastError *string  `json:"last_error"`
			Tools     []string `json:"tools"`
			Held      []string `json:"held"`
		} `json:"items"`
	}
	if err := d.current().Call(ctx, "mcp.server.list", map[string]any{}, &out); err != nil {
		return nil, notImplementedIsEmpty(err)
	}
	list := make([]ports.McpServer, 0, len(out.Items))
	for _, s := range out.Items {
		srv := ports.McpServer{
			Name: s.Name, Transport: s.Transport, Trust: s.Trust,
			State: s.State, Tools: s.Tools, Held: s.Held,
		}
		if s.LastError != nil {
			srv.LastError = *s.LastError
		}
		list = append(list, srv)
	}
	return list, nil
}

const fieldName = "name"

// AddMcpServer registers a new untrusted MCP server via `mcp.server.add` (API Spec §5.27).
func (d *Daemon) AddMcpServer(ctx context.Context, p ports.McpAddParams) error {
	params := map[string]any{
		fieldName:   p.Name,
		"transport": p.Transport,
		"trust":     "untrusted",
	}
	if p.Command != "" {
		params["command"] = p.Command
	}
	if len(p.Args) > 0 {
		params["args"] = p.Args
	}
	if p.URL != "" {
		params["url"] = p.URL
	}
	return d.current().Call(ctx, "mcp.server.add", params, nil)
}

// RemoveMcpServer removes an MCP server via `mcp.server.remove` (API Spec §5.27).
func (d *Daemon) RemoveMcpServer(ctx context.Context, name string) error {
	return d.current().Call(ctx, "mcp.server.remove", map[string]any{fieldName: name}, nil)
}

// McpTools reads a server's live tool listing and its digest (API Spec §5.27).
func (d *Daemon) McpTools(ctx context.Context, name string) (ports.McpListing, error) {
	var out wireMcpListing
	if err := d.current().Call(ctx, "mcp.server.tools", map[string]any{fieldName: name}, &out); err != nil {
		return ports.McpListing{}, err
	}
	return out.listing(), nil
}

// TrustMcp trusts a server pinned to the digest the user was shown (API Spec §5.27). A
// CONFLICT is a digest that is no longer the server's or a server no longer connected:
// ports.ErrMcpToolsChanged, so the panel shows the listing again.
func (d *Daemon) TrustMcp(ctx context.Context, name, digest string) error {
	err := d.current().Call(ctx, "mcp.server.trust", map[string]any{fieldName: name, "digest": digest}, nil)
	if client.DomainCode(err) == "CONFLICT" {
		return fmt.Errorf("%w: %w", ports.ErrMcpToolsChanged, err)
	}
	return err
}

// wireMcpListing is `mcp.server.tools`'s result.
type wireMcpListing struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
	Tools  []struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		InputSchema json.RawMessage `json:"input_schema"`
	} `json:"tools"`
}

func (w wireMcpListing) listing() ports.McpListing {
	l := ports.McpListing{Name: w.Name, Digest: w.Digest, Tools: make([]ports.McpTool, 0, len(w.Tools))}
	for _, t := range w.Tools {
		l.Tools = append(l.Tools, ports.McpTool{Name: t.Name, Description: t.Description, InputSchema: string(t.InputSchema)})
	}
	return l
}

// PluginKeys lists the installed plugins' key bindings with their commands (API Spec §5.45).
func (d *Daemon) PluginKeys(ctx context.Context) ([]ports.PluginKey, error) {
	var out struct {
		Items []struct {
			Name     string `json:"name"`
			Manifest struct {
				Commands []struct {
					Name string   `json:"name"`
					Argv []string `json:"argv"`
				} `json:"commands"`
				Keys []struct {
					Key     string `json:"key"`
					Command string `json:"command"`
				} `json:"keys"`
			} `json:"manifest"`
		} `json:"items"`
	}
	if err := d.current().Call(ctx, "plugin.list", map[string]any{}, &out); err != nil {
		return nil, notImplementedIsEmpty(err)
	}
	var list []ports.PluginKey
	for _, p := range out.Items {
		for _, k := range p.Manifest.Keys {
			for _, c := range p.Manifest.Commands {
				if c.Name == k.Command {
					list = append(list, ports.PluginKey{Key: k.Key, Plugin: p.Name, Command: c.Name, Argv: c.Argv})
				}
			}
		}
	}
	return list, nil
}

// Skills lists the installed skills (API Spec §5.42).
func (d *Daemon) Skills(ctx context.Context) ([]ports.Skill, error) {
	var out struct {
		Items []struct {
			Name        string  `json:"name"`
			Description string  `json:"description"`
			Version     *string `json:"version"`
			Origin      string  `json:"origin"`
			SHA256      string  `json:"sha256"`
			Enabled     bool    `json:"enabled"`
		} `json:"items"`
	}
	if err := d.current().Call(ctx, "skill.list", map[string]any{}, &out); err != nil {
		return nil, notImplementedIsEmpty(err)
	}
	list := make([]ports.Skill, 0, len(out.Items))
	for _, s := range out.Items {
		sk := ports.Skill{Name: s.Name, Description: s.Description, Origin: s.Origin, SHA256: s.SHA256, Enabled: s.Enabled}
		if s.Version != nil {
			sk.Version = *s.Version
		}
		list = append(list, sk)
	}
	return list, nil
}

const (
	paramPath        = "path"
	paramWorkspaceID = "workspace_id"
)

// InspectSkill inspects a local skill package before installation (`skill.inspect`, API Spec §5.42).
func (d *Daemon) InspectSkill(ctx context.Context, path string) (ports.SkillManifest, error) {
	var out struct {
		Name        string  `json:"name"`
		Description string  `json:"description"`
		Version     *string `json:"version"`
		SizeBytes   int64   `json:"size_bytes"`
		SHA256      string  `json:"sha256"`
		Files       []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if err := d.current().Call(ctx, "skill.inspect", map[string]any{paramPath: path}, &out); err != nil {
		return ports.SkillManifest{}, err
	}
	files := make([]string, 0, len(out.Files))
	for _, f := range out.Files {
		files = append(files, f.Path)
	}
	m := ports.SkillManifest{
		Name: out.Name, Description: out.Description,
		SizeBytes: out.SizeBytes, SHA256: out.SHA256, Files: files,
	}
	if out.Version != nil {
		m.Version = *out.Version
	}
	return m, nil
}

// InstallSkill installs an inspected skill pinned to expectedSHA256 (`skill.install`, API Spec §5.42).
func (d *Daemon) InstallSkill(ctx context.Context, path, expectedSHA256 string, replace bool) error {
	params := map[string]any{
		paramPath:         path,
		"expected_sha256": expectedSHA256,
	}
	if replace {
		params["replace"] = true
	}
	return d.current().Call(ctx, "skill.install", params, nil)
}

// SetSkillEnabled enables or disables an installed skill (`skill.set_enabled`, API Spec §5.42).
func (d *Daemon) SetSkillEnabled(ctx context.Context, name string, enabled bool) error {
	return d.current().Call(ctx, "skill.set_enabled", map[string]any{fieldName: name, "enabled": enabled}, nil)
}

// RemoveSkill removes an installed skill (`skill.remove`, API Spec §5.42).
func (d *Daemon) RemoveSkill(ctx context.Context, name string) error {
	return d.current().Call(ctx, "skill.remove", map[string]any{fieldName: name}, nil)
}

// UsageSummary reads per-provider and per-model token usage (`usage.summary`, API Spec §5.53).
func (d *Daemon) UsageSummary(ctx context.Context, period string) (ports.UsageSummary, error) {
	type wireTotals struct {
		Calls        int64 `json:"calls"`
		OKCalls      int64 `json:"ok_calls"`
		ErrorCalls   int64 `json:"error_calls"`
		InTokens     int64 `json:"in_tokens"`
		OutTokens    int64 `json:"out_tokens"`
		CostMicroUSD int64 `json:"cost_micro_usd"`
	}
	var out struct {
		Period     string     `json:"period"`
		SinceMS    int64      `json:"since_ms"`
		Total      wireTotals `json:"total"`
		ByProvider []struct {
			Provider string `json:"provider"`
			wireTotals
		} `json:"by_provider"`
		ByModel []struct {
			Provider string `json:"provider"`
			ModelID  string `json:"model_id"`
			wireTotals
		} `json:"by_model"`
	}
	if err := d.current().Call(ctx, "usage.summary", map[string]any{"period": period}, &out); err != nil {
		return ports.UsageSummary{}, err
	}
	res := ports.UsageSummary{
		Period:     out.Period,
		SinceMS:    out.SinceMS,
		Total:      ports.UsageTotals(out.Total),
		ByProvider: make([]ports.ProviderUsage, 0, len(out.ByProvider)),
		ByModel:    make([]ports.ModelUsage, 0, len(out.ByModel)),
	}
	for _, p := range out.ByProvider {
		res.ByProvider = append(res.ByProvider, ports.ProviderUsage{
			Provider: p.Provider, UsageTotals: ports.UsageTotals(p.wireTotals),
		})
	}
	for _, m := range out.ByModel {
		res.ByModel = append(res.ByModel, ports.ModelUsage{
			Provider: m.Provider, ModelID: m.ModelID, UsageTotals: ports.UsageTotals(m.wireTotals),
		})
	}
	return res, nil
}

// notImplementedIsEmpty turns NOT_IMPLEMENTED, a daemon run without that module, into an
// empty list rather than an error to show (API Spec §8).
func notImplementedIsEmpty(err error) error {
	if client.DomainCode(err) == "NOT_IMPLEMENTED" {
		return nil
	}
	return err
}

// wireApproval is API §4's Approval, as `approval.list` and `approval.requested` carry it.
type wireApproval struct {
	ID       string  `json:"id"`
	ThreadID string  `json:"thread_id"`
	Tool     string  `json:"tool"`
	Risk     string  `json:"risk"`
	Reason   string  `json:"reason"`
	Summary  string  `json:"summary"`
	Diff     *string `json:"diff"`
}

func (w wireApproval) approval() ports.Approval {
	a := ports.Approval{ID: w.ID, ThreadID: w.ThreadID, Tool: w.Tool, Risk: w.Risk, Reason: w.Reason, Summary: w.Summary}
	if w.Diff != nil {
		a.Diff = *w.Diff
	}
	return a
}

// newClientMsgID is a ULID, which is what API Spec §5.20 asks client_msg_id to be.
func newClientMsgID() string { return ulid.Make().String() }

// translate turns notifications into the events the model reacts to.
//
// Unknown methods are dropped rather than reported: API Spec §9 makes a new notification
// an additive change, so a client that failed on one it did not recognise would break on
// every daemon upgrade.
func (d *Daemon) translate() {
	defer close(d.events)

	for {
		stream := d.current()
		for n := range stream.Notifications() {
			ev, ok := toEvent(n)
			if !ok {
				continue
			}
			select {
			case d.events <- ev:
			default:
				// The model is not draining. Saying so is better than growing: the recovery
				// is a fresh snapshot, and a silent drop would leave the screen missing bytes.
				// The reserved slot is what makes this send safe on a full channel.
				d.report(ports.Event{Kind: ports.EventDisconnected, Err: client.ErrStreamOverflow})
				return
			}
		}
		err := stream.Err()
		if d.redial == nil || d.ctx.Err() != nil || !errors.Is(err, io.EOF) {
			d.report(ports.Event{Kind: ports.EventDisconnected, Err: err})
			return
		}
		if !d.send(ports.Event{Kind: ports.EventReconnecting, Err: err}) {
			return
		}
		next, err := client.Redial(d.ctx, client.RedialWindow, d.redial)
		if err != nil {
			d.report(ports.Event{Kind: ports.EventDisconnected, Err: err})
			return
		}
		d.mu.Lock()
		d.stream = next
		d.mu.Unlock()
		_ = stream.Close()
		if d.ctx.Err() != nil {
			// Closed while the dial succeeded: Close saw the old stream, so this one is ours.
			_ = next.Close()
			return
		}
		if !d.send(ports.Event{Kind: ports.EventReconnected}) {
			return
		}
	}
}

// send delivers an event the model must see, waiting for room, until Close.
func (d *Daemon) send(ev ports.Event) bool {
	select {
	case d.events <- ev:
		return true
	case <-d.ctx.Done():
		return false
	}
}

// report delivers a terminal event without ever blocking. The buffer reserves a slot for
// exactly one of these; if it has somehow gone too, the event is dropped rather than
// parking this goroutine, because a parked goroutine would also stop `close(d.events)`
// from running and the model would wait on a channel that never ends.
func (d *Daemon) report(ev ports.Event) {
	select {
	case d.events <- ev:
	default:
	}
}

func toEvent(n client.Notification) (ports.Event, bool) {
	switch n.Method {
	case "session.output":
		var p struct {
			SessionID string `json:"session_id"`
			Seq       uint64 `json:"seq"`
			DataB64   string `json:"data_b64"`
		}
		if err := n.Decode(&p); err != nil {
			return ports.Event{}, false
		}
		raw, err := base64.StdEncoding.DecodeString(p.DataB64)
		if err != nil {
			return ports.Event{}, false
		}
		return ports.Event{
			Kind: ports.EventOutput, SessionID: p.SessionID, Seq: p.Seq, Data: raw,
		}, true

	case "block.closed":
		var p struct {
			ID        string `json:"id"`
			SessionID string `json:"session_id"`
			CWD       string `json:"cwd"`
		}
		if err := n.Decode(&p); err != nil {
			return ports.Event{}, false
		}
		return ports.Event{Kind: ports.EventBlockClosed, SessionID: p.SessionID, CWD: p.CWD, BlockID: p.ID}, true

	case "session.exited":
		var p struct {
			SessionID string `json:"session_id"`
		}
		if err := n.Decode(&p); err != nil {
			return ports.Event{}, false
		}
		return ports.Event{Kind: ports.EventSessionExited, SessionID: p.SessionID}, true

	case "session.unsubscribed":
		// The daemon dropped this subscription for falling behind (API Spec §6, §8). The
		// connection is still up, and §6 says what to do: subscribe again and take the
		// fresh snapshot. Reporting it as a disconnection would strand a working
		// connection on a frozen screen.
		var p struct {
			SessionID string `json:"session_id"`
			Reason    string `json:"reason"`
		}
		if err := n.Decode(&p); err != nil {
			return ports.Event{}, false
		}
		return ports.Event{
			Kind:      ports.EventUnsubscribed,
			SessionID: p.SessionID,
			Reason:    p.Reason,
			Err:       fmt.Errorf("the daemon dropped the subscription: %s", p.Reason),
		}, true

	case "thread.delta":
		var p struct {
			ThreadID string `json:"thread_id"`
			Kind     string `json:"kind"`
			Text     string `json:"text"`
		}
		if err := n.Decode(&p); err != nil {
			return ports.Event{}, false
		}
		return ports.Event{Kind: ports.EventThreadDelta, ThreadID: p.ThreadID, Text: p.Text, Reasoning: p.Kind == "reasoning"}, true

	case "thread.tool_call":
		var p struct {
			ID            string  `json:"id"`
			ThreadID      string  `json:"thread_id"`
			Tool          string  `json:"tool"`
			Status        string  `json:"status"`
			ResultSummary *string `json:"result_summary"`
			BlockID       *string `json:"block_id"`
			Args          struct {
				Name    string `json:"name"`
				Agent   string `json:"agent"`
				Title   string `json:"title"`
				Prompt  string `json:"prompt"`
				Command string `json:"command"`
				Path    string `json:"path"`
				Pattern string `json:"pattern"`
				Query   string `json:"query"`
				URL     string `json:"url"`
			} `json:"args"`
		}
		if err := n.Decode(&p); err != nil {
			return ports.Event{}, false
		}
		ev := ports.Event{
			Kind:          ports.EventToolCall,
			ThreadID:      p.ThreadID,
			ToolCallID:    p.ID,
			Tool:          p.Tool,
			Status:        p.Status,
			ResultSummary: deref(p.ResultSummary),
			BlockID:       deref(p.BlockID),
		}
		switch p.Tool {
		case "skill_load":
			ev.Skill = p.Args.Name
			ev.ArgSummary = p.Args.Name
		case "delegate_subagent":
			head := strings.TrimSpace(p.Args.Title)
			if head == "" {
				head = strings.TrimSpace(p.Args.Prompt)
			}
			if ag := strings.TrimSpace(p.Args.Agent); ag != "" {
				if head != "" {
					ev.ArgSummary = "@" + ag + ": " + head
				} else {
					ev.ArgSummary = "@" + ag
				}
			} else {
				ev.ArgSummary = head
			}
		case "run_command":
			ev.ArgSummary = strings.TrimSpace(p.Args.Command)
		case "read_file", "write_file", "edit_file", "list_dir", "publish_artifact":
			ev.ArgSummary = strings.TrimSpace(p.Args.Path)
		case "grep", "glob":
			ev.ArgSummary = strings.TrimSpace(p.Args.Pattern)
		case "semantic_search":
			ev.ArgSummary = strings.TrimSpace(p.Args.Query)
		case "fetch_url":
			ev.ArgSummary = strings.TrimSpace(p.Args.URL)
		}
		return ev, true

	case "approval.requested":
		var p wireApproval
		if err := n.Decode(&p); err != nil {
			return ports.Event{}, false
		}
		return ports.Event{Kind: ports.EventApprovalRequested, ThreadID: p.ThreadID, Approval: p.approval()}, true

	case "thread.updated":
		var p wireThread
		if err := n.Decode(&p); err != nil {
			return ports.Event{}, false
		}
		th := p.thread()
		return ports.Event{Kind: ports.EventThreadUpdated, ThreadID: th.ID, Thread: &th}, true

	case "thread.auto_continued":
		var p struct {
			ParentThreadID string `json:"parent_thread_id"`
			ChildThreadID  string `json:"child_thread_id"`
			RootThreadID   string `json:"root_thread_id"`
			Hop            int    `json:"hop"`
			MaxHops        int    `json:"max_hops"`
			Reason         string `json:"reason"`
		}
		if err := n.Decode(&p); err != nil {
			return ports.Event{}, false
		}
		return ports.Event{
			Kind:           ports.EventThreadAutoContinued,
			ThreadID:       p.ParentThreadID,
			ParentThreadID: p.ParentThreadID,
			ChildThreadID:  p.ChildThreadID,
			RootThreadID:   p.RootThreadID,
			Hop:            p.Hop,
			MaxHops:        p.MaxHops,
			Reason:         p.Reason,
		}, true

	case "thread.turn_finished":
		var p struct {
			ThreadID   string `json:"thread_id"`
			TurnID     string `json:"turn_id"`
			StopReason string `json:"stop_reason"`
			Usage      struct {
				InTokens  int64 `json:"in_tokens"`
				OutTokens int64 `json:"out_tokens"`
			} `json:"usage"`
		}
		if err := n.Decode(&p); err != nil {
			return ports.Event{}, false
		}
		return ports.Event{
			Kind:       ports.EventTurnFinished,
			ThreadID:   p.ThreadID,
			TurnID:     p.TurnID,
			StopReason: p.StopReason,
			InTokens:   p.Usage.InTokens,
			OutTokens:  p.Usage.OutTokens,
		}, true

	case "context.compacted":
		var p struct {
			ThreadID     string `json:"thread_id"`
			BeforeTokens int64  `json:"before_tokens"`
			AfterTokens  int64  `json:"after_tokens"`
		}
		if err := n.Decode(&p); err != nil || p.ThreadID == "" {
			return ports.Event{}, false
		}
		return ports.Event{
			Kind:         ports.EventContextCompacted,
			ThreadID:     p.ThreadID,
			BeforeTokens: p.BeforeTokens,
			AfterTokens:  p.AfterTokens,
		}, true

	case "pane.updated":
		var p struct {
			ID              string  `json:"id"`
			SessionID       *string `json:"session_id"`
			AttentionState  string  `json:"attention_state"`
			StateSource     *string `json:"state_source"`
			ProgressState   string  `json:"progress_state"`
			ProgressPercent *int    `json:"progress_percent"`
		}
		if err := n.Decode(&p); err != nil || p.ID == "" {
			return ports.Event{}, false
		}
		ev := ports.Event{
			Kind:           ports.EventPaneUpdated,
			PaneID:         p.ID,
			AttentionState: p.AttentionState,
			ProgressState:  p.ProgressState,
		}
		if p.SessionID != nil {
			ev.SessionID = *p.SessionID
		}
		if p.StateSource != nil {
			ev.StateSource = *p.StateSource
		}
		if p.ProgressPercent != nil {
			ev.ProgressPercent = *p.ProgressPercent
		}
		return ev, true

	case "pane.state_changed":
		var p struct {
			PaneID         string  `json:"pane_id"`
			AttentionState string  `json:"attention_state"`
			StateSource    *string `json:"state_source"`
		}
		if err := n.Decode(&p); err != nil || p.PaneID == "" {
			return ports.Event{}, false
		}
		ev := ports.Event{
			Kind:           ports.EventPaneStateChanged,
			PaneID:         p.PaneID,
			AttentionState: p.AttentionState,
		}
		if p.StateSource != nil {
			ev.StateSource = *p.StateSource
		}
		return ev, true

	case "thread.plan_updated":
		var p struct {
			ThreadID string `json:"thread_id"`
			Steps    []struct {
				ID     string `json:"id"`
				Title  string `json:"title"`
				Status string `json:"status"`
				Notes  string `json:"notes"`
			} `json:"steps"`
		}
		if err := n.Decode(&p); err != nil {
			return ports.Event{}, false
		}
		steps := make([]ports.PlanStep, 0, len(p.Steps))
		for _, s := range p.Steps {
			steps = append(steps, ports.PlanStep{ID: s.ID, Title: s.Title, Status: s.Status, Notes: s.Notes})
		}
		return ports.Event{Kind: ports.EventPlanUpdated, ThreadID: p.ThreadID, PlanSteps: steps}, true

	case "mcp.server_state":
		return ports.Event{Kind: ports.EventMcpServerState}, true

	case "remote.state_changed":
		var p struct {
			Name  string `json:"name"`
			State string `json:"state"`
		}
		if err := n.Decode(&p); err != nil || p.Name == "" {
			return ports.Event{}, false
		}
		return ports.Event{Kind: ports.EventRemoteState, Host: p.Name, Status: p.State}, true

	case "thread.attention_changed":
		var p struct {
			ThreadID string `json:"thread_id"`
		}
		if err := n.Decode(&p); err != nil {
			return ports.Event{}, false
		}
		return ports.Event{Kind: ports.EventAttentionChanged, ThreadID: p.ThreadID}, true

	case "workspace.focused", "workspace.closed":
		// Closing the focused workspace leaves another focused, or none: the panel lists
		// again either way.
		return ports.Event{Kind: ports.EventWorkspaceFocused}, true

	case "workspace.context_changed":
		return ports.Event{Kind: ports.EventWorkspaceContextChanged}, true

	case "skill.changed":
		return ports.Event{Kind: ports.EventSkillChanged}, true

	case "plugin.changed":
		return ports.Event{Kind: ports.EventPluginChanged}, true

	case "block.suggestion":
		var p struct {
			BlockID   string `json:"block_id"`
			SessionID string `json:"session_id"`
			Text      string `json:"text"`
		}
		if err := n.Decode(&p); err != nil || p.BlockID == "" || p.Text == "" {
			return ports.Event{}, false
		}
		return ports.Event{Kind: ports.EventBlockSuggestion, SessionID: p.SessionID, BlockID: p.BlockID, Text: p.Text}, true

	case "notification.posted":
		// The daemon has already normalized the text (REQ-NTF-001): no control characters.
		var p struct {
			Title string `json:"title"`
			Body  string `json:"body"`
			Sound string `json:"sound"`
		}
		if err := n.Decode(&p); err != nil {
			return ports.Event{}, false
		}
		return ports.Event{Kind: ports.EventNotification, Title: p.Title, Text: p.Body, Sound: p.Sound}, true
	}
	return ports.Event{}, false
}

// epochMS converts the API's UTC epoch milliseconds (Art. 6) into a time.
func epochMS(ms int64) time.Time { return time.UnixMilli(ms).UTC() }

type wireWorkspaceContextItem struct {
	ID            string `json:"id"`
	WorkspaceID   string `json:"workspace_id"`
	Kind          string `json:"kind"`
	Path          string `json:"path"`
	Label         string `json:"label"`
	MimeType      string `json:"mime_type"`
	SizeBytes     int64  `json:"size_bytes"`
	WriteApproved bool   `json:"write_approved"`
	CreatedAt     int64  `json:"created_at"`
}

func (w wireWorkspaceContextItem) toPort() ports.WorkspaceContextItem {
	return ports.WorkspaceContextItem{
		ID:            w.ID,
		WorkspaceID:   w.WorkspaceID,
		Kind:          w.Kind,
		Path:          w.Path,
		Label:         w.Label,
		MimeType:      w.MimeType,
		SizeBytes:     w.SizeBytes,
		WriteApproved: w.WriteApproved,
		CreatedAt:     w.CreatedAt,
	}
}

// WorkspaceContextList implements ports.WorkspaceContextManager.
func (d *Daemon) WorkspaceContextList(ctx context.Context, workspaceID string) ([]ports.WorkspaceContextItem, error) {
	var out struct {
		Items []wireWorkspaceContextItem `json:"items"`
	}
	if err := d.current().Call(ctx, "workspace.context.list", map[string]any{paramWorkspaceID: workspaceID}, &out); err != nil {
		return nil, notImplementedIsEmpty(err)
	}
	res := make([]ports.WorkspaceContextItem, len(out.Items))
	for i, it := range out.Items {
		res[i] = it.toPort()
	}
	return res, nil
}

// WorkspaceContextAdd implements ports.WorkspaceContextManager.
func (d *Daemon) WorkspaceContextAdd(ctx context.Context, workspaceID, kind, path, label string, writeApproved bool) (ports.WorkspaceContextItem, error) {
	params := map[string]any{
		paramWorkspaceID: workspaceID,
		"kind":           kind,
		paramPath:        path,
	}
	if label != "" {
		params["label"] = label
	}
	if writeApproved {
		params["write_approved"] = true
	}
	var out struct {
		Item wireWorkspaceContextItem `json:"item"`
	}
	if err := d.current().Call(ctx, "workspace.context.add", params, &out); err != nil {
		return ports.WorkspaceContextItem{}, err
	}
	return out.Item.toPort(), nil
}

// WorkspaceContextRemove implements ports.WorkspaceContextManager.
func (d *Daemon) WorkspaceContextRemove(ctx context.Context, workspaceID, id string) (bool, error) {
	var out struct {
		Removed bool `json:"removed"`
	}
	if err := d.current().Call(ctx, "workspace.context.remove", map[string]any{
		paramWorkspaceID: workspaceID,
		"id":             id,
	}, &out); err != nil {
		return false, err
	}
	return out.Removed, nil
}

// WorkspaceContextClear implements ports.WorkspaceContextManager.
func (d *Daemon) WorkspaceContextClear(ctx context.Context, workspaceID, kind string) (int, error) {
	params := map[string]any{paramWorkspaceID: workspaceID}
	if kind != "" {
		params["kind"] = kind
	}
	var out struct {
		RemovedCount int `json:"removed_count"`
	}
	if err := d.current().Call(ctx, "workspace.context.clear", params, &out); err != nil {
		return 0, err
	}
	return out.RemovedCount, nil
}

// WorkspaceContextSetWriteApproved implements ports.WorkspaceContextManager.
func (d *Daemon) WorkspaceContextSetWriteApproved(ctx context.Context, workspaceID, id string, approved bool) (ports.WorkspaceContextItem, error) {
	var out struct {
		Item wireWorkspaceContextItem `json:"item"`
	}
	if err := d.current().Call(ctx, "workspace.context.set_write_approved", map[string]any{
		paramWorkspaceID: workspaceID,
		"id":             id,
		"write_approved": approved,
	}, &out); err != nil {
		return ports.WorkspaceContextItem{}, err
	}
	return out.Item.toPort(), nil
}

const (
	paramMode = "mode"
	paramCWD  = "cwd"
)

func extractSpanError(attrsJSON string) string {
	if strings.TrimSpace(attrsJSON) == "" {
		return ""
	}
	var attrs struct {
		Error string `json:"error"`
	}
	if err := json.Unmarshal([]byte(attrsJSON), &attrs); err != nil {
		return ""
	}
	return strings.TrimSpace(attrs.Error)
}
