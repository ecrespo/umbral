package agents

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	ctxdomain "github.com/ecrespo/umbral/internal/context/domain"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
)

// On-demand compaction bounds (delta `2026-12-proactive-context-compaction`, API §5.58).
const (
	MaxCompactFocusChars = 1000
	minMessagesToCompact = 4
	summaryPreviewRunes  = 240
)

var _ ports.CompactThreads = (*Runtime)(nil)

// Compact summarizes an idle thread's post-checkpoint history into a persisted RoleSystemNote
// checkpoint and publishes `context.compacted` (API §5.58, REQ-CTX-004, REQ-HRN-004).
func (r *Runtime) Compact(ctx context.Context, p ports.CompactParams) (ports.CompactResult, error) {
	threadID := strings.TrimSpace(p.ThreadID)
	if threadID == "" {
		return ports.CompactResult{}, fmt.Errorf("%w: thread_id is required", domain.ErrValidation)
	}
	focus := strings.TrimSpace(p.Focus)
	if utf8.RuneCountInString(focus) > MaxCompactFocusChars {
		return ports.CompactResult{}, fmt.Errorf("%w: focus exceeds %d characters", domain.ErrValidation, MaxCompactFocusChars)
	}

	lock := r.threadLock(threadID)
	lock.Lock()
	defer lock.Unlock()

	th, err := r.cfg.Store.Thread(ctx, threadID)
	if err != nil {
		return ports.CompactResult{}, err
	}
	if th.Agent != "" {
		return ports.CompactResult{}, fmt.Errorf("%w: hosted agent threads manage their own context", domain.ErrValidation)
	}
	if r.isTurnActive(th.ID) || th.State == domain.StateRunning || th.State == domain.StateAwaitingApproval || th.Queued {
		return ports.CompactResult{}, fmt.Errorf("%w: a turn is currently active on thread %s", domain.ErrConflict, th.ID)
	}

	msgs, err := r.cfg.Store.Messages(ctx, th.ID)
	if err != nil {
		return ports.CompactResult{}, err
	}
	calls, err := r.cfg.Store.ToolCalls(ctx, th.ID)
	if err != nil {
		return ports.CompactResult{}, err
	}

	prevSummary, history, _ := rebuildHistory(msgs, calls)
	beforeTokens := ctxdomain.EstimateRequest(llm.Request{Messages: history})
	if prevSummary != "" {
		beforeTokens += ctxdomain.EstimateText(ctxdomain.SummaryHeader() + prevSummary)
	}
	if len(history) == 0 || (prevSummary == "" && len(history) < minMessagesToCompact) {
		return ports.CompactResult{
			BeforeTokens: beforeTokens,
			AfterTokens:  beforeTokens,
			Compacted:    false,
		}, nil
	}

	// Micro-prune huge stale tool results before sending to the summarizer so compaction stays
	// fast and cheap even on tool-heavy sessions.
	pruned, _ := ctxdomain.MicroPruneToolOutputs(history, 2048, 4)

	sysPrompt := summaryPrompt
	if focus != "" {
		sysPrompt += "\nFocus especially on preserving: " + focus
	}
	ctx = r.withProjectCtx(ctx, th.Cwd)
	win := r.cfg.Models.Window(ctx, summaryClass, "")
	if win <= 0 {
		win = r.cfg.Models.Window(ctx, th.ModelClass, th.Model)
	}
	if win <= 0 {
		win = defaultMaxSoftCompactionWindow
	}
	inputLimit := ctxdomain.NewBudget(win, summaryMaxTokens).Available() - ctxdomain.EstimateText(sysPrompt)
	if inputLimit < 1024 {
		inputLimit = 1024
	}
	transcript := ctxdomain.SummaryInput(pruned, prevSummary, inputLimit)

	summary, _, err := r.summarizeTranscript(ctx, th, "", sysPrompt, transcript, nil)
	if err != nil {
		if errors.Is(err, llm.ErrNoCandidate) {
			return ports.CompactResult{}, fmt.Errorf("%w: %w", domain.ErrProviderUnavailable, err)
		}
		return ports.CompactResult{}, err
	}
	if summary == "" {
		return ports.CompactResult{}, fmt.Errorf("%w: model returned an empty compaction summary", domain.ErrProviderUnavailable)
	}

	summary = ensureSummaryPreservesGoal(summary, prevSummary, pruned)
	note := domain.Message{
		ID:        r.cfg.NewID(prefixMessage),
		ThreadID:  th.ID,
		Role:      domain.RoleSystemNote,
		Content:   summary,
		CreatedAt: r.now(),
	}
	if err := r.cfg.Store.AppendMessage(ctx, note); err != nil {
		return ports.CompactResult{}, err
	}
	afterTokens := ctxdomain.EstimateText(ctxdomain.SummaryHeader() + summary)
	r.publish(ports.ContextCompacted{
		ThreadID:     th.ID,
		BeforeTokens: beforeTokens,
		AfterTokens:  afterTokens,
	})
	return ports.CompactResult{
		BeforeTokens:   beforeTokens,
		AfterTokens:    afterTokens,
		Compacted:      true,
		SummaryPreview: compactSummaryPreview(summary),
	}, nil
}

func (r *Runtime) isTurnActive(threadID string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, ok := r.turns[threadID]
	return ok
}

// rebuildHistory reconstructs the latest checkpoint summary, post-checkpoint LLM message list,
// and cumulative taint flag from stored thread messages and tool calls.
func rebuildHistory(msgs []domain.Message, calls []domain.ToolCall) (summary string, history []llm.Message, tainted bool) {
	byMessage := map[string][]domain.ToolCall{}
	for _, c := range calls {
		byMessage[c.MessageID] = append(byMessage[c.MessageID], c)
		tainted = tainted || c.Tainted
	}
	for _, m := range msgs {
		tainted = tainted || m.Tainted
		switch m.Role {
		case domain.RoleUser:
			history = append(history, llm.Message{Role: llm.RoleUser, Text: m.Content})
		case domain.RoleAssistant:
			am := llm.Message{Role: llm.RoleAssistant, Text: m.Content}
			for _, c := range byMessage[m.ID] {
				am.ToolCalls = append(am.ToolCalls, llm.ToolCall{ID: c.ID, Name: c.Tool, Input: string(c.Args)})
			}
			history = append(history, am)
			for _, c := range byMessage[m.ID] {
				history = append(history, toolMessage(c))
			}
		case domain.RoleSystemNote:
			// Multi-turn checkpoint reuse (REQ-HRN-004): adopt the latest compaction checkpoint
			// and drop pre-checkpoint messages so subsequent turns do not resend them.
			if strings.TrimSpace(m.Content) != "" {
				summary = m.Content
				history = nil
			}
		}
	}
	return summary, history, tainted
}

func compactSummaryPreview(summary string) string {
	oneLine := strings.Join(strings.Fields(summary), " ")
	runes := []rune(oneLine)
	if len(runes) <= summaryPreviewRunes {
		return oneLine
	}
	return string(runes[:summaryPreviewRunes-1]) + "…"
}
