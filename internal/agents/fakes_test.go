package agents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/bus"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	toolsdomain "github.com/ecrespo/umbral/internal/tools/domain"
)

// memStore is ports.Store in memory. failAfter makes every write past the n-th fail.
type memStore struct {
	mu        sync.Mutex
	threads   map[string]domain.Thread
	messages  []domain.Message
	calls     map[string]domain.ToolCall
	callOrder []string
	rules     []secdomain.Rule
	approvals []domain.Approval
	writes    int
	failAfter int
	// beforeBegin runs between the send's read of the thread and BeginTurn's.
	beforeBegin func()
	// beforeFinish runs in the turn's goroutine as FinishTurn starts, before it writes.
	beforeFinish func()
	// failFinish makes every FinishTurn fail.
	failFinish bool
	// seen is each thread's seen_at.
	seen map[string]int64
}

func newMemStore() *memStore {
	return &memStore{threads: map[string]domain.Thread{}, calls: map[string]domain.ToolCall{}, seen: map[string]int64{}}
}

func (s *memStore) write() error {
	s.writes++
	if s.failAfter > 0 && s.writes > s.failAfter {
		return errors.New("disk full")
	}
	return nil
}

func (s *memStore) CreateThread(_ context.Context, t domain.Thread) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.threads[t.ID] = t
	return nil
}

func (s *memStore) DeleteThread(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.threads, id)
	return nil
}

func (s *memStore) SetWorktree(_ context.Context, threadID, worktreeID string, now int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.threads[threadID]
	if !ok {
		return fmt.Errorf("%w: %s", domain.ErrNotFound, threadID)
	}
	t.WorktreeID, t.UpdatedAt = worktreeID, now
	s.threads[threadID] = t
	return nil
}

func (s *memStore) SetPlan(_ context.Context, threadID string, steps []domain.PlanStep, now int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.threads[threadID]
	if !ok {
		return fmt.Errorf("%w: %s", domain.ErrNotFound, threadID)
	}
	t.Plan = append([]domain.PlanStep(nil), steps...)
	t.UpdatedAt = now
	s.threads[threadID] = t
	return nil
}

func (s *memStore) Plan(_ context.Context, threadID string) ([]domain.PlanStep, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.threads[threadID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", domain.ErrNotFound, threadID)
	}
	out := make([]domain.PlanStep, len(t.Plan))
	copy(out, t.Plan)
	return out, nil
}

