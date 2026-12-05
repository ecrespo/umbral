package agents

import (
	"context"
	"fmt"
	"strings"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
)

// Fork creates a branched child thread copying history (messages & tool calls), plan state,
// and taint through step N (or all steps when Step == 0) without mutating the source thread
// (REQ-HRN-008).
func (r *Runtime) Fork(ctx context.Context, p ports.ForkParams) (domain.Thread, error) {
	if strings.TrimSpace(p.ThreadID) == "" {
		return domain.Thread{}, fmt.Errorf("%w: thread_id is required", domain.ErrValidation)
	}
	if p.Step < 0 {
		return domain.Thread{}, fmt.Errorf("%w: step must be >= 0", domain.ErrValidation)
	}
	src, err := r.cfg.Store.Thread(ctx, p.ThreadID)
	if err != nil {
		return domain.Thread{}, err
	}
	msgs, err := r.cfg.Store.Messages(ctx, src.ID)
	if err != nil {
		return domain.Thread{}, err
	}
	calls, err := r.cfg.Store.ToolCalls(ctx, src.ID)
	if err != nil {
		return domain.Thread{}, err
	}
	plan, err := r.cfg.Store.Plan(ctx, src.ID)
	if err != nil {
		return domain.Thread{}, err
	}

	title := strings.TrimSpace(p.Title)
	if title == "" {
		base := src.Title
		if base == "" {
			base = src.ID
		}
		if p.Step > 0 {
			title = fmt.Sprintf("fork (step %d): %s", p.Step, base)
		} else {
			title = "fork: " + base
		}
	}

	forked, err := r.Create(ctx, domain.CreateParams{
		Title:          title,
		Mode:           src.Mode,
		Model:          src.Model,
		ModelClass:     src.ModelClass,
		Cwd:            src.Cwd,
		Workspace:      src.WorkspaceID,
		ParentThreadID: src.ID,
		HarnessProfile: src.HarnessProfile,
		MaxSteps:       src.MaxSteps,
		BudgetTokens:   src.BudgetTokens,
	})
	if err != nil {
		return domain.Thread{}, err
	}

	byMsg := map[string][]domain.ToolCall{}
	for _, c := range calls {
		byMsg[c.MessageID] = append(byMsg[c.MessageID], c)
	}

	selected := sliceMessagesAtStep(msgs, p.Step)
	for _, m := range selected {
		newMsgID := r.cfg.NewID(prefixMessage)
		cpMsg := m
		cpMsg.ID = newMsgID
		cpMsg.ThreadID = forked.ID
		cpMsg.ClientMsgID = ""
		if err := r.cfg.Store.AppendMessage(ctx, cpMsg); err != nil {
			return domain.Thread{}, err
		}
		for _, c := range byMsg[m.ID] {
			cpCall := c
			cpCall.ID = r.cfg.NewID(prefixToolCall)
			cpCall.ThreadID = forked.ID
			cpCall.MessageID = newMsgID
			if err := r.cfg.Store.SaveToolCall(ctx, cpCall); err != nil {
				return domain.Thread{}, err
			}
		}
	}

	if len(plan) > 0 {
		copiedPlan := append([]domain.PlanStep(nil), plan...)
		if err := r.cfg.Store.SetPlan(ctx, forked.ID, copiedPlan, r.now()); err != nil {
			return domain.Thread{}, err
		}
		forked.Plan = copiedPlan
	}

	return forked, nil
}

// sliceMessagesAtStep returns messages through 1-based assistant step N (all messages if step == 0).
// User and system_note messages preceding assistant step K belong to step K and are included
// whenever assistant steps seen so far < N.
func sliceMessagesAtStep(msgs []domain.Message, step int) []domain.Message {
	if step <= 0 {
		return msgs
	}
	var out []domain.Message
	assistantSteps := 0
	for _, m := range msgs {
		if m.Role == domain.RoleAssistant {
			if assistantSteps >= step {
				break
			}
			assistantSteps++
			out = append(out, m)
			continue
		}
		if assistantSteps >= step {
			break
		}
		out = append(out, m)
	}
	return out
}
