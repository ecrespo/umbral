package agents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	agentdefsdomain "github.com/ecrespo/umbral/internal/agentdefs/domain"
	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	ctxdomain "github.com/ecrespo/umbral/internal/context/domain"
	harnessdomain "github.com/ecrespo/umbral/internal/harness/domain"
	hooksdomain "github.com/ecrespo/umbral/internal/hooks/domain"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/slots"
	toolsdomain "github.com/ecrespo/umbral/internal/tools/domain"
)

// errStorage marks a write that failed: the turn stops with storage_error, and nothing that
// was not persisted is published or run (Analyze C-01, delta `2026-09-agent-runtime`).
var errStorage = errors.New("storage")

func storageErr(err error) error { return fmt.Errorf("%w: %w", errStorage, err) }

// unknown is the value a label or a state takes when the runtime does not know it: a turn's
// end that was not written, a model the router did not name, a tool the registry lacks.
const (
	unknown           = "unknown"
	spanStatusError   = "error"
	spanAttrToolCalls = "tool_calls"
)

// turnRun is one turn's state.
type turnRun struct {
	r      *Runtime
	thread domain.Thread
	turnID string
	// slot is the turn's place under max_concurrent_turns; run waits for it first.
	slot *slots.Ticket
	// prompt is the user's message as persisted: what a hosted agent is sent.
	prompt string
	// cwd and writeRoot are where the turn runs, read once as it starts: the thread's own, or
	// its active worktree's (REQ-WT-002). writeRoots holds additional workspace folders with
	// explicit 1-by-1 write_approved=true (REQ-WS-011).
	cwd            string
	writeRoot      string
	writeRoots     []string
	workspaceItems []ports.WorkspaceContextItem
	// mode is the mode the turn decides under, read with them (REQ-ORC-004).
	mode    secdomain.Mode
	rules   []secdomain.Rule
	tools   []llm.ToolSpec
	tainted bool
	usage   domain.Usage
	steps   int
	stepIdx int

	// model is the catalog id that served the last model call, as the router reports it.
	model string
	// notJSON are the calls of this step whose input was not JSON, by call id.
	notJSON map[string]bool
	// invalid is set when this step made an invalid call; repairing, when the step before
	// did, so this step is its one retry (REQ-AGT-006).
	invalid      bool
	repairing    bool
	repairConsec int
	repairTotal  int
	// ended is how the tool call running now ended, for its span.
	ended ports.ToolTrace
	// known are the registry's tools, the names a span may carry.
	known map[string]bool

	// system is the base prompt; summary is the one compaction left (delta
	// `2026-09-context-budget`, decision 5); history is what the model reads after them.
	system                  string
	summary                 string
	history                 []llm.Message
	lastEstimatedTokens     int64
	lastActualInTokens      int64
	compactedAt70           bool
	lastCompactStep         int
	turnImages              []llm.ImagePart
	turnMedia               []llm.MediaPart
	pendingToolImages       []llm.ImagePart
	pendingToolImageSources []string
	vision                  bool
	lastAnswer              string
	htc                     *harnessdomain.TurnContext
	abortReason             domain.StopReason
	profile                 *agentdefsdomain.Profile
}

// runTurn is the turn's loop: a model call, then the tools it asked for, until the model
// answers without asking for one or a limit stops it (REQ-AGT-008).
// It returns how the turn ended: its stop reason, and the moment its end was written, 0 when
// the write failed.
func (r *Runtime) runTurn(ctx context.Context, thread domain.Thread, msg domain.Message, images []llm.ImagePart, media []llm.MediaPart, slot *slots.Ticket) (domain.StopReason, int64) {
	stop, ended, _, _, _ := r.runTurnDetailed(ctx, thread, msg, images, media, slot)
	return stop, ended
}

func (r *Runtime) runTurnDetailed(ctx context.Context, thread domain.Thread, msg domain.Message, images []llm.ImagePart, media []llm.MediaPart, slot *slots.Ticket) (domain.StopReason, int64, domain.Usage, bool, string) {
	ctx = r.withProjectCtx(ctx, thread.Cwd)
	turnID := msg.TurnID
	// The turn's span holds everything below: model calls, tools and log lines (REQ-OBS-001).
	ctx, endSpan := r.cfg.Tracer.Turn(ctx, thread.ID, turnID)
	t := &turnRun{r: r, thread: thread, turnID: turnID, slot: slot, prompt: msg.Content, turnImages: images, turnMedia: media}
	stop := t.run(ctx)

	// Fold any child subagent spend into this turn's persisted usage (REQ-HRN-007).
	sub := r.subagentUsage(thread.ID)
	totalUsage := domain.Usage{
		InTokens:     t.usage.InTokens + sub.InTokens,
		OutTokens:    t.usage.OutTokens + sub.OutTokens,
		CostMicroUSD: t.usage.CostMicroUSD + sub.CostMicroUSD,
	}

	// A cancelled turn — thread.cancel, or the daemon closing — leaves the thread stopped
	// (API §7); every other end leaves it idle.
	state := domain.StateIdle
	if stop == domain.StopCancelled {
		state = domain.StateStopped
	}
	// The end is written even when the turn was cancelled: that is what lets the thread take
	// the next message.
	ended, viewed, err := r.finishTurn(context.WithoutCancel(ctx), thread.ID, state, totalUsage)
	if err != nil {
		r.cfg.Logger.ErrorContext(ctx, "a turn's end could not be written", slog.String("thread", thread.ID),
			slog.String("turn", turnID), slog.Any("error", err))
		stop, ended = domain.StopStorageError, 0
	}
	endState := domain.AttentionAfter(state, viewed)
	switch {
	case ended == 0:
		// Nothing was written: the store still says running, so the end is not known.
		endState = unknown
	case state == domain.StateStopped:
		endState = string(domain.StateStopped)
	}
	endSpan(ports.TurnTrace{StopReason: stop, Model: t.model, Steps: t.steps, Usage: totalUsage})
	r.mu.Lock()
	r.ends.add(thread.ID, turnID, endState)
	r.mu.Unlock()
	r.publish(ports.TurnFinished{ThreadID: thread.ID, TurnID: turnID, StopReason: stop, Usage: totalUsage, EndState: endState})
	return stop, ended, totalUsage, t.tainted, t.model
}