func (s *memStore) ChildThreads(_ context.Context, parentThreadID string) ([]domain.Thread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []domain.Thread
	for _, t := range s.threads {
		if t.ParentThreadID == parentThreadID {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *memStore) ThreadsInWorkspace(_ context.Context, workspaceID string) ([]domain.Thread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []domain.Thread
	for _, t := range s.threads {
		if t.WorkspaceID == workspaceID {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *memStore) Thread(_ context.Context, id string) (domain.Thread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.threads[id]
	if !ok {
		return domain.Thread{}, fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	return t, nil
}

func (s *memStore) Threads(context.Context) ([]domain.Thread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]domain.Thread, 0, len(s.threads))
	for _, t := range s.threads {
		if !t.Ephemeral {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt > out[j].UpdatedAt })
	return out, nil
}

func (s *memStore) UpdateThread(_ context.Context, id string, p domain.UpdateParams, now int64) (domain.Thread, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.threads[id]
	if !ok {
		return domain.Thread{}, domain.ErrNotFound
	}
	if p.Mode != nil {
		if t.State == domain.StateRunning {
			return domain.Thread{}, domain.ErrConflict
		}
		if *p.Mode == secdomain.ModeFullAuto {
			t.FullAuto = true
		} else {
			t.Mode, t.FullAuto = *p.Mode, false
		}
	}
	if p.Model != nil {
		t.Model = *p.Model
	}
	if p.Title != nil {
		t.Title = *p.Title
	}
	if p.BudgetTokens != nil {
		t.BudgetTokens = *p.BudgetTokens
	}
	if p.AgentProfile != nil {
		t.AgentProfile = *p.AgentProfile
	}
	t.UpdatedAt = now
	s.threads[id] = t
	return t, nil
}

func (s *memStore) BeginTurn(_ context.Context, msg domain.Message, queued bool, maxCost, now int64) (domain.Message, domain.Thread, error) {
	if s.beforeBegin != nil {
		s.beforeBegin()
	}
	// The duplicate check and the write are two steps here, with room for a concurrent
	// BeginTurn in between: the real store makes them one IMMEDIATE transaction, and the
	// runtime's per-thread lock must hold on its own too.
	s.mu.Lock()
	for _, m := range s.messages {
		if msg.ClientMsgID != "" && m.ThreadID == msg.ThreadID && m.ClientMsgID == msg.ClientMsgID {
			s.mu.Unlock()
			return m, domain.Thread{}, ports.ErrDuplicate
		}
	}
	s.mu.Unlock()
	time.Sleep(time.Millisecond)
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.threads[msg.ThreadID]
	switch {
	case !ok:
		return domain.Message{}, domain.Thread{}, domain.ErrNotFound
	case t.State == domain.StateRunning || t.State == domain.StateAwaitingApproval:
		return domain.Message{}, domain.Thread{}, domain.ErrConflict
	case t.TokensUsed >= t.BudgetTokens, maxCost > 0 && t.CostMicroUSD >= maxCost:
		return domain.Message{}, domain.Thread{}, domain.ErrBudgetExceeded
	}
	if err := s.write(); err != nil {
		return domain.Message{}, domain.Thread{}, err
	}
	s.messages = append(s.messages, msg)
	t.State, t.AttentionState, t.Queued, t.UpdatedAt = domain.StateRunning, "working", queued, now
	s.threads[t.ID] = t
	return msg, t, nil
}

func (s *memStore) Dequeue(_ context.Context, id string, now int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.write(); err != nil {
		return err
	}
	t := s.threads[id]
	t.Queued, t.UpdatedAt = false, now
	s.threads[id] = t
	return nil
}

func (s *memStore) AppendMessage(_ context.Context, msg domain.Message) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.write(); err != nil {
		return err
	}
	s.messages = append(s.messages, msg)
	return nil
}

func (s *memStore) AppendContent(_ context.Context, id, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.write(); err != nil {
		return err
	}
	for i := range s.messages {
		if s.messages[i].ID == id {
			s.messages[i].Content += text
			return nil
		}
	}
	return errors.New("no such message")
}

func (s *memStore) SaveToolCall(_ context.Context, c domain.ToolCall) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.write(); err != nil {
		return err
	}
	if _, ok := s.calls[c.ID]; !ok {
		s.callOrder = append(s.callOrder, c.ID)
	}
	s.calls[c.ID] = c
	return nil
}

func (s *memStore) FinishTurn(_ context.Context, id string, state domain.State, viewed bool, u domain.Usage, now int64) error {
	if s.beforeFinish != nil {
		s.beforeFinish()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failFinish {
		return errors.New("disk full")
	}
	t := s.threads[id]
	t.State, t.UpdatedAt, t.AttentionState, t.Queued = state, now, domain.AttentionAfter(state, viewed), false
	if viewed {
		s.seen[id] = now
	}
	t.TokensUsed += u.InTokens + u.OutTokens
	t.CostMicroUSD += u.CostMicroUSD
	s.threads[id] = t
	return nil
}

func (s *memStore) MarkSeen(_ context.Context, id string, now int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.threads[id]
	if !ok {
		return false, fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	if err := s.write(); err != nil {
		return false, err
	}
	s.seen[id] = now
	if t.AttentionState != "done" {
		return false, nil
	}
	t.AttentionState = "idle"
	s.threads[id] = t
	return true, nil
}

func (s *memStore) seenAt(id string) *int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, ok := s.seen[id]
	if !ok {
		return nil
	}
	return &at
}

func (s *memStore) TurnStatus(_ context.Context, id string) (ports.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.threads[id]
	if !ok {
		return ports.Status{}, fmt.Errorf("%w: %s", domain.ErrNotFound, id)
	}
	st := ports.Status{State: t.State}
	switch t.State {
	case domain.StateRunning:
		st.Attention = "working"
	case domain.StateAwaitingApproval:
		st.Attention = "blocked"
	default:
		st.Attention = t.AttentionState
	}
	for _, m := range s.messages {
		if m.ThreadID == id && m.Role == domain.RoleUser {
			st.TurnID = m.TurnID
		}
	}
	return st, nil
}

func (s *memStore) MessageByClientID(_ context.Context, threadID, clientID string) (domain.Message, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.messages {
		if m.ThreadID == threadID && m.ClientMsgID == clientID {
			return m, true, nil
		}
	}
	return domain.Message{}, false, nil
}

func (s *memStore) Messages(_ context.Context, threadID string) ([]domain.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []domain.Message
	for _, m := range s.messages {
		if m.ThreadID == threadID {
			out = append(out, m)
		}
	}
	return out, nil
}

func (s *memStore) ToolCalls(_ context.Context, threadID string) ([]domain.ToolCall, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []domain.ToolCall
	for _, id := range s.callOrder {
		if c := s.calls[id]; c.ThreadID == threadID {
			out = append(out, c)
		}
	}
	return out, nil
}

func (s *memStore) Rules(context.Context, string) ([]secdomain.Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]secdomain.Rule(nil), s.rules...), nil
}

