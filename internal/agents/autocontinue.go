package agents

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
)

const (
	taskCompleteMarker       = "[TASK_COMPLETE]"
	autoHopTitlePrefix       = "auto (hop "
	autoContinuePromptPrefix = "Continue autonomously from the persisted handoff checkpoint ("
	autoContinueHandoff      = "\n\n[Auto-Continue Handoff]\nAuto-continue is enabled: write a concise, concrete handoff covering COMPLETED, GIT/FILES STATE, and EXACT NEXT ACTION so the next fresh-budget thread resumes immediately without repeating completed work. Do NOT mention " + taskCompleteMarker + " in handoff notes while work remains; only end your final line with " + taskCompleteMarker + " when the user's entire request is already 100% finished with zero remaining work."
)

// maybeAutoContinue automatically forks a finished top-level native thread into a fresh
// budget and launches its continuation turn when `[agents] auto_continue` is enabled and all
// safety guardrails pass (DD-046, REQ-HRN-009).
func (r *Runtime) maybeAutoContinue(threadID string, reason domain.StopReason) {
	enabled, maxHops := r.autoContinueSettings()
	if !enabled || maxHops <= 0 || r.isClosed() {
		return
	}
	ctx := r.base
	if ctx.Err() != nil {
		return
	}

	src, err := r.cfg.Store.Thread(ctx, threadID)
	if err != nil || src.Agent != "" || src.Ephemeral {
		return
	}

	rootID, hop, chainCost := r.autoContinueChain(ctx, src)
	if hop >= maxHops {
		return
	}
	maxCost := r.maxCost()
	if pr := r.projectRouting(src.Cwd); pr != nil && pr.MaxCostMicroUSD != nil && *pr.MaxCostMicroUSD > 0 {
		if maxCost == 0 || *pr.MaxCostMicroUSD < maxCost {
			maxCost = *pr.MaxCostMicroUSD
		}
	}
	if maxCost > 0 && chainCost >= maxCost {
		return
	}

	msgs, err := r.cfg.Store.Messages(ctx, src.ID)
	if err != nil {
		return
	}
	calls, err := r.cfg.Store.ToolCalls(ctx, src.ID)
	if err != nil {
		return
	}
	plan, _ := r.cfg.Store.Plan(ctx, src.ID)
	if planAllDone(plan) {
		return
	}

	lastAssistant := latestAssistantContent(msgs)
	if hasTaskCompleteMarker(lastAssistant) {
		return
	}

	prevSummary, history, _ := rebuildHistory(msgs, calls)
	handoffBody := buildAutoContinueCheckpoint(prevSummary, history, lastAssistant, plan, hop+1, maxHops, reason)
	note := domain.Message{
		ID:        r.cfg.NewID(prefixMessage),
		ThreadID:  src.ID,
		Role:      domain.RoleSystemNote,
		Content:   handoffBody,
		CreatedAt: r.now(),
	}
	if err := r.cfg.Store.AppendMessage(ctx, note); err != nil {
		r.cfg.Logger.WarnContext(ctx, "auto_continue: failed to persist handoff checkpoint",
			slog.String("thread", src.ID), slog.Any("error", err))
		return
	}

	nextHop := hop + 1
	baseTitle := stripAutoHopPrefix(src.Title)
	if baseTitle == "" || strings.HasPrefix(baseTitle, "/") {
		if goal := latestHumanGoal(history); goal != "" {
			baseTitle = truncateGoalRunes(goal, 60)
		}
	}
	if baseTitle == "" {
		baseTitle = src.ID
	}
	title := fmt.Sprintf("auto (hop %d/%d): %s", nextHop, maxHops, baseTitle)
	child, err := r.Fork(ctx, ports.ForkParams{ThreadID: src.ID, Title: title})
	if err != nil {
		r.cfg.Logger.WarnContext(ctx, "auto_continue: fork failed",
			slog.String("thread", src.ID), slog.Any("error", err))
		return
	}

	// If default_budget_tokens was raised live since the parent was created, grant the
	// continuation child the updated budget.
	if liveBudget := r.defaultBudget(); liveBudget > 0 && liveBudget > child.BudgetTokens {
		b := liveBudget
		if updated, uErr := r.cfg.Store.UpdateThread(ctx, child.ID, domain.UpdateParams{BudgetTokens: &b}, r.now()); uErr == nil {
			child = updated
		}
	}

	r.publish(ports.ThreadAutoContinued{
		ParentThreadID: src.ID,
		ChildThreadID:  child.ID,
		RootThreadID:   rootID,
		Hop:            nextHop,
		MaxHops:        maxHops,
		Reason:         string(reason),
	})

	prompt := fmt.Sprintf(
		"%shop %d/%d after %s). Do not repeat already completed steps; execute the next pending action directly until the full request is complete.",
		autoContinuePromptPrefix, nextHop, maxHops, reason,
	)
	if _, err := r.Send(ctx, ports.SendParams{ThreadID: child.ID, Text: prompt}); err != nil {
		r.cfg.Logger.WarnContext(ctx, "auto_continue: failed to start continuation turn",
			slog.String("parent", src.ID), slog.String("child", child.ID), slog.Any("error", err))
	}
}