func (t *turnRun) run(ctx context.Context) domain.StopReason {
	if err := t.takeSlot(ctx); err != nil {
		return t.stopFor(ctx, err)
	}
	if t.thread.Agent != "" {
		return t.runExternal(ctx)
	}
	if err := t.prepare(ctx); err != nil {
		return t.stopFor(ctx, err)
	}
	if t.r.cfg.Harness != nil {
		t.htc = &harnessdomain.TurnContext{
			ThreadID:     t.thread.ID,
			TurnID:       t.turnID,
			AgentProfile: t.thread.AgentProfile,
			Model:        t.thread.Model,
			CWD:          t.cwd,
			WriteRoot:    t.writeRoot,
			Mode:         string(t.mode),
			Profile:      t.r.cfg.HarnessProfile,
			SystemPrompt: t.system,
		}
		if err := t.r.cfg.Harness.BeforeTurn(ctx, t.htc); err != nil {
			return t.stopFor(ctx, err)
		}
		if t.htc.SystemPrompt != "" {
			t.system = t.htc.SystemPrompt
		}
	}
	var lastStepHadTools, didBudgetWrapUp bool
	emptyAnswerRetries := 0
	const maxEmptyAnswerRetries = 2
	for step := 0; ; step++ {
		if step >= t.thread.MaxSteps {
			return domain.StopMaxSteps
		}
		if t.overCostCap() {
			return domain.StopBudget
		}
		sub := t.r.subagentUsage(t.thread.ID)
		spent := t.thread.TokensUsed + t.usage.InTokens + t.usage.OutTokens + sub.InTokens + sub.OutTokens
		maxStepsWrapUp := step > 0 && step == t.thread.MaxSteps-1
		// If a tool/subagent batch just pushed spent past BudgetTokens, allow one final
		// tool-free synthesis step (unless overCostCap) so the orchestrator can summarize
		// completed subagent reports before stopping and auto-forking.
		budgetWrapUp := !maxStepsWrapUp && !didBudgetWrapUp && step > 0 && ((t.thread.BudgetTokens >= minWrapUpBudgetTokens && spent*100 >= t.thread.BudgetTokens*budgetWrapUpPct) ||
			(spent >= t.thread.BudgetTokens && lastStepHadTools && t.thread.BudgetTokens >= minWrapUpBudgetTokens))
		if spent >= t.thread.BudgetTokens && !budgetWrapUp {
			return domain.StopBudget
		}
		t.stepIdx = step + 1
		t.steps = t.stepIdx
		if t.htc != nil {
			t.htc.StepIndex = t.stepIdx
		}
		wrapUpPrompt := ""
		switch {
		case maxStepsWrapUp:
			wrapUpPrompt = maxStepsWrapUpPrompt
		case budgetWrapUp:
			didBudgetWrapUp = true
			wrapUpPrompt = budgetWrapUpPrompt
		}
		if wrapUpPrompt != "" {
			if ac, _ := t.r.autoContinueSettings(); ac {
				wrapUpPrompt += autoContinueHandoff
			}
		}
		stepCtx, endStep := t.startSpan(ctx, "step", fmt.Sprintf("step.%d", t.stepIdx), t.stepIdx, nil)
		calls, err := t.step(stepCtx, wrapUpPrompt)
		if err != nil && t.unreadableCall(stepCtx, err) {
			endStep(spanStatusError, map[string]any{"repair": true})
			continue
		}
		if err != nil {
			endStep(spanStatusError, map[string]any{spanStatusError: err.Error()})
			return t.stopFor(ctx, err)
		}
		if maxStepsWrapUp {
			endStep("ok", map[string]any{spanAttrToolCalls: len(calls), "max_steps_wrapup": true})
			return domain.StopMaxSteps
		}
		if budgetWrapUp {
			endStep("ok", map[string]any{spanAttrToolCalls: len(calls), "budget_wrapup": true})
			return domain.StopBudget
		}
		if len(calls) == 0 {
			if strings.TrimSpace(t.lastAnswer) == "" && step > 0 && emptyAnswerRetries < maxEmptyAnswerRetries {
				emptyAnswerRetries++
				endStep("ok", map[string]any{spanAttrToolCalls: 0, "empty_retry": emptyAnswerRetries})
				t.history = append(t.history, llm.Message{
					Role: llm.RoleUser,
					Text: "Your previous step produced an empty response with no tool calls after tool execution. Continue immediately with the next pending action or deliver your final summary.",
				})
				continue
			}
			if t.r.cfg.Harness != nil && t.htc != nil {
				vCtx, endVerify := t.startSpan(stepCtx, "verify", "harness.before_stop", t.stepIdx, nil)
				verdict, vErr := t.r.cfg.Harness.BeforeStop(vCtx, t.htc, t.lastAnswer)
				if vErr != nil {
					endVerify(spanStatusError, map[string]any{spanStatusError: vErr.Error()})
					endStep(spanStatusError, map[string]any{spanStatusError: vErr.Error()})
					return t.stopFor(ctx, vErr)
				}
				if !verdict.Allow {
					endVerify(spanStatusError, verdict.SpanAttrs)
					endStep("ok", map[string]any{spanAttrToolCalls: 0, "verify_retry": true})
					if verdict.Feedback != "" {
						t.history = append(t.history, llm.Message{Role: llm.RoleUser, Text: verdict.Feedback})
					}
					continue
				}
				endVerify("ok", verdict.SpanAttrs)
			}
			endStep("ok", map[string]any{spanAttrToolCalls: 0})
			return domain.StopEndTurn
		}
		t.invalid = false
		t.abortReason = ""
		lastStepHadTools = len(calls) > 0
		if err := t.runToolBatch(stepCtx, calls); err != nil {
			t.pendingToolImages = nil
			t.pendingToolImageSources = nil
			endStep(spanStatusError, map[string]any{spanStatusError: err.Error()})
			return t.stopFor(ctx, err)
		}
		t.flushPendingToolImages(stepCtx)
		if t.abortReason != "" {
			endStep(spanStatusError, map[string]any{"stop_reason": string(t.abortReason)})
			return t.abortReason
		}
		endStep("ok", map[string]any{spanAttrToolCalls: len(calls)})
		t.repairing = t.invalid
	}
}

// takeSlot waits, when the turn was held, for its place under max_concurrent_turns
// (REQ-ORC-002). A cancel meanwhile ends the turn cancelled before anything is read or sent.
// Once granted, the thread is written as no longer queued, and the turn's stall clock starts
// then: waiting for a slot is not inactivity.
func (t *turnRun) takeSlot(ctx context.Context) error {
	if !t.thread.Queued {
		return nil
	}
	if err := t.slot.Wait(ctx); err != nil {
		return err
	}
	// A slot freed by a turn the same stop cancelled can be granted as this turn's context
	// ends; the stop wins, so a held turn never starts during Close.
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := t.r.cfg.Store.Dequeue(ctx, t.thread.ID, t.r.now()); err != nil {
		return storageErr(err)
	}
	t.thread.Queued = false
	t.r.mu.Lock()
	if tr := t.r.turns[t.thread.ID]; tr != nil && tr.id == t.turnID {
		tr.live.queued, tr.live.lastAt, tr.live.lastEvent = false, t.r.cfg.Now(), activityTurnStarted
	}
	t.r.mu.Unlock()
	return nil
}

// errBudget is a step that found the cost cap reached between its compaction and its call.
var errBudget = errors.New("agents: the thread's cost cap is reached")

// overCostCap reports whether the thread's spend — what earlier turns cost plus this one so far,
// compaction included — has reached the cap now in force (REQ-AGT-008, delta
// `2026-10-cost-cap`). It is checked before every priced call, so a thread overshoots the cap
// by one call at most: a stream cannot be priced until it ends.
func (t *turnRun) overCostCap() bool {
	limit := t.r.maxCost()
	if pr := t.r.projectRouting(t.thread.Cwd); pr != nil && pr.MaxCostMicroUSD != nil && *pr.MaxCostMicroUSD > 0 {
		if limit == 0 || *pr.MaxCostMicroUSD < limit {
			limit = *pr.MaxCostMicroUSD
		}
	}
	sub := t.r.subagentUsage(t.thread.ID)
	return limit > 0 && t.thread.CostMicroUSD+t.usage.CostMicroUSD+sub.CostMicroUSD >= limit
}

// stopFor maps what ended a turn early to its stop reason.
func (t *turnRun) stopFor(ctx context.Context, err error) domain.StopReason {
	switch {
	case ctx.Err() != nil:
		return domain.StopCancelled
	case errors.Is(err, errStorage):
		t.r.cfg.Logger.ErrorContext(ctx, "a turn stopped: a write failed", slog.String("thread", t.thread.ID),
			slog.String("turn", t.turnID), slog.Any("error", err))
		return domain.StopStorageError
	case errors.Is(err, ctxdomain.ErrContextOverflow):
		return domain.StopContextOverflow
	case errors.Is(err, errBudget):
		return domain.StopBudget
	case errors.Is(err, ports.ErrAgentFailed), errors.Is(err, ports.ErrAgentRefused):
		t.r.cfg.Logger.WarnContext(ctx, "a turn stopped: the hosted agent failed", slog.String("thread", t.thread.ID),
			slog.String("turn", t.turnID), slog.String("agent", t.thread.Agent), slog.Any("error", err))
		return domain.StopAgentError
	case errors.Is(err, errRepairFailed), errors.Is(err, llm.ErrMalformedToolCall):
		t.r.cfg.Logger.WarnContext(ctx, "a turn stopped: a tool call was invalid after its repair", slog.String("thread", t.thread.ID),
			slog.String("turn", t.turnID), slog.String("model", t.servedModel()))
		return domain.StopToolError
	default:
		t.r.cfg.Logger.WarnContext(ctx, "a turn stopped: the model call failed", slog.String("thread", t.thread.ID),
			slog.String("turn", t.turnID), slog.Any("error", err))
		return domain.StopProviderError
	}
}