func (s *memStore) RequestApproval(_ context.Context, a domain.Approval) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.write(); err != nil {
		return err
	}
	s.approvals = append(s.approvals, a)
	t := s.threads[a.ThreadID]
	t.State, t.AttentionState = domain.StateAwaitingApproval, "blocked"
	s.threads[a.ThreadID] = t
	return nil
}

func (s *memStore) Approval(_ context.Context, id string) (domain.Approval, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.approvals {
		if a.ID == id {
			return a, nil
		}
	}
	return domain.Approval{}, domain.ErrNotFound
}

func (s *memStore) Approvals(_ context.Context, threadID string, all bool) ([]domain.Approval, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []domain.Approval
	for _, a := range s.approvals {
		if (all || a.State == domain.ApprovalPending) && (threadID == "" || a.ThreadID == threadID) {
			out = append(out, a)
		}
	}
	return out, nil
}

func (s *memStore) DecideApproval(_ context.Context, id string, state domain.ApprovalState, scope domain.Scope, rule *secdomain.Rule, now int64) (domain.Approval, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, a := range s.approvals {
		if a.ID != id {
			continue
		}
		if a.State != domain.ApprovalPending {
			return domain.Approval{}, domain.ErrConflict
		}
		if err := s.write(); err != nil {
			return domain.Approval{}, err
		}
		a.State, a.Scope, a.DecidedAt = state, scope, &now
		s.approvals[i] = a
		if rule != nil {
			s.rules = append(s.rules, *rule)
		}
		t := s.threads[a.ThreadID]
		if t.State == domain.StateAwaitingApproval {
			t.State, t.AttentionState = domain.StateRunning, "working"
			s.threads[a.ThreadID] = t
		}
		return a, nil
	}
	return domain.Approval{}, domain.ErrNotFound
}

// scripted is the model gateway: each call takes the next script, and remembers its request.
type scripted struct {
	mu      sync.Mutex
	scripts [][]llm.Event
	calls   []ports.ModelCall
	window  int64
	// hold, when set, keeps every stream from starting until it is closed.
	hold chan struct{}
	// pause, when set, holds every stream after its event at pauseAfter until it is closed.
	pause      chan struct{}
	pauseAfter int
	// local makes every candidate a local provider (the stall window's choice).
	local bool
	// unavailable makes Available report no candidate.
	unavailable bool
	// fastUnavailable makes class "fast" unavailable so summarizer fallback is exercised.
	fastUnavailable bool
	// spans is the span each call's context carried.
	spans []string
}

// answer is a script that says text and ends.
func answer(text string) []llm.Event {
	return []llm.Event{
		{Kind: llm.EventTextDelta, Text: text[:len(text)/2]},
		{Kind: llm.EventTextDelta, Text: text[len(text)/2:]},
		{Kind: llm.EventUsage, Usage: llm.Usage{InputTokens: 100, OutputTokens: 20, CostMicroUSD: 7}},
		{Kind: llm.EventDone, FinishReason: "stop"},
	}
}

// costly is a script that asks for one tool and costs cost micro-USD.
func costly(name, input string, cost int64) []llm.Event {
	events := callTool(name, input)
	events[1].Usage.CostMicroUSD = cost
	return events
}

// kindUnreadable marks a script whose call fails as unreadable(): it is never a real event.
const kindUnreadable llm.EventKind = "test_unreadable"