func (r *Runtime) autoContinueChain(ctx context.Context, src domain.Thread) (rootID string, hop int, chainCost int64) {
	rootID = src.ID
	chainCost = src.CostMicroUSD
	cur := src
	seen := map[string]bool{src.ID: true}
	// Count only consecutive unattended auto-continue hops since the most recent
	// human-initiated prompt; if the user sent a new prompt on an `auto (hop N/N)` thread,
	// reset the consecutive hop counter to 0 while keeping cumulative chainCost intact.
	countingHops := strings.HasPrefix(src.Title, autoHopTitlePrefix) && r.threadLastTurnWasAuto(ctx, src.ID)
	if countingHops {
		hop = 1
	}
	for cur.ParentThreadID != "" {
		if seen[cur.ParentThreadID] {
			break
		}
		seen[cur.ParentThreadID] = true
		parent, err := r.cfg.Store.Thread(ctx, cur.ParentThreadID)
		if err != nil {
			break
		}
		rootID = parent.ID
		chainCost += parent.CostMicroUSD
		if countingHops && strings.HasPrefix(parent.Title, autoHopTitlePrefix) && r.threadLastTurnWasAuto(ctx, parent.ID) {
			hop++
		} else {
			countingHops = false
		}
		cur = parent
	}
	return rootID, hop, chainCost
}

func (r *Runtime) threadLastTurnWasAuto(ctx context.Context, threadID string) bool {
	msgs, err := r.cfg.Store.Messages(ctx, threadID)
	if err != nil {
		return true
	}
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == domain.RoleUser && strings.TrimSpace(msgs[i].Content) != "" {
			return strings.HasPrefix(strings.TrimSpace(msgs[i].Content), autoContinuePromptPrefix)
		}
	}
	return true
}

func stripAutoHopPrefix(title string) string {
	s := strings.TrimSpace(title)
	for {
		if strings.HasPrefix(s, autoHopTitlePrefix) {
			if idx := strings.Index(s, "): "); idx > 0 {
				s = strings.TrimSpace(s[idx+3:])
				continue
			}
		}
		if strings.HasPrefix(s, "fork: ") {
			s = strings.TrimSpace(strings.TrimPrefix(s, "fork: "))
			continue
		}
		break
	}
	return s
}

func planAllDone(plan []domain.PlanStep) bool {
	if len(plan) == 0 {
		return false
	}
	for _, s := range plan {
		if s.Status != "done" {
			return false
		}
	}
	return true
}

func latestAssistantContent(msgs []domain.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == domain.RoleAssistant && strings.TrimSpace(msgs[i].Content) != "" {
			return strings.TrimSpace(msgs[i].Content)
		}
	}
	return ""
}