// prepare reads what the turn needs once: the history, the rules, the tools the mode
// exposes, and the system prompt with the rules files, the skill catalog and git state.
func (t *turnRun) prepare(ctx context.Context) error {
	cfg := t.r.cfg
	place, err := t.r.place(ctx, t.thread)
	if err != nil {
		// The worktree's row, or the check that it is still on disk, could not be read.
		return storageErr(err)
	}
	t.cwd, t.writeRoot, t.mode = place.Cwd, place.WriteRoot, place.Mode
	if t.thread.AgentProfile != "" && cfg.Profiles != nil {
		if prof, pErr := t.r.resolveProfile(ctx, t.thread.AgentProfile, t.cwd); pErr == nil {
			t.profile = prof
			pr := llm.ProjectRoutingOf(ctx)
			if prof != nil && prof.Model == "" && prof.ModelClass != "" &&
				pr != nil && len(pr.Classes[prof.ModelClass]) > 0 &&
				(t.thread.Model == "" || t.thread.Model == pr.EffectiveModel()) {
				t.thread.Model = ""
				t.thread.ModelClass = prof.ModelClass
			} else if prof != nil && prof.Model == "" && prof.ModelClass == modelClassPlan && t.thread.Model != "" {
				if prov := providerOfModel(t.thread.Model); prov != "" {
					if roleModel := t.r.resolveProviderRole(ctx, prov, prof.ModelClass); roleModel != "" {
						t.thread.Model = roleModel
						t.thread.ModelClass = prof.ModelClass
					}
				}
			}
		}
	}
	if err := t.loadWorkspaceContext(ctx); err != nil {
		return storageErr(err)
	}
	rules, err := cfg.Store.Rules(ctx, t.thread.ID)
	if err != nil {
		return storageErr(err)
	}
	t.rules = rules
	t.known = map[string]bool{}
	for _, spec := range cfg.Tools.Specs() {
		t.known[spec.Name] = true
		// REQ-AGT-009: `ask` offers only ReadOnly tools; the policy refuses the rest anyway.
		// REQ-AGP-004: declarative profile tool allowlist/denylist/MCP filter narrows exposed tools.
		if secdomain.Exposed(t.mode, spec.Risk) && profileAllowsTool(t.profile, spec.Name) {
			t.tools = append(t.tools, llm.ToolSpec{Name: spec.Name, Description: spec.Description, InputSchema: spec.InputSchema})
		}
	}
	if err := t.loadHistory(ctx); err != nil {
		return storageErr(err)
	}
	t.attachTurnImages(ctx)
	t.attachTurnMedia()
	in := ctxdomain.SystemInput{Cwd: t.cwd, Mode: string(t.mode)}
	if cfg.Context != nil {
		if in.Rules, err = cfg.Context.Rules(ctx, t.cwd); err != nil {
			return err
		}
		if in.Git, err = cfg.Context.Git(ctx, t.cwd); err != nil {
			return err
		}
	}
	// Read for every turn, so an install, enable or disable reaches the next one (REQ-SKL-007).
	if cfg.Skills != nil {
		if in.Skills, err = cfg.Skills.Catalog(ctx); err != nil {
			return err
		}
		in.Skills = filterSkillsForProfile(t.profile, in.Skills)
	}
	t.gatherWorkspacePromptContext(ctx, &in)
	t.system, err = ctxdomain.RenderSystem(in)
	if err != nil {
		return err
	}
	t.system = appendProfileSystemPrompt(t.system, t.profile)
	return nil
}

// loadHistory rebuilds what the model reads from the stored messages and tool calls: each
// assistant message with the calls it made and their results. A call a crash left pending is
// answered as interrupted, so the history the model reads stays well formed.
func (t *turnRun) loadHistory(ctx context.Context) error {
	msgs, err := t.r.cfg.Store.Messages(ctx, t.thread.ID)
	if err != nil {
		return err
	}
	calls, err := t.r.cfg.Store.ToolCalls(ctx, t.thread.ID)
	if err != nil {
		return err
	}
	summary, history, tainted := rebuildHistory(msgs, calls)
	t.summary = summary
	t.history = history
	t.tainted = t.tainted || tainted
	return nil
}

func toolMessage(c domain.ToolCall) llm.Message {
	text := c.Result
	if c.Status == domain.ToolPending {
		text = "the call was interrupted before it finished"
	} else if c.Tool == "run_command" {
		text = ctxdomain.WrapUntrustedOutput("run_command", text)
	}
	return llm.Message{
		Role: llm.RoleTool, ToolCallID: c.ID, ToolName: c.Tool, Text: text,
		ToolError: c.Status != domain.ToolOK,
	}
}

// step makes one model call: compacts the context if it must, streams the answer — each
// chunk persisted, then published — and returns the tool calls the model asked for.
const (
	maxStepsWrapUpPrompt = "\n\n[Turn Step Limit]\nThis is the final step of this turn. Do NOT call any tools. Deliver a concise, clear summary to the user covering what was completed, key results, and anything still remaining (if any)."
	budgetWrapUpPrompt   = "\n\n[Turn Budget Limit]\nThis thread is approaching its token budget limit. Do NOT call any tools. Deliver a complete, clear final answer to the user covering everything discovered, completed, and any remaining next steps."

	minWrapUpBudgetTokens int64 = 50_000
	budgetWrapUpPct       int64 = 85
)

func (t *turnRun) step(ctx context.Context, wrapUpPrompt string) ([]domain.ToolCall, error) {
	cfg := t.r.cfg
	system := t.system
	tools := t.tools
	isWrapUp := wrapUpPrompt != ""
	msgs := t.history
	if isWrapUp {
		system += wrapUpPrompt
		tools = nil
		msgs = append(append([]llm.Message(nil), t.history...), llm.Message{
			Role: llm.RoleUser,
			Text: strings.TrimSpace(wrapUpPrompt),
		})
	}
	req, err := t.compact(ctx, llm.Request{System: system, Messages: msgs, Tools: tools, Vision: t.vision}, isWrapUp)
	if err != nil {
		return nil, err
	}
	// Compaction is a priced call of its own, so the cap is checked again before the main one.
	if t.overCostCap() {
		return nil, errBudget
	}
	if t.profile != nil && t.profile.ReasoningEffort != "" && req.Reasoning == "" {
		req.Reasoning = t.profile.ReasoningEffort
	}

	allCandidates := t.r.modelCandidates(t.thread, t.profile)
	candidates, localOnly := t.r.filterLocalCandidates(ctx, allCandidates, t.profile)
	if localOnly && len(candidates) == 0 {
		return nil, fmt.Errorf("%w: agent profile %q requires local_only provider (Art. 4)", domain.ErrProviderUnavailable, t.profile.Name)
	}

	var answer strings.Builder
	var messageID string
	var asked []llm.ToolCall
	ensureMessage := func(text string) error {
		if messageID != "" {
			return nil
		}
		messageID = cfg.NewID(prefixMessage)
		err := cfg.Store.AppendMessage(ctx, domain.Message{
			ID: messageID, ThreadID: t.thread.ID, TurnID: t.turnID, Role: domain.RoleAssistant,
			Content: text, CreatedAt: t.r.now(),
		})
		if err != nil {
			return storageErr(err)
		}
		return nil
	}

	var lastErr error
	var succeeded bool
	stepEstimated := ctxdomain.EstimateRequest(req)
	for idx, cand := range candidates {
		if len(candidates) > 1 && idx < len(candidates)-1 && !cfg.Models.Available(ctx, cand.Class, cand.Model) {
			lastErr = fmt.Errorf("%w: model %q unavailable", domain.ErrProviderUnavailable, cand.Model)
			continue
		}
		stream, sErr := t.stream(ctx, ports.ModelCall{
			ThreadID: t.thread.ID, TurnID: t.turnID, StepIndex: t.stepIdx, Class: cand.Class, Model: cand.Model, Request: req,
		})
		if sErr != nil {
			if ctx.Err() != nil {
				return nil, sErr
			}
			lastErr = sErr
			continue
		}
		var streamErr error
		var stepInTokens int64
		for ev, err := range stream {
			if err != nil {
				streamErr = err
				break
			}
			switch ev.Kind {
			case llm.EventTextDelta:
				if messageID == "" {
					if err := ensureMessage(ev.Text); err != nil {
						return nil, err
					}
				} else if err := cfg.Store.AppendContent(ctx, messageID, ev.Text); err != nil {
					return nil, storageErr(err)
				}
				answer.WriteString(ev.Text)
				t.r.publish(ports.ThreadDelta{ThreadID: t.thread.ID, TurnID: t.turnID, Kind: "text", Text: ev.Text})
			case llm.EventReasoningDelta:
				// Reasoning is shown, not kept: it is not part of the history a model reads back.
				t.r.publish(ports.ThreadDelta{ThreadID: t.thread.ID, TurnID: t.turnID, Kind: "reasoning", Text: ev.Text})
			case llm.EventToolCall:
				asked = append(asked, ev.ToolCall)
			case llm.EventUsage:
				stepInTokens += ev.Usage.InputTokens
				t.usage.InTokens += ev.Usage.InputTokens
				t.usage.OutTokens += ev.Usage.OutputTokens
				t.usage.CacheReadTokens += ev.Usage.CacheReadTokens
				t.usage.ReasoningTokens += ev.Usage.ReasoningTokens
				t.usage.CostMicroUSD += ev.Usage.CostMicroUSD
				if ev.Usage.Model != "" {
					t.model = ev.Usage.Model
				}
			case llm.EventDone:
			}
		}
		if streamErr == nil {
			if t.model == "" && cand.Model != "" {
				t.model = cand.Model
			}
			t.lastEstimatedTokens = stepEstimated
			t.lastActualInTokens = stepInTokens
			if t.usage.InTokens > 0 || t.usage.OutTokens > 0 {
				t.r.setLiveUsage(t.thread.ID, t.usage)
				live := t.thread
				sub := t.r.subagentUsage(t.thread.ID)
				live.State = domain.StateRunning
				live.TokensUsed = t.thread.TokensUsed + t.usage.InTokens + t.usage.OutTokens + sub.InTokens + sub.OutTokens
				live.CostMicroUSD = t.thread.CostMicroUSD + t.usage.CostMicroUSD + sub.CostMicroUSD
				live.UpdatedAt = t.r.now()
				t.r.publish(ports.ThreadUpdated{Thread: live})
			}
			succeeded = true
			break
		}
		// Only fail over to a fallback provider if nothing was emitted yet for this step.
		if ctx.Err() != nil || messageID != "" || len(asked) > 0 || errors.Is(streamErr, errStorage) {
			return nil, streamErr
		}
		lastErr = streamErr
	}
	if !succeeded {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, fmt.Errorf("%w: no model candidate succeeded", domain.ErrProviderUnavailable)
	}
	if len(asked) > 0 {
		if err := ensureMessage(""); err != nil {
			return nil, err
		}
	}

	t.lastAnswer = answer.String()
	am := llm.Message{Role: llm.RoleAssistant, Text: t.lastAnswer}
	calls := make([]domain.ToolCall, 0, len(asked))
	t.notJSON = map[string]bool{}
	for _, a := range asked {
		c := domain.ToolCall{
			ID: cfg.NewID(prefixToolCall), ThreadID: t.thread.ID, MessageID: messageID, Tool: a.Name,
			Args: json.RawMessage(a.Input), Status: domain.ToolPending, StartedAt: t.r.now(),
		}
		if len(bytes.TrimSpace(c.Args)) == 0 {
			// No arguments at all is the empty object, as the registry reads it.
			c.Args = json.RawMessage("{}")
		} else if !json.Valid(c.Args) {
			// The row holds JSON; the call is invalid and never reaches its tool as `{}`,
			// which a tool with no required field would accept.
			c.Args = json.RawMessage("{}")
			t.notJSON[c.ID] = true
		}
		calls = append(calls, c)
		am.ToolCalls = append(am.ToolCalls, llm.ToolCall{
			ID: c.ID, Name: a.Name, Input: a.Input, ThoughtSignature: a.ThoughtSignature,
		})
	}
	if messageID != "" {
		t.history = append(t.history, am)
	}
	return calls, nil
}