// unreadable is a script whose call fails before its first event: the provider could not read
// the tool call the model wrote (Ollama's HTTP 500 "error parsing tool call").
func unreadable() []llm.Event { return []llm.Event{{Kind: kindUnreadable}} }

// kindUnreadableInStream marks where a stream fails as unreadableInStream's does.
const kindUnreadableInStream llm.EventKind = "test_unreadable_in_stream"

// unreadableInStream is a script whose call streams reasoning, then fails: Ollama writes the
// "error parsing tool call" line in the stream, after the first event, so no fallback follows.
func unreadableInStream() []llm.Event {
	return []llm.Event{{Kind: llm.EventReasoningDelta, Text: "squash them"}, {Kind: kindUnreadableInStream}}
}

// callTool is a script that asks for one tool.
func callTool(name, input string) []llm.Event {
	return []llm.Event{
		{Kind: llm.EventToolCall, ToolCall: llm.ToolCall{ID: "prov_1", Name: name, Input: input}},
		{Kind: llm.EventUsage, Usage: llm.Usage{InputTokens: 50, OutputTokens: 10}},
		{Kind: llm.EventDone, FinishReason: "tool_calls"},
	}
}

func (m *scripted) Stream(ctx context.Context, call ports.ModelCall) (iter.Seq2[llm.Event, error], error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fastUnavailable && call.Class == summaryClass && call.Model == "" {
		return nil, fmt.Errorf("%w: no fast model configured", llm.ErrNoCandidate)
	}
	m.calls = append(m.calls, call)
	m.spans = append(m.spans, spanOf(ctx))
	if len(m.scripts) == 0 {
		return nil, fmt.Errorf("%w: no script left", llm.ErrNoCandidate)
	}
	events := m.scripts[0]
	m.scripts = m.scripts[1:]
	hold, pause, pauseAfter := m.hold, m.pause, m.pauseAfter
	return func(yield func(llm.Event, error) bool) {
		if hold != nil {
			// A provider's stream ends when its call's context does.
			select {
			case <-hold:
			case <-ctx.Done():
				yield(llm.Event{}, ctx.Err())
				return
			}
		}
		for i, ev := range events {
			if ev.Kind == kindUnreadableInStream {
				yield(llm.Event{}, &llm.ProviderError{Provider: "ol", Err: fmt.Errorf("%w: error parsing tool call", llm.ErrMalformedToolCall)})
				return
			}
			if ev.Kind == kindUnreadable {
				// The router's error for a call whose every candidate failed before its first
				// event, here because the provider could not read the model's tool call.
				yield(llm.Event{}, fmt.Errorf("%w: class %q: %w", llm.ErrNoCandidate, call.Class,
					&llm.ProviderError{Provider: "ol", Status: 500, Err: fmt.Errorf("%w: error parsing tool call", llm.ErrMalformedToolCall)}))
				return
			}
			if !yield(ev, nil) {
				return
			}
			if i == pauseAfter && pause != nil {
				select {
				case <-pause:
				case <-ctx.Done():
					yield(llm.Event{}, ctx.Err())
					return
				}
			}
		}
	}, nil
}

func (m *scripted) Window(context.Context, string, string) int64 { return m.window }

func (m *scripted) Available(_ context.Context, class, model string) bool {
	if m.unavailable {
		return false
	}
	if m.fastUnavailable && class == summaryClass && model == "" {
		return false
	}
	return true
}

func (m *scripted) Local(context.Context, string, string) bool { return m.local }

func (m *scripted) requests() []ports.ModelCall {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]ports.ModelCall(nil), m.calls...)
}

// fakeTool is one tool of fakeTools.
type fakeTool struct {
	risk secdomain.Risk
	ran  atomic.Int32
	out  string
	// optional makes "path" optional: the tool accepts {}.
	optional bool
	// actionErr, when set, is what Action returns for every call.
	actionErr error
	// tainted marks every result as untrusted content, as skill_load's are.
	tainted bool
	// runErr, when set, is what every run returns, as a tool that fails does.
	runErr error
	// runFn, when set, replaces the default Invoke reply.
	runFn func(ctx context.Context, env toolsdomain.Env, call toolsdomain.Call, grant toolsdomain.Grant) (toolsdomain.Result, error)
	// diff is what Preview shows for the tool's calls.
	diff string

	hunksMu sync.Mutex
	hunks   [][]string // each run's grant.Hunks

	envMu sync.Mutex
	env   toolsdomain.Env // the environment of the last call that ran
}