func buildAutoContinueCheckpoint(prevSummary string, history []llm.Message, lastAssistant string, plan []domain.PlanStep, nextHop, maxHops int, reason domain.StopReason) string {
	var b strings.Builder
	fmt.Fprintf(&b, "AUTO-CONTINUE HANDOFF (hop %d/%d · previous stop: %s)\n", nextHop, maxHops, reason)
	if strings.TrimSpace(prevSummary) != "" {
		b.WriteString("\nPRIOR CHECKPOINT:\n")
		b.WriteString(strings.TrimSpace(prevSummary))
		b.WriteString("\n")
	}
	if len(plan) > 0 {
		b.WriteString("\nPLAN STATE:\n")
		for _, s := range plan {
			mark := "[ ]"
			switch s.Status {
			case "done":
				mark = "[x]"
			case "in_progress":
				mark = "[~]"
			case "blocked":
				mark = "[!]"
			}
			fmt.Fprintf(&b, "- %s %s\n", mark, s.Title)
		}
	}
	if strings.TrimSpace(lastAssistant) != "" {
		b.WriteString("\nLATEST HANDOFF SUMMARY:\n")
		b.WriteString(strings.TrimSpace(lastAssistant))
		b.WriteString("\n")
	}
	if toolResults := trailingToolResults(history); len(toolResults) > 0 {
		b.WriteString("\nCOMPLETED TOOL & SUBAGENT RESULTS (DO NOT RE-RUN):\n")
		const maxPerToolRunes = 3000
		const maxTotalRunes = 12000
		total := 0
		for _, tr := range toolResults {
			if total >= maxTotalRunes {
				break
			}
			body := truncateGoalRunes(strings.TrimSpace(tr.text), min(maxPerToolRunes, maxTotalRunes-total))
			if body == "" {
				continue
			}
			fmt.Fprintf(&b, "- [%s]: %s\n", tr.name, body)
			total += len([]rune(body))
		}
	}
	return ensureSummaryPreservesGoal(b.String(), prevSummary, history)
}

type handoffToolResult struct {
	name string
	text string
}

// trailingToolResults extracts tool outputs (especially completed `delegate_subagent` reports)
// recorded after the last assistant message so an auto-continue fork triggered right after a
// tool batch never loses completed subagent work and never re-runs the same phase.
func trailingToolResults(history []llm.Message) []handoffToolResult {
	lastAssistantIdx := -1
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == llm.RoleAssistant {
			lastAssistantIdx = i
			break
		}
	}
	if lastAssistantIdx < 0 || lastAssistantIdx >= len(history)-1 {
		return nil
	}
	callNames := make(map[string]string, len(history[lastAssistantIdx].ToolCalls))
	for _, tc := range history[lastAssistantIdx].ToolCalls {
		callNames[tc.ID] = tc.Name
	}
	var out []handoffToolResult
	for i := lastAssistantIdx + 1; i < len(history); i++ {
		if history[i].Role != llm.RoleTool {
			continue
		}
		text := strings.TrimSpace(history[i].Text)
		if text == "" {
			continue
		}
		name := callNames[history[i].ToolCallID]
		if name == "" {
			name = "tool_call"
		}
		out = append(out, handoffToolResult{name: name, text: text})
	}
	return out
}

// hasTaskCompleteMarker reports whether the assistant ended its reply with the standalone
// [TASK_COMPLETE] sentinel. Inline mentions inside prose or backticks (e.g.
// "- **NO emitir `[TASK_COMPLETE]`** hasta PR a `develop` en verde.") do NOT suppress
// auto-continue.
func hasTaskCompleteMarker(reply string) bool {
	trimmed := strings.TrimSpace(reply)
	if trimmed == "" {
		return false
	}
	// Strip optional trailing sentence punctuation and bold/italic emphasis, never backticks.
	cleaned := strings.TrimRight(trimmed, " \t\r\n.!*;")
	if !strings.HasSuffix(cleaned, taskCompleteMarker) {
		return false
	}
	before := cleaned[:len(cleaned)-len(taskCompleteMarker)]
	if before == "" {
		return true
	}
	last := before[len(before)-1]
	return last == ' ' || last == '\t' || last == '\n' || last == '\r' || last == '*'
}