// Smart compaction defaults (delta `2026-12-proactive-context-compaction`).
const (
	defaultMinSoftCompactionWindow int64 = 24_000
	defaultMaxSoftCompactionWindow int64 = 64_000
	minDynamicCompactionWindow     int64 = 12_000
	defaultProactivePruneTokens    int64 = 32_000
	minStepsBetweenSoftCompactions       = 4
)

// effectiveCompactionWindow bounds automatic compaction by both the model's native window and
// either an explicit `[agents] compact_threshold_tokens` or a budget-aware soft cap
// `clamp(budget/6, 24000, 64000)`. Models with huge windows (e.g. 1M) or unknown windows (0)
// compact proactively instead of exhausting the thread's token budget.
func effectiveCompactionWindow(modelWindow, compactThreshold, threadBudget int64) int64 {
	soft := compactThreshold
	if soft <= 0 {
		if threadBudget > 0 {
			soft = min(defaultMaxSoftCompactionWindow, max(defaultMinSoftCompactionWindow, threadBudget/6))
		} else {
			soft = defaultMaxSoftCompactionWindow
		}
	}
	if modelWindow > 0 && modelWindow < soft {
		return modelWindow
	}
	return soft
}

// dynamicCompactionWindow adapts baseWindow mid-turn based on:
//  1. Remaining thread budget pressure (when compactThreshold == 0), tightening down toward
//     `max(12000, remaining/5)` so multi-step tool loops compact dynamically instead of
//     re-sending a 35k-token history until cumulative spend hits BudgetTokens; and
//  2. Provider-reported input token calibration, subtracting any excess when the real model
//     reports more input tokens than our heuristic bytes/3 estimator.
func dynamicCompactionWindow(baseWindow, compactThreshold, threadBudget, spentTokens, lastEstimated, lastActualIn int64) int64 {
	win := baseWindow
	if win <= 0 {
		return win
	}
	if compactThreshold <= 0 && threadBudget > 0 && win > minDynamicCompactionWindow {
		if remaining := threadBudget - spentTokens; remaining > 0 {
			tight := max(minDynamicCompactionWindow, remaining/5)
			if tight < win {
				win = tight
			}
		}
	}
	if lastActualIn > lastEstimated && lastEstimated > 0 {
		gap := lastActualIn - lastEstimated
		floor := minDynamicCompactionWindow
		if baseWindow < floor {
			floor = max(baseWindow/2, 1)
		}
		calibrated := max(floor, win-gap)
		if calibrated < win {
			win = calibrated
		}
	}
	return win
}

// minViableSoftWindow computes the smallest soft compaction window that still leaves enough
// budget for the fixed prompt overhead (system + tools), the pinned latest user message, the
// compaction summary share (20%), and the response reserve (25%, capped at 8192). Without this
// floor, tightening a soft window to 12k on tool-heavy sessions leaves negative keepBudget and
// skips compaction instead of summarizing.
func minViableSoftWindow(req llm.Request) int64 {
	fixed := ctxdomain.EstimateRequest(llm.Request{System: req.System, Tools: req.Tools, ResponseSchema: req.ResponseSchema})
	var pin int64
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == llm.RoleUser {
			pin = ctxdomain.EstimateMessage(req.Messages[i])
			break
		}
	}
	// Need Available() * 4/5 >= fixed + pin + 10k headroom so after a compaction (~fixed+2k)
	// the agent gets ~8k-10k tokens of working history before soft compaction can fire again
	// (preventing back-to-back compaction thrashing).
	minAvail := ((fixed + pin + 10_000) * 5) / 4
	// Account for NewBudget reserve (25% of window up to 8192).
	reserve := min(minAvail/3, int64(8192))
	return minAvail + reserve
}