func (t *fakeTool) lastEnv() toolsdomain.Env {
	t.envMu.Lock()
	defer t.envMu.Unlock()
	return t.env
}

// fakeTools is the tool registry: every tool takes {"path": …}.
type fakeTools struct {
	tools map[string]*fakeTool
}

func (f *fakeTools) Specs() []toolsdomain.Spec {
	out := make([]toolsdomain.Spec, 0, len(f.tools))
	for name, t := range f.tools {
		out = append(out, toolsdomain.Spec{
			Name: name, Risk: t.risk, Description: name,
			InputSchema: map[string]any{"type": "object"},
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (f *fakeTools) Action(env toolsdomain.Env, call toolsdomain.Call) (secdomain.Action, error) {
	t, ok := f.tools[call.Tool]
	if !ok {
		return secdomain.Action{}, toolsdomain.ErrUnknownTool
	}
	if t.actionErr != nil {
		return secdomain.Action{}, t.actionErr
	}
	var in struct {
		Path, Command string
		Content       *string
	}
	if err := json.Unmarshal(call.Input, &in); err != nil || (in.Path == "" && in.Command == "" && !t.optional) {
		return secdomain.Action{}, toolsdomain.ErrInvalidInput
	}
	// write_file's schema requires its content, as the real registry checks before Action.
	if call.Tool == "write_file" && in.Content == nil {
		return secdomain.Action{}, toolsdomain.ErrInvalidInput
	}
	if in.Path == "" {
		in.Path = in.Command
	}
	return secdomain.Action{ThreadID: env.ThreadID, Tool: call.Tool, Risk: t.risk, Target: in.Path, Cwd: env.Cwd, WriteRoot: env.WriteRoot}, nil
}

func (f *fakeTools) Preview(_ context.Context, _ toolsdomain.Env, call toolsdomain.Call) (string, error) {
	if t, ok := f.tools[call.Tool]; ok {
		return t.diff, nil
	}
	return "", nil
}

func (f *fakeTools) Invoke(ctx context.Context, env toolsdomain.Env, call toolsdomain.Call, grant toolsdomain.Grant) (toolsdomain.Result, error) {
	if !grant.Allows() {
		return toolsdomain.Result{}, toolsdomain.ErrNotAuthorized
	}
	t := f.tools[call.Tool]
	t.ran.Add(1)
	t.hunksMu.Lock()
	t.hunks = append(t.hunks, grant.Hunks)
	t.hunksMu.Unlock()
	t.envMu.Lock()
	t.env = env
	t.envMu.Unlock()
	if t.runFn != nil {
		return t.runFn(ctx, env, call, grant)
	}
	if t.runErr != nil {
		return toolsdomain.Result{}, t.runErr
	}
	return toolsdomain.Result{Text: t.out, Summary: "done", Tainted: t.tainted}, nil
}

// checkingBus is the publisher: at the moment an event is published it checks that what the
// event reports is already in the store (DD-007), then records it.
type checkingBus struct {
	t         *testing.T
	store     *memStore
	mu        sync.Mutex
	evs       []bus.Event
	fail      []string
	ended     chan ports.TurnFinished
	approvals chan domain.Approval
	// onApproval runs in the turn's goroutine as approval.requested is published.
	onApproval func(domain.Approval)
	// onFinished runs in the turn's goroutine as thread.turn_finished is published, while the
	// runtime may still hold the turn in its map.
	onFinished func(ports.TurnFinished)
}

func (b *checkingBus) Publish(ev bus.Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch e := ev.(type) {
	case ports.ThreadDelta:
		if e.Kind == "text" && !b.persisted(e) {
			b.fail = append(b.fail, fmt.Sprintf("delta %q published before it was persisted", e.Text))
		}
	case ports.ThreadToolCall:
		b.store.mu.Lock()
		stored, ok := b.store.calls[e.Call.ID]
		b.store.mu.Unlock()
		if !ok || stored.Status != e.Call.Status {
			b.fail = append(b.fail, fmt.Sprintf("tool call %s %s published before it was persisted", e.Call.ID, e.Call.Status))
		}
	case ports.ContextCompacted:
		found := false
		b.store.mu.Lock()
		for _, m := range b.store.messages {
			found = found || m.Role == domain.RoleSystemNote
		}
		b.store.mu.Unlock()
		if !found {
			b.fail = append(b.fail, "context.compacted published before its summary was persisted")
		}
	case ports.ApprovalRequested:
		b.store.mu.Lock()
		found := false
		for _, a := range b.store.approvals {
			found = found || a.ID == e.Approval.ID
		}
		state := b.store.threads[e.Approval.ThreadID].State
		b.store.mu.Unlock()
		if !found || state != domain.StateAwaitingApproval {
			b.fail = append(b.fail, "approval.requested published before the approval and the paused thread were persisted")
		}
		defer func() {
			if b.onApproval != nil {
				b.onApproval(e.Approval)
			}
			if b.approvals != nil {
				b.approvals <- e.Approval
			}
		}()
	case ports.ThreadAttentionChanged:
		b.store.mu.Lock()
		stored := b.store.threads[e.ThreadID].AttentionState
		b.store.mu.Unlock()
		if stored != e.AttentionState {
			b.fail = append(b.fail, fmt.Sprintf("attention_changed %q published while the store holds %q", e.AttentionState, stored))
		}
	case ports.TurnFinished:
		b.store.mu.Lock()
		state := b.store.threads[e.ThreadID].State
		b.store.mu.Unlock()
		// A storage_error end is the one whose write failed: there is nothing to persist first.
		if state == domain.StateRunning && e.StopReason != domain.StopStorageError {
			b.fail = append(b.fail, "turn_finished published while the thread is still running")
		}
		defer func() {
			if b.onFinished != nil {
				b.onFinished(e)
			}
			b.ended <- e
		}()
	}
	b.evs = append(b.evs, ev)
}

// persisted reports whether the assistant message of the turn already holds everything the
// deltas so far said, this one included.
func (b *checkingBus) persisted(e ports.ThreadDelta) bool {
	var said strings.Builder
	for _, ev := range b.evs {
		if d, ok := ev.(ports.ThreadDelta); ok && d.TurnID == e.TurnID && d.Kind == "text" {
			said.WriteString(d.Text)
		}
	}
	said.WriteString(e.Text)
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	for _, m := range b.store.messages {
		if m.TurnID == e.TurnID && m.Role == domain.RoleAssistant && strings.HasSuffix(m.Content, said.String()) {
			return true
		}
	}
	return false
}

func (b *checkingBus) events() []bus.Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]bus.Event(nil), b.evs...)
}

// fakeMetrics is ports.Metrics: it counts invalid tool calls by model.
type fakeMetrics struct {
	mu      sync.Mutex
	invalid map[string]int
	stalled int
}

func (m *fakeMetrics) WaitStalled() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stalled++
}

func (m *fakeMetrics) stalledCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.stalled
}

func (m *fakeMetrics) ToolCallInvalid(model string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.invalid == nil {
		m.invalid = map[string]int{}
	}
	m.invalid[model]++
}

func (m *fakeMetrics) count(model string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.invalid[model]
}

// spanKey holds the fake tracer's span in a context.
type spanKey struct{}

func spanOf(ctx context.Context) string {
	s, _ := ctx.Value(spanKey{}).(string)
	return s
}

// tracedTurn and tracedTool are what the fake tracer saw of a span: where it started and how
// it ended.
type tracedTurn struct {
	threadID, turnID string
	end              *ports.TurnTrace
}

type tracedTool struct {
	callID, tool, parent string
	end                  *ports.ToolTrace
}

// fakeTracer is ports.Tracer: each span is a string in the context, so a test can see which
// span a model call, a tool or a log line ran inside.
type fakeTracer struct {
	mu    sync.Mutex
	turns []*tracedTurn
	tools []*tracedTool
}

func (f *fakeTracer) Turn(ctx context.Context, threadID, turnID string) (context.Context, func(ports.TurnTrace)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tt := &tracedTurn{threadID: threadID, turnID: turnID}
	f.turns = append(f.turns, tt)
	return context.WithValue(ctx, spanKey{}, "turn:"+turnID), func(end ports.TurnTrace) {
		f.mu.Lock()
		defer f.mu.Unlock()
		tt.end = &end
	}
}