// compact fits the request to the thread's budget (REQ-CTX-004). A compaction's summary is
// persisted as a system_note before context.compacted is published (DD-007).
func (t *turnRun) compact(ctx context.Context, req llm.Request, skipProactive70 bool) (llm.Request, error) {
	cfg := t.r.cfg
	compactThreshold := t.r.compactThreshold()
	modelWin := cfg.Models.Window(ctx, t.thread.ModelClass, t.thread.Model)
	baseWin := effectiveCompactionWindow(modelWin, compactThreshold, t.thread.BudgetTokens)
	sub := t.r.subagentUsage(t.thread.ID)
	spent := t.thread.TokensUsed + t.usage.InTokens + t.usage.OutTokens + sub.InTokens + sub.OutTokens
	cacheSafe := t.r.cfg.Harness != nil || t.r.cfg.HarnessProfile.Name != ""

	// Proactive 70% budget checkpoint: once cumulative thread spend crosses 70% of BudgetTokens
	// during a multi-step turn, pause right before the next model call to summarize post-checkpoint
	// history into a persisted RoleSystemNote so the remaining 30% budget runs on a tiny context.
	// Skip when a summary already exists and post-checkpoint history is still small (<8k tokens)
	// so follow-up turns never thrash tiny histories into amnesia.
	shouldCompact70 := !skipProactive70 && (t.summary == "" || ctxdomain.EstimateRequest(llm.Request{Messages: req.Messages}) >= minPostSummaryRecompactTokens)
	if compactThreshold <= 0 && t.thread.BudgetTokens > 0 && !t.compactedAt70 && shouldCompact70 &&
		spent*100 >= t.thread.BudgetTokens*proactiveBudgetCompactPct && len(t.history) >= minMessagesToCompact {
		t.compactedAt70 = true
		if out, ok := t.forceMidTurnCheckpoint(ctx, req, modelWin, cacheSafe); ok {
			return out, nil
		}
	}

	// Cooldown: after a soft LLM compaction, avoid thrashing back-to-back for the next few steps
	// while the request still comfortably fits the model's native window (zero-cost micro-pruning
	// of stale large tool outputs still runs).
	if compactThreshold <= 0 && t.lastCompactStep > 0 && t.stepIdx-t.lastCompactStep < minStepsBetweenSoftCompactions &&
		(modelWin <= 0 || ctxdomain.EstimateRequest(req) <= ctxdomain.NewBudget(modelWin, req.MaxOutputTokens).Available()) {
		if ctxdomain.EstimateRequest(req) > defaultProactivePruneTokens {
			if prunedMsgs, prunedCount := ctxdomain.MicroPruneToolOutputs(req.Messages, 8192, 6); prunedCount > 0 {
				req.Messages = prunedMsgs
				t.history = prunedMsgs
			}
		}
		if cacheSafe {
			out, _, _ := ctxdomain.CompactCacheSafe(ctx, req, t.summary, ctxdomain.Budget{}, nil)
			return out, nil
		}
		out, _, _ := ctxdomain.Compact(ctx, req, t.summary, ctxdomain.Budget{}, nil)
		return out, nil
	}

	win := dynamicCompactionWindow(baseWin, compactThreshold, t.thread.BudgetTokens, spent, t.lastEstimatedTokens, t.lastActualInTokens)
	if compactThreshold <= 0 {
		if floor := minViableSoftWindow(req); floor > win && (modelWin <= 0 || floor < modelWin) {
			win = floor
		}
	}
	budget := ctxdomain.NewBudget(win, req.MaxOutputTokens)
	if avail := budget.Available(); avail > 0 {
		thresh := (avail * 3) / 4
		if avail >= defaultProactivePruneTokens && thresh < defaultProactivePruneTokens {
			thresh = defaultProactivePruneTokens
		}
		budget.ProactivePruneThreshold = thresh
	}
	if fast := cfg.Models.Window(ctx, summaryClass, ""); fast > 0 {
		budget.SummaryInputTokens = ctxdomain.NewBudget(fast, summaryMaxTokens).Available() - ctxdomain.EstimateText(summaryPrompt)
	} else if win > 0 {
		budget.SummaryInputTokens = ctxdomain.NewBudget(win, summaryMaxTokens).Available() - ctxdomain.EstimateText(summaryPrompt)
	}
	compactCtx, endCompact := t.startSpan(ctx, "compact", "context.compact", t.stepIdx, nil)
	if cfg.Hooks != nil {
		_, _ = cfg.Hooks.Dispatch(compactCtx, hooksdomain.EventPreCompact, t.writeRoot, t.thread.AgentProfile, hooksdomain.Payload{
			ThreadID:     t.thread.ID,
			AgentProfile: t.thread.AgentProfile,
			Model:        t.model,
			Cwd:          t.cwd,
		})
	}
	var out llm.Request
	var compacted *ctxdomain.Compacted
	var err error
	if cacheSafe {
		out, compacted, err = ctxdomain.CompactCacheSafe(compactCtx, req, t.summary, budget, t.summarize)
	} else {
		out, compacted, err = ctxdomain.Compact(compactCtx, req, t.summary, budget, t.summarize)
	}
	if err != nil {
		endCompact(spanStatusError, map[string]any{spanStatusError: err.Error()})
		// When a dynamic soft-threshold compaction fails (e.g. tightened window or transient
		// summarizer error) while the request still comfortably fits the model's native window,
		// degrade gracefully instead of aborting the turn with context_overflow.
		if ctx.Err() == nil && errors.Is(err, ctxdomain.ErrContextOverflow) && cfg.CompactThresholdTokens <= 0 &&
			(modelWin <= 0 || (win < modelWin && ctxdomain.EstimateRequest(req) <= ctxdomain.NewBudget(modelWin, req.MaxOutputTokens).Available())) {
			cfg.Logger.WarnContext(ctx, "soft compaction skipped; request still fits model window",
				slog.String("thread", t.thread.ID), slog.Int64("soft_window", win), slog.Int64("model_window", modelWin), slog.Any("error", err))
			if cacheSafe {
				fallback, _, _ := ctxdomain.CompactCacheSafe(compactCtx, req, t.summary, ctxdomain.Budget{}, nil)
				return fallback, nil
			}
			fallback, _, _ := ctxdomain.Compact(compactCtx, req, t.summary, ctxdomain.Budget{}, nil)
			return fallback, nil
		}
		return out, err
	}
	if compacted == nil {
		return out, nil
	}
	t.lastEstimatedTokens = 0
	t.lastActualInTokens = 0
	endCompact("ok", map[string]any{"before_tokens": compacted.BeforeTokens, "after_tokens": compacted.AfterTokens})
	if compacted.Summary != "" {
		compacted.Summary = ensureSummaryPreservesGoal(compacted.Summary, t.summary, req.Messages)
	}
	if compacted.Summary != "" && compacted.Summary != t.summary {
		note := domain.Message{
			ID: cfg.NewID(prefixMessage), ThreadID: t.thread.ID, TurnID: t.turnID, Role: domain.RoleSystemNote,
			Content: compacted.Summary, CreatedAt: t.r.now(),
		}
		if err := cfg.Store.AppendMessage(ctx, note); err != nil {
			return llm.Request{}, storageErr(err)
		}
		t.summary = compacted.Summary
		t.lastCompactStep = t.stepIdx
		t.r.publish(ports.ContextCompacted{ThreadID: t.thread.ID, BeforeTokens: compacted.BeforeTokens, AfterTokens: compacted.AfterTokens})
	}
	if cacheSafe {
		t.history = ctxdomain.StripSummaryCheckpoint(out.Messages)
	} else {
		t.history = out.Messages
	}
	return out, nil
}

// The summarizing call (delta `2026-09-context-budget`, decision 6).
// summaryMaxTokens gives thinking/reasoning models (e.g. Gemini 2.5/3.5 Flash) enough output
// headroom for internal reasoning plus the concise prose summary instead of hitting MAX_TOKENS
// with zero text output.
const (
	summaryClass                  = "fast"
	summaryMaxTokens              = 8192
	fastSummaryTimeout            = 25 * time.Second
	localSummaryTimeout           = 90 * time.Second
	proactiveBudgetCompactPct     = int64(70)
	minPostSummaryRecompactTokens = int64(8_000)
	summaryPrompt                 = "Produce a concise, structured continuation state for the assistant resuming this task in progress. " +
		"Write plain text with no preamble using these exact sections:\n" +
		"USER GOAL: the user's original request, task, and constraints (preserve accurately — NEVER drop the user's task).\n" +
		"COMPLETED: steps, commands, and discoveries already finished (explicitly note what MUST NOT be re-run).\n" +
		"KEY DATA: exact file paths, folder structure, counts, and facts required to finish.\n" +
		"NEXT ACTION: the single immediate next action to execute right now (do NOT restart from step 1)."
)

// ensureSummaryPreservesGoal guarantees that a compaction summary never loses the user's
// original objective even if a small/weak summarizer model emits a terse stub.
func ensureSummaryPreservesGoal(summary, prevSummary string, msgs []llm.Message) string {
	trimmed := strings.TrimSpace(summary)
	if trimmed == "" {
		return ""
	}
	if strings.Contains(strings.ToUpper(trimmed), "USER GOAL:") {
		return trimmed
	}
	goal := extractPrevSummaryGoal(prevSummary)
	if goal == "" || strings.HasPrefix(goal, "/") {
		if fresh := latestHumanGoal(msgs); fresh != "" {
			goal = truncateGoalRunes(fresh, 140)
		}
	}
	if goal == "" {
		return trimmed
	}
	return "USER GOAL: " + goal + "\n" + trimmed
}

// latestHumanGoal returns the most recent substantive human prompt in msgs, skipping
// synthetic auto-continue prompts and accidental single-token `/slash` typos.
func latestHumanGoal(msgs []llm.Message) string {
	var fallback string
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Role != llm.RoleUser {
			continue
		}
		flat := strings.Join(strings.Fields(m.Text), " ")
		if flat == "" || strings.HasPrefix(flat, autoContinuePromptPrefix) {
			continue
		}
		if fallback == "" {
			fallback = flat
		}
		if strings.HasPrefix(flat, "/") {
			continue
		}
		if len([]rune(flat)) >= 24 {
			return flat
		}
	}
	return fallback
}

func extractPrevSummaryGoal(prev string) string {
	for _, line := range strings.Split(prev, "\n") {
		l := strings.TrimSpace(line)
		if len(l) >= len("USER GOAL:") && strings.EqualFold(l[:len("USER GOAL:")], "USER GOAL:") {
			if rest := strings.TrimSpace(l[len("USER GOAL:"):]); rest != "" {
				return rest
			}
		}
	}
	return ""
}

func truncateGoalRunes(s string, maxRunes int) string {
	r := []rune(s)
	if len(r) <= maxRunes {
		return s
	}
	return string(r[:maxRunes-1]) + "…"
}