func (f *fakeTracer) Tool(ctx context.Context, callID, tool string) (context.Context, func(ports.ToolTrace)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	tt := &tracedTool{callID: callID, tool: tool, parent: spanOf(ctx)}
	f.tools = append(f.tools, tt)
	return context.WithValue(ctx, spanKey{}, "tool:"+callID), func(end ports.ToolTrace) {
		f.mu.Lock()
		defer f.mu.Unlock()
		tt.end = &end
	}
}

// spanLogs is a slog handler that keeps the span each line was logged inside.
type spanLogs struct {
	mu    sync.Mutex
	lines map[string]string // message → span
}

func (h *spanLogs) Enabled(context.Context, slog.Level) bool { return true }

func (h *spanLogs) Handle(ctx context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.lines == nil {
		h.lines = map[string]string{}
	}
	h.lines[r.Message] = spanOf(ctx)
	return nil
}

func (h *spanLogs) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *spanLogs) WithGroup(string) slog.Handler      { return h }

type rig struct {
	rt      *Runtime
	store   *memStore
	models  *scripted
	tools   *fakeTools
	bus     *checkingBus
	metrics *fakeMetrics
	tracer  *fakeTracer
	logs    *spanLogs
	// maxCost is the cost cap the runtime reads, in micro-USD; 0 is none.
	maxCost *atomic.Int64
}

var ids atomic.Int64

func newID(prefix string) string {
	// Increasing, so the store's order is creation order.
	return fmt.Sprintf("%s_%026d", prefix, ids.Add(1))
}

func newRig(t *testing.T, scripts ...[]llm.Event) *rig {
	t.Helper()
	return newRigWith(t, nil, scripts...)
}

// newRigWith lets a test change the runtime's Config before New reads it.
func newRigWith(t *testing.T, configure func(*Config), scripts ...[]llm.Event) *rig {
	t.Helper()
	store := newMemStore()
	b := &checkingBus{t: t, store: store, ended: make(chan ports.TurnFinished, 16), approvals: make(chan domain.Approval, 16)}
	models := &scripted{scripts: scripts}
	tools := &fakeTools{tools: map[string]*fakeTool{
		"read_file":  {risk: secdomain.RiskReadOnly, out: "file contents"},
		"write_file": {risk: secdomain.RiskWriteFS, out: "written"},
		"run":        {risk: secdomain.RiskExec, out: "ran"},
		"list_dir":   {risk: secdomain.RiskReadOnly, out: "a b c", optional: true},
		"broken_env": {risk: secdomain.RiskWriteFS, actionErr: toolsdomain.ErrInvalidEnv},
	}}
	metrics := &fakeMetrics{}
	tracer := &fakeTracer{}
	logs := &spanLogs{}
	maxCost := &atomic.Int64{}
	cfg := Config{
		Store: store, Models: models, Tools: tools, Bus: b, NewID: newID, Metrics: metrics, Tracer: tracer,
		IsRepo: func(string) bool { return false }, Logger: slog.New(logs),
		MaxCostMicroUSD: maxCost.Load,
	}
	if configure != nil {
		configure(&cfg)
	}
	rt, err := New(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		rt.Close()
		for _, f := range b.fail {
			t.Error(f)
		}
	})
	return &rig{rt: rt, store: store, models: models, tools: tools, bus: b, metrics: metrics, tracer: tracer, logs: logs, maxCost: maxCost}
}

func (r *rig) thread(t *testing.T, p domain.CreateParams) domain.Thread {
	t.Helper()
	if p.Cwd == "" {
		p.Cwd = t.TempDir()
	}
	th, err := r.rt.Create(t.Context(), p)
	if err != nil {
		t.Fatal(err)
	}
	return th
}

// send sends text and waits for the turn to finish.
func (r *rig) send(t *testing.T, threadID, text, clientID string) (ports.SendResult, ports.TurnFinished) {
	t.Helper()
	res, err := r.rt.Send(t.Context(), ports.SendParams{ThreadID: threadID, Text: text, ClientMsgID: clientID})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	select {
	case end := <-r.bus.ended:
		return res, end
	case <-time.After(10 * time.Second):
		t.Fatal("the turn did not finish")
	}
	return res, ports.TurnFinished{}
}

// total is every invalid call counted, whatever its model.
func (m *fakeMetrics) total() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, c := range m.invalid {
		n += c
	}
	return n
}