// forceMidTurnCheckpoint pauses before the next model call at 70% budget spend to summarize
// post-checkpoint history into a persisted RoleSystemNote and emit `context.compacted`.
func (t *turnRun) forceMidTurnCheckpoint(ctx context.Context, req llm.Request, modelWin int64, cacheSafe bool) (llm.Request, bool) {
	cfg := t.r.cfg
	beforeTokens := ctxdomain.EstimateRequest(llm.Request{Messages: req.Messages})
	if t.summary != "" {
		beforeTokens += ctxdomain.EstimateText(ctxdomain.SummaryHeader() + t.summary)
	}
	pruned, _ := ctxdomain.MicroPruneToolOutputs(req.Messages, 2048, 8)
	win := cfg.Models.Window(ctx, summaryClass, "")
	if win <= 0 {
		win = modelWin
	}
	if win <= 0 {
		win = defaultMaxSoftCompactionWindow
	}
	inputLimit := ctxdomain.NewBudget(win, summaryMaxTokens).Available() - ctxdomain.EstimateText(summaryPrompt)
	if inputLimit < 1024 {
		inputLimit = 1024
	}
	transcript := ctxdomain.SummaryInput(pruned, t.summary, inputLimit)

	compactCtx, endCompact := t.startSpan(ctx, "compact", "context.compact.70pct", t.stepIdx, nil)
	summary, err := t.summarize(compactCtx, transcript)
	if err != nil || strings.TrimSpace(summary) == "" {
		if err != nil {
			endCompact(spanStatusError, map[string]any{spanStatusError: err.Error()})
			cfg.Logger.WarnContext(ctx, "70% checkpoint compaction skipped", slog.String("thread", t.thread.ID), slog.Any("error", err))
		} else {
			endCompact(spanStatusError, map[string]any{spanStatusError: "empty summary"})
		}
		return llm.Request{}, false
	}

	summary = ensureSummaryPreservesGoal(summary, t.summary, pruned)
	note := domain.Message{
		ID: cfg.NewID(prefixMessage), ThreadID: t.thread.ID, TurnID: t.turnID, Role: domain.RoleSystemNote,
		Content: summary, CreatedAt: t.r.now(),
	}
	if err := cfg.Store.AppendMessage(ctx, note); err != nil {
		endCompact(spanStatusError, map[string]any{spanStatusError: err.Error()})
		return llm.Request{}, false
	}
	// Keep the latest user prompt AND the most recent assistant/tool exchange (if any) so the
	// model resumes mid-turn without amnesia and does NOT restart completed discovery steps.
	kept := keepRecentTurnSlice(pruned)
	out := req
	out.Messages = kept
	if cacheSafe {
		out, _, _ = ctxdomain.CompactCacheSafe(compactCtx, out, summary, ctxdomain.Budget{}, nil)
		t.history = ctxdomain.StripSummaryCheckpoint(out.Messages)
	} else {
		out, _, _ = ctxdomain.Compact(compactCtx, out, summary, ctxdomain.Budget{}, nil)
		t.history = out.Messages
	}
	afterTokens := ctxdomain.EstimateRequest(llm.Request{Messages: out.Messages})
	if !cacheSafe {
		afterTokens += ctxdomain.EstimateText(ctxdomain.SummaryHeader() + summary)
	}
	t.summary = summary
	t.lastCompactStep = t.stepIdx
	t.lastEstimatedTokens = 0
	t.lastActualInTokens = 0
	endCompact("ok", map[string]any{"before_tokens": beforeTokens, "after_tokens": afterTokens})
	t.r.publish(ports.ContextCompacted{ThreadID: t.thread.ID, BeforeTokens: beforeTokens, AfterTokens: afterTokens})
	return out, true
}

// keepRecentTurnSlice preserves the latest user message plus the most recent assistant message
// and its tool results (if present after that user message) so mid-turn compaction keeps active
// momentum instead of dropping back to step 1.
func keepRecentTurnSlice(msgs []llm.Message) []llm.Message {
	var userMsg llm.Message
	lastUser := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == llm.RoleUser {
			lastUser = i
			userMsg = msgs[i]
			break
		}
	}
	if lastUser < 0 {
		return nil
	}
	kept := []llm.Message{userMsg}
	for i := len(msgs) - 1; i > lastUser; i-- {
		if msgs[i].Role == llm.RoleAssistant {
			kept = append(kept, msgs[i:]...)
			break
		}
	}
	return kept
}

// summarize is ctxdomain.Summarize over the `fast` class, falling back to the thread's own
// model if `fast` is unavailable or fails; what it consumes counts to the turn.
func (t *turnRun) summarize(ctx context.Context, transcript string) (string, error) {
	text, usage, err := t.r.summarizeTranscript(ctx, t.thread, t.turnID, summaryPrompt, transcript, t.stream)
	t.usage.InTokens += usage.InTokens
	t.usage.OutTokens += usage.OutTokens
	t.usage.CacheReadTokens += usage.CacheReadTokens
	t.usage.ReasoningTokens += usage.ReasoningTokens
	t.usage.CostMicroUSD += usage.CostMicroUSD
	return text, err
}

// summarizeTranscript asks the `fast` class to summarize transcript, falling back to the
// thread's own (ModelClass, Model) when `fast` has no available candidate or fails (delta
// `2026-12-proactive-context-compaction`).
func (r *Runtime) summarizeTranscript(
	ctx context.Context,
	thread domain.Thread,
	turnID, sysPrompt, transcript string,
	streamFn func(context.Context, ports.ModelCall) (iter.Seq2[llm.Event, error], error),
) (string, domain.Usage, error) {
	if streamFn == nil {
		streamFn = r.cfg.Models.Stream
	}
	baseReq := llm.Request{
		System:          sysPrompt,
		MaxOutputTokens: summaryMaxTokens,
		Messages:        []llm.Message{{Role: llm.RoleUser, Text: transcript}},
	}
	tryCall := func(callCtx context.Context, class, model string) (string, domain.Usage, error) {
		req := baseReq
		if r.cfg.Models.Local(callCtx, class, model) {
			// Local Ollama reasoning models (e.g. qwen3.5/qwen4) otherwise burn 15-20s
			// emitting thinking tokens before writing a compaction summary.
			req.Reasoning = "off"
		}
		stream, err := streamFn(callCtx, ports.ModelCall{
			ThreadID: thread.ID, TurnID: turnID, Class: class, Model: model, Request: req,
		})
		if err != nil {
			return "", domain.Usage{}, err
		}
		var out strings.Builder
		var usage domain.Usage
		for ev, err := range stream {
			if err != nil {
				return "", usage, err
			}
			switch ev.Kind {
			case llm.EventTextDelta:
				out.WriteString(ev.Text)
			case llm.EventUsage:
				usage.InTokens += ev.Usage.InputTokens
				usage.OutTokens += ev.Usage.OutputTokens
				usage.CacheReadTokens += ev.Usage.CacheReadTokens
				usage.ReasoningTokens += ev.Usage.ReasoningTokens
				usage.CostMicroUSD += ev.Usage.CostMicroUSD
			case llm.EventReasoningDelta, llm.EventToolCall, llm.EventDone:
			}
		}
		return strings.TrimSpace(out.String()), usage, nil
	}

	hasFallback := (thread.Model != "" || (thread.ModelClass != "" && thread.ModelClass != summaryClass)) &&
		r.cfg.Models.Available(ctx, thread.ModelClass, thread.Model)

	var totalUsage domain.Usage
	var firstErr error
	if r.cfg.Models.Available(ctx, summaryClass, "") {
		fastCtx := ctx
		var cancelFast context.CancelFunc
		if hasFallback {
			timeout := fastSummaryTimeout
			if r.cfg.Models.Local(ctx, summaryClass, "") {
				timeout = localSummaryTimeout
			}
			fastCtx, cancelFast = context.WithTimeout(ctx, timeout)
		}
		text, usage, err := tryCall(fastCtx, summaryClass, "")
		if cancelFast != nil {
			cancelFast()
		}
		totalUsage = usage
		if err == nil && text != "" {
			return text, totalUsage, nil
		}
		if ctx.Err() != nil {
			return "", totalUsage, err
		}
		if err != nil {
			firstErr = err
		} else {
			firstErr = errors.New("compaction model returned an empty summary")
		}
	}
	// Fall back to the thread's own model / class when `fast` is unavailable, timed out, failed, or empty.
	if hasFallback {
		text, usage, err := tryCall(ctx, thread.ModelClass, thread.Model)
		totalUsage.InTokens += usage.InTokens
		totalUsage.OutTokens += usage.OutTokens
		totalUsage.CacheReadTokens += usage.CacheReadTokens
		totalUsage.ReasoningTokens += usage.ReasoningTokens
		totalUsage.CostMicroUSD += usage.CostMicroUSD
		if err == nil && text != "" {
			return text, totalUsage, nil
		}
		if err != nil {
			return "", totalUsage, err
		}
		return "", totalUsage, errors.New("compaction model returned an empty summary")
	}
	if firstErr != nil {
		return "", totalUsage, firstErr
	}
	return "", totalUsage, fmt.Errorf("%w: no model available for compaction", llm.ErrNoCandidate)
}

// stream makes a model call of the turn, the main one or a compaction's, and keeps the
// router's queue events from its reader. While the call waits behind others for its provider
// the turn's stall clock is held, and it starts again when the call is sent (REQ-ORC-005,
// REQ-AUT-008): a wait the user configured is not a silent model, but a provider slow to
// answer once sent is.
func (t *turnRun) stream(ctx context.Context, call ports.ModelCall) (iter.Seq2[llm.Event, error], error) {
	inner, err := t.r.cfg.Models.Stream(ctx, call)
	if err != nil {
		return nil, err
	}
	return func(yield func(llm.Event, error) bool) {
		waiting := false
		setWaiting := func(w bool) {
			if w != waiting {
				waiting = w
				t.r.waitForProvider(t.thread.ID, t.turnID, w)
			}
		}
		defer setWaiting(false)
		for ev, err := range inner {
			if err == nil && (ev.Kind == llm.EventQueued || ev.Kind == llm.EventSent) {
				setWaiting(ev.Kind == llm.EventQueued)
				continue
			}
			setWaiting(false)
			if !yield(ev, err) {
				return
			}
		}
	}, nil
}

// runToolBatch executes calls preserving deterministic message/result order while fanning
// out contiguous ReadOnly + VerdictAllow calls concurrently up to ReadOnlyParallelLimit
// (REQ-HRN-003). WriteFS, Exec, Network, Ask, Deny, and invalid calls remain strictly sequential.
func (t *turnRun) runToolBatch(ctx context.Context, calls []domain.ToolCall) error {
	if len(calls) <= 1 {
		for _, c := range calls {
			if err := t.runTool(ctx, c); err != nil {
				return err
			}
		}
		return nil
	}
	limit := t.r.cfg.HarnessProfile.ReadOnlyParallelLimit
	if limit <= 0 {
		limit = 4
	}
	if limit == 1 {
		for _, c := range calls {
			if err := t.runTool(ctx, c); err != nil {
				return err
			}
		}
		return nil
	}

	env := toolsdomain.Env{
		ThreadID: t.thread.ID, Cwd: t.cwd, WriteRoot: t.writeRoot, WriteRoots: t.writeRoots,
		FullAuto: t.mode == secdomain.ModeFullAuto, Tainted: t.tainted,
		ExecutionTarget: t.thread.EffectiveExecutionTarget(),
	}
	cfg := t.r.cfg
	policy := cfg.Policy()

	type readyReadOnly struct {
		call   domain.ToolCall
		input  toolsdomain.Call
		action secdomain.Action
		grant  toolsdomain.Grant
	}
	isParallelReadOnly := func(c domain.ToolCall) (readyReadOnly, bool) {
		if t.notJSON[c.ID] || !profileAllowsTool(t.profile, c.Tool) {
			return readyReadOnly{}, false
		}
		in := toolsdomain.Call{Tool: c.Tool, Input: c.Args}
		act, err := cfg.Tools.Action(env, in)
		if err != nil || act.Risk != secdomain.RiskReadOnly {
			return readyReadOnly{}, false
		}
		dec := policy.Decide(act, t.mode, t.rules, t.tainted)
		if dec.Verdict != secdomain.VerdictAllow {
			return readyReadOnly{}, false
		}
		return readyReadOnly{
			call:   c,
			input:  in,
			action: act,
			grant:  toolsdomain.Grant{Action: act, Decision: dec},
		}, true
	}

	for i := 0; i < len(calls); {
		first, ok := isParallelReadOnly(calls[i])
		if !ok {
			if err := t.runTool(ctx, calls[i]); err != nil {
				return err
			}
			i++
			continue
		}
		batch := []readyReadOnly{first}
		j := i + 1
		for j < len(calls) {
			next, okNext := isParallelReadOnly(calls[j])
			if !okNext {
				break
			}
			batch = append(batch, next)
			j++
		}
		if len(batch) == 1 {
			if err := t.runTool(ctx, calls[i]); err != nil {
				return err
			}
			i++
			continue
		}

		// Persist pending rows and start spans in deterministic order before launching goroutines.
		type outcome struct {
			res     toolsdomain.Result
			err     error
			endSpan func(ports.ToolTrace)
		}
		outcomes := make([]outcome, len(batch))
		for k := range batch {
			b := &batch[k]
			b.call.Risk = string(b.action.Risk)
			b.call.Decision = domain.DecisionAllow
			if err := cfg.Store.SaveToolCall(ctx, b.call); err != nil {
				return storageErr(err)
			}
			t.r.publish(ports.ThreadToolCall{Call: b.call})
		}

		batchLimit := limit
		for _, b := range batch {
			if b.call.Tool == "delegate_subagent" && t.r.cfg.MaxConcurrentTurns > 0 && t.r.cfg.MaxConcurrentTurns < batchLimit {
				batchLimit = t.r.cfg.MaxConcurrentTurns
			}
		}
		sem := make(chan struct{}, batchLimit)
		var wg sync.WaitGroup
		for k := range batch {
			b := batch[k]
			name := b.call.Tool
			if !t.known[name] {
				name = unknown
			}
			callCtx, endSpan := cfg.Tracer.Tool(ctx, b.call.ID, name)
			outcomes[k].endSpan = endSpan
			wg.Add(1)
			go func() {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				res, err := cfg.Tools.Invoke(callCtx, env, b.input, b.grant)
				outcomes[k].res = res
				outcomes[k].err = err
			}()
		}
		wg.Wait()

		// Commit results, taint, spans, and history strictly in original call order.
		for k, b := range batch {
			out := outcomes[k]
			if out.err != nil {
				if ctx.Err() != nil {
					_ = t.finishTool(context.WithoutCancel(ctx), b.call, domain.ToolError, "cancelled", "", false)
					out.endSpan(ports.ToolTrace{Status: domain.ToolError, Risk: b.call.Risk})
					return ctx.Err()
				}
				if err := t.finishTool(ctx, b.call, domain.ToolError, "error: "+out.err.Error(), "", toolsdomain.IsTainted(out.err)); err != nil {
					out.endSpan(ports.ToolTrace{Status: domain.ToolError, Risk: b.call.Risk})
					return err
				}
				out.endSpan(ports.ToolTrace{Status: domain.ToolError, Risk: b.call.Risk})
				continue
			}
			b.call.BlockID = out.res.BlockID
			if err := t.finishTool(ctx, b.call, domain.ToolOK, out.res.Text, out.res.Summary, out.res.Tainted); err != nil {
				out.endSpan(ports.ToolTrace{Status: domain.ToolError, Risk: b.call.Risk})
				return err
			}
			t.recordToolImages(b.call.Tool, out.res.Images)
			out.endSpan(ports.ToolTrace{Status: domain.ToolOK, Risk: b.call.Risk})
		}
		i = j
	}
	return nil
}

// runTool takes one tool call through the policy and, when a decision allows it, the tool.
// Every status change is persisted, then published; the model reads the result.
func (t *turnRun) runTool(ctx context.Context, c domain.ToolCall) error {
	// A tool the registry does not have is named by the model, so its span is not: that
	// would put model text in a span name and an unbounded label (delta `2026-10-otel`).
	name := c.Tool
	if !t.known[name] {
		name = unknown
	}
	ctx, endSpan := t.r.cfg.Tracer.Tool(ctx, c.ID, name)
	t.ended = ports.ToolTrace{}
	err := t.callTool(ctx, c)
	if t.ended.Status == "" {
		// The call stopped before a status was recorded: a failed write or a cancel.
		t.ended.Status = domain.ToolError
	}
	endSpan(t.ended)
	return err
}

// callTool runs one tool call: classify, record, decide, ask if it must, invoke.
func (t *turnRun) callTool(ctx context.Context, c domain.ToolCall) error {
	cfg := t.r.cfg
	env := toolsdomain.Env{
		ThreadID: t.thread.ID, Cwd: t.cwd, WriteRoot: t.writeRoot, WriteRoots: t.writeRoots,
		FullAuto: t.mode == secdomain.ModeFullAuto, Tainted: t.tainted,
		ExecutionTarget: t.thread.EffectiveExecutionTarget(),
	}
	call := toolsdomain.Call{Tool: c.Tool, Input: c.Args}

	var action secdomain.Action
	var err error
	if t.notJSON[c.ID] {
		err = fmt.Errorf("%w: %s: the input is not JSON", toolsdomain.ErrInvalidInput, c.Tool)
	} else {
		action, err = cfg.Tools.Action(env, call)
	}
	if errors.Is(err, toolsdomain.ErrUnknownTool) || errors.Is(err, toolsdomain.ErrInvalidInput) {
		return t.invalidCall(ctx, c, action, err)
	}
	if err != nil {
		// Not the model's fault — an environment the daemon built wrong: no repair, no count.
		c.Risk = string(secdomain.RiskExec)
		return t.finishTool(ctx, c, domain.ToolError, "error: "+err.Error(), "", false)
	}
	c.Risk = string(action.Risk)
	if err := cfg.Store.SaveToolCall(ctx, c); err != nil {
		return storageErr(err)
	}
	t.r.publish(ports.ThreadToolCall{Call: c})

	if !profileAllowsTool(t.profile, c.Tool) {
		c.Decision = domain.DecisionDeny
		return t.finishTool(ctx, c, domain.ToolDeniedByPolicy, fmt.Sprintf("denied by agent profile %q tool policy", t.profile.Name), "", false)
	}

	_, endPolicy := t.startSpan(ctx, "policy", "security.decide", t.stepIdx, map[string]any{"tool": c.Tool, "risk": string(action.Risk)})
	decision := cfg.Policy().Decide(action, t.mode, t.rules, t.tainted)
	endPolicy("ok", map[string]any{"verdict": string(decision.Verdict), "reason": decision.Reason})

	// Run subordinate Harness BeforeTool middlewares (including PreToolUse declarative hooks).
	// PolicyDecision is immutable; hooks may tighten allow -> ask/deny or block, never widen (REQ-HOK-004, Art. 5).
	if cfg.Harness != nil && t.htc != nil && decision.Verdict != secdomain.VerdictDeny {
		preEv := &harnessdomain.ToolEvent{
			Turn:           t.htc,
			StepIndex:      t.stepIdx,
			CallID:         c.ID,
			Tool:           c.Tool,
			Risk:           c.Risk,
			ArgsJSON:       string(c.Args),
			PolicyDecision: string(decision.Verdict),
		}
		if bErr := cfg.Harness.BeforeTool(ctx, preEv); bErr == nil {
			if preEv.HookBlocked {
				c.Decision = domain.DecisionDeny
				reason := preEv.HookReason
				if reason == "" {
					reason = "blocked by PreToolUse hook"
				}
				return t.finishTool(ctx, c, domain.ToolDeniedByPolicy, "blocked by hook: "+reason, "", false)
			}
			if preEv.HookDecision == "ask" && decision.Verdict == secdomain.VerdictAllow {
				decision.Verdict = secdomain.VerdictAsk
				if preEv.HookReason != "" {
					decision.Reason = preEv.HookReason
				}
			}
			if preEv.UpdatedArgsJSON != "" && json.Valid([]byte(preEv.UpdatedArgsJSON)) {
				c.Args = json.RawMessage(preEv.UpdatedArgsJSON)
				call.Input = c.Args
			}
		}
	}

	grant := toolsdomain.Grant{Action: action, Decision: decision}
	c.Decision = verdictDecision(decision.Verdict)
	switch decision.Verdict {
	case secdomain.VerdictDeny:
		return t.finishTool(ctx, c, domain.ToolDeniedByPolicy, "denied by policy: "+decision.Reason, "", false)
	case secdomain.VerdictAsk:
		preview, _ := cfg.Tools.Preview(ctx, env, call)
		apprCtx, endAppr := t.startSpan(ctx, "approval", "approval.wait", t.stepIdx, map[string]any{"tool": c.Tool, "risk": string(action.Risk)})
		approved, accepted, err := t.awaitApproval(apprCtx, c, action, decision, preview)
		if err != nil {
			endAppr("cancelled", map[string]any{spanStatusError: err.Error()})
			return err
		}
		endAppr("ok", map[string]any{"approved": approved})
		if !approved {
			// REQ-AGT-005: the model reads the refusal and the turn goes on.
			return t.finishTool(ctx, c, domain.ToolDeniedByUser, "denied_by_user: the user did not allow this call", "", false)
		}
		grant.Approved, grant.Hunks = true, accepted
	case secdomain.VerdictAllow:
	}

	res, err := cfg.Tools.Invoke(ctx, env, call, grant)
	if err != nil {
		if ctx.Err() != nil {
			_ = t.finishTool(context.WithoutCancel(ctx), c, domain.ToolError, "cancelled", "", false)
			return ctx.Err()
		}
		// A failure whose text came from outside taints the turn as its result would have
		// (T-HRD-32): the model reads the error.
		return t.finishTool(ctx, c, domain.ToolError, "error: "+err.Error(), "", toolsdomain.IsTainted(err))
	}
	c.BlockID = res.BlockID
	if err := t.finishTool(ctx, c, domain.ToolOK, res.Text, res.Summary, res.Tainted); err != nil {
		return err
	}
	t.recordToolImages(c.Tool, res.Images)
	return nil
}

const maxStepToolImages = 4

func (t *turnRun) recordToolImages(toolName string, imgs []llm.ImagePart) {
	if len(imgs) == 0 {
		return
	}
	remaining := maxStepToolImages - len(t.pendingToolImages)
	if remaining <= 0 {
		return
	}
	if len(imgs) > remaining {
		imgs = imgs[:remaining]
	}
	t.pendingToolImages = append(t.pendingToolImages, imgs...)
	if toolName != "" && !slices.Contains(t.pendingToolImageSources, toolName) {
		t.pendingToolImageSources = append(t.pendingToolImageSources, toolName)
	}
}

func (t *turnRun) canUseVision(ctx context.Context) bool {
	if vc, ok := t.r.cfg.Models.(ports.VisionModels); ok {
		return vc.SupportsVision(ctx, t.thread.ModelClass, t.thread.Model)
	}
	return true
}

// flushPendingToolImages appends one synthetic RoleUser message carrying multimodal images
// returned by tools during this step (such as MCP ImageContent screenshots) AFTER all
// RoleTool messages have been appended, preserving strict provider tool-call ordering.
// When the thread's configured model/class lacks vision support, binary images are skipped
// so text-only pinned models still succeed using the `[image ...]` text placeholder.
func (t *turnRun) flushPendingToolImages(ctx context.Context) {
	if len(t.pendingToolImages) == 0 {
		return
	}
	imgs := t.pendingToolImages
	sources := t.pendingToolImageSources
	t.pendingToolImages = nil
	t.pendingToolImageSources = nil
	if !t.canUseVision(ctx) {
		return
	}
	label := "tool output"
	if len(sources) > 0 {
		label = strings.Join(sources, ", ")
	}
	t.history = append(t.history, llm.Message{
		Role:   llm.RoleUser,
		Text:   fmt.Sprintf("[Visual output attached from %s]", label),
		Images: imgs,
	})
	t.vision = true
}

// finishTool records a call's outcome, publishes it, and adds its result to the history.
func (t *turnRun) finishTool(ctx context.Context, c domain.ToolCall, status domain.ToolStatus, result, summary string, tainted bool) error {
	if status == domain.ToolOK {
		t.repairConsec = 0
	}
	var injectedDirective string
	if t.r.cfg.Harness != nil && t.htc != nil {
		ev := &harnessdomain.ToolEvent{
			Turn:           t.htc,
			StepIndex:      t.stepIdx,
			CallID:         c.ID,
			Tool:           c.Tool,
			Risk:           c.Risk,
			ArgsJSON:       string(c.Args),
			PolicyDecision: c.Decision,
			Status:         string(status),
			ResultText:     result,
			ResultSummary:  summary,
			Tainted:        tainted,
			InvalidArgs:    status == domain.ToolInvalidArgs,
		}
		if status != domain.ToolOK {
			ev.Error = firstLine(result)
		}
		if err := t.r.cfg.Harness.AfterTool(ctx, ev); err == nil {
			result = ev.ResultText
			injectedDirective = ev.InjectedDirective
			if ev.AbortStopReason != "" && t.abortReason == "" {
				t.abortReason = domain.StopReason(ev.AbortStopReason)
			}
		}
	}
	t.ended = ports.ToolTrace{Status: status, Risk: c.Risk}
	ended := t.r.now()
	if c.Tool == "run_command" && status == domain.ToolOK {
		if tail := summarizeCommandOutput(result); tail != "" {
			if summary != "" {
				summary += " · " + tail
			} else {
				summary = tail
			}
		}
	}
	c.Status, c.Result, c.ResultSummary, c.Tainted, c.EndedAt = status, result, summary, tainted, &ended
	if c.ResultSummary == "" {
		c.ResultSummary = firstLine(result)
	}
	if err := t.r.cfg.Store.SaveToolCall(ctx, c); err != nil {
		return storageErr(err)
	}
	t.r.publish(ports.ThreadToolCall{Call: c})
	t.tainted = t.tainted || tainted
	t.history = append(t.history, toolMessage(c))
	if injectedDirective != "" {
		t.history = append(t.history, llm.Message{Role: llm.RoleUser, Text: injectedDirective})
	}
	return nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	if len(line) > 200 {
		line = string([]rune(line)[:min(len([]rune(line)), 200)])
	}
	return line
}

// summarizeCommandOutput extracts the last non-empty meaningful line(s) from a run_command
// result (ignoring the trailing `[exit N]` footer) so interactive clients display concise
// command output inline without requiring the user to open the block viewer.
func summarizeCommandOutput(result string) string {
	lines := strings.Split(strings.ReplaceAll(result, "\r\n", "\n"), "\n")
	var kept []string
	for i := len(lines) - 1; i >= 0 && len(kept) < 2; i-- {
		ln := strings.TrimSpace(lines[i])
		if ln == "" || (strings.HasPrefix(ln, "[exit ") && strings.HasSuffix(ln, "]")) {
			continue
		}
		kept = append(kept, ln)
	}
	if len(kept) == 0 {
		return ""
	}
	for i, j := 0, len(kept)-1; i < j; i, j = i+1, j-1 {
		kept[i], kept[j] = kept[j], kept[i]
	}
	out := strings.Join(kept, " | ")
	rs := []rune(out)
	if len(rs) > 180 {
		out = string(rs[:179]) + "…"
	}
	return out
}

// verdictDecision is `tool_calls.decision` for the policy's verdict (REQ-ACP-007).
func verdictDecision(v secdomain.Verdict) string {
	switch v {
	case secdomain.VerdictAllow:
		return domain.DecisionAllow
	case secdomain.VerdictDeny:
		return domain.DecisionDeny
	default:
		return domain.DecisionAsk
	}
}

func (t *turnRun) startSpan(ctx context.Context, kind, name string, stepIndex int, attrs map[string]any) (context.Context, func(status string, extra map[string]any)) {
	st, ok := t.r.cfg.Tracer.(ports.SpanTracer)
	if !ok {
		return ctx, func(string, map[string]any) {}
	}
	return st.Span(ctx, kind, name, stepIndex, attrs)
}
