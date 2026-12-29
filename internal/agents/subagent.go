package agents

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	agentdefsdomain "github.com/ecrespo/umbral/internal/agentdefs/domain"
	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	hooksdomain "github.com/ecrespo/umbral/internal/hooks/domain"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	toolsports "github.com/ecrespo/umbral/internal/tools/ports"
)

// DefaultMaxSubagentDepth bounds recursive delegate_subagent nesting (REQ-HRN-007).
const DefaultMaxSubagentDepth = 2

const maxDistilledSummaryChars = 4000

// DelegateSubagent spawns a scoped child thread (threads.parent_thread_id) with isolated context,
// strict recursion depth cap, inherited-or-narrowed permission mode (never escalating above the
// parent), deducted token/cost sub-budget, parent-child subagent trace span, upward taint
// propagation (REQ-SEC-006), and a distilled summary return (REQ-HRN-007).
func (r *Runtime) DelegateSubagent(ctx context.Context, req toolsports.SubagentRequest) (toolsports.SubagentResult, error) {
	if strings.TrimSpace(req.ParentThreadID) == "" {
		return toolsports.SubagentResult{}, fmt.Errorf("%w: parent_thread_id is required", domain.ErrValidation)
	}
	prompt := strings.TrimSpace(req.Prompt)
	if prompt == "" {
		return toolsports.SubagentResult{}, fmt.Errorf("%w: subagent prompt must not be empty", domain.ErrValidation)
	}

	parent, err := r.cfg.Store.Thread(ctx, req.ParentThreadID)
	if err != nil {
		return toolsports.SubagentResult{}, err
	}

	// Enforce recursion depth cap (REQ-HRN-007).
	maxDepth := r.cfg.HarnessProfile.MaxSubagentDepth
	if maxDepth <= 0 {
		maxDepth = DefaultMaxSubagentDepth
	}
	parentDepth, err := r.subagentDepth(ctx, parent, maxDepth+1)
	if err != nil {
		return toolsports.SubagentResult{}, err
	}
	pr := r.projectRouting(parent.Cwd)
	ctx = llm.WithProjectRouting(ctx, pr)
	childDepth := parentDepth + 1
	if childDepth > maxDepth {
		return toolsports.SubagentResult{}, fmt.Errorf("%w: subagent recursion depth limit (%d) reached", domain.ErrValidation, maxDepth)
	}

	// Resolve optional named declarative profile (DD-038, REQ-AGP-002, REQ-AGP-004, REQ-AGP-007).
	var prof *agentdefsdomain.Profile
	if agentName := strings.TrimSpace(req.Agent); agentName != "" {
		if r.cfg.Profiles == nil {
			return toolsports.SubagentResult{}, fmt.Errorf("%w: agent profile registry is not configured", domain.ErrValidation)
		}
		prof, err = r.resolveProfile(ctx, agentName, parent.Cwd)
		if err != nil {
			return toolsports.SubagentResult{}, err
		}
		if prof.Mode == agentdefsdomain.ModePrimary {
			return toolsports.SubagentResult{}, fmt.Errorf("%w: agent profile %q has mode=primary and cannot be delegated as a subagent", domain.ErrValidation, prof.Name)
		}
	} else if r.cfg.Profiles != nil {
		_, defSub := r.defaultProfiles()
		if pr != nil && pr.DefaultSubagentProfile != "" {
			defSub = pr.DefaultSubagentProfile
		}
		if defSub != "" {
			if p, pErr := r.resolveProfile(ctx, defSub, parent.Cwd); pErr == nil && p != nil && p.Mode != agentdefsdomain.ModePrimary {
				prof = p
			}
		}
	}

	// Enforce inherited-or-narrowed permission mode (never wider than parent, never full-auto).
	childMode, err := resolveSubagentMode(parent, prof, req.Mode)
	if err != nil {
		return toolsports.SubagentResult{}, err
	}

	// Enforce bounded sub-budget deducted from the parent's remaining token budget, reserving
	// concurrent sibling subagent slices and synthesis headroom so a parallel fan-out cannot
	// exhaust 100% of the parent before it synthesizes their reports (REQ-HRN-007).
	profBudget := int64(0)
	if prof != nil && prof.BudgetTokens > 0 {
		profBudget = prof.BudgetTokens
	}
	budget, reserved, ok := r.reserveSubagentBudget(parent.ID, parent.BudgetTokens, parent.TokensUsed, req.BudgetTokens, profBudget)
	if !ok {
		return toolsports.SubagentResult{}, fmt.Errorf("%w: parent thread %s has no remaining token budget", domain.ErrValidation, parent.ID)
	}
	if reserved > 0 {
		defer r.releaseSubagentBudget(parent.ID, reserved)
	}

	maxSteps := req.MaxSteps
	if maxSteps <= 0 && prof != nil && prof.MaxSteps > 0 {
		maxSteps = prof.MaxSteps
	}
	if maxSteps <= 0 || maxSteps > parent.MaxSteps {
		maxSteps = min(parent.MaxSteps, 15)
		if maxSteps <= 0 {
			maxSteps = 10
		}
	}

	// Resolve heterogeneous provider/model/runtime independently from parent (REQ-AGP-002),
	// preferring per-provider role routing (`[providers.roles]` / provider heuristics) within
	// the parent's active provider before falling back to global `[classes]` (DD-045, REQ-LLM-013).
	childModel := strings.TrimSpace(req.Model)
	childModelClass := strings.TrimSpace(req.ModelClass)
	childACP := ""
	childProfileName := ""
	if prof != nil {
		childProfileName = prof.Name
		if prof.Runtime == agentdefsdomain.RuntimeACP && childModel == "" && childModelClass == "" {
			childACP = prof.ACPAgent
		} else if childModel == "" && childModelClass == "" {
			childModel = prof.Model
			childModelClass = prof.ModelClass
		}
	}
	if childACP == "" && childModel == "" {
		targetRole := childModelClass
		if targetRole == "" {
			targetRole = domain.DefaultModelClass // "code"
		}
		parentProv := providerOfModel(parent.Model)
		hasProjectRole := pr != nil && parentProv != "" && strings.TrimSpace(pr.Roles[parentProv][targetRole]) != ""
		if pr != nil && !hasProjectRole && len(pr.Classes[targetRole]) > 0 {
			// Project `.umbral/models(.local).toml` explicitly declares `[classes.<role>]`:
			// route through the project's full ordered class fallback chain (DD-047, REQ-CFG-008)
			// instead of pinning a single provider-family heuristic model.
			childModelClass = targetRole
		} else if parentProv != "" {
			if roleModel := r.resolveProviderRole(ctx, parentProv, targetRole); roleModel != "" {
				childModel = roleModel
				childModelClass = targetRole
			}
		}
	}
	if childACP == "" && childModel == "" && childModelClass == "" {
		childModel = parent.Model
		childModelClass = parent.ModelClass
	}

	// Resolve filesystem isolation (REQ-WT-009): explicit override > profile > inherit.
	childIsolation := strings.ToLower(strings.TrimSpace(req.Isolation))
	if childIsolation == "" && prof != nil && prof.Isolation != "" {
		childIsolation = string(prof.Isolation)
	}
	if childIsolation == "" {
		childIsolation = string(agentdefsdomain.IsolationInherit)
	}
	if childIsolation != string(agentdefsdomain.IsolationInherit) && childIsolation != string(agentdefsdomain.IsolationWorktree) {
		return toolsports.SubagentResult{}, fmt.Errorf("%w: invalid subagent isolation %q", domain.ErrValidation, childIsolation)
	}

	// Verify model availability (including local_only enforcement) before creating child thread.
	if childACP == "" {
		probeThread := domain.Thread{Model: childModel, ModelClass: childModelClass, AgentProfile: childProfileName}
		if ok, reason := r.hasAvailableCandidate(ctx, probeThread, prof); !ok {
			return toolsports.SubagentResult{}, fmt.Errorf("%w: %s", domain.ErrProviderUnavailable, reason)
		}
	}

	title := strings.TrimSpace(req.Title)
	if title == "" {
		if childProfileName != "" {
			title = fmt.Sprintf("@%s: %s", childProfileName, firstLine(prompt))
		} else {
			title = "subagent: " + firstLine(prompt)
		}
	}
	// Subagent titles must never mimic fork/auto-continue prefixes used by subagentDepth.
	if isForkTitle(title) {
		title = "subagent: " + title
	}

	childCwd, err := r.resolveSubagentCwd(ctx, parent, req.Cwd)
	if err != nil {
		return toolsports.SubagentResult{}, err
	}

	createParams := domain.CreateParams{
		Title:          title,
		Mode:           childMode,
		Model:          childModel,
		ModelClass:     childModelClass,
		Agent:          childACP,
		AgentProfile:   childProfileName,
		Isolation:      childIsolation,
		Worktree:       childIsolation == string(agentdefsdomain.IsolationWorktree),
		Cwd:            childCwd,
		Workspace:      parent.WorkspaceID,
		ParentThreadID: parent.ID,
		HarnessProfile: parent.HarnessProfile,
		MaxSteps:       maxSteps,
		BudgetTokens:   budget,
	}
	child, err := r.Create(ctx, createParams)
	if err != nil {
		return toolsports.SubagentResult{}, err
	}

	if r.cfg.Hooks != nil {
		startRes, sErr := r.cfg.Hooks.Dispatch(ctx, hooksdomain.EventSubagentStart, parent.Cwd, child.AgentProfile, hooksdomain.Payload{
			ThreadID:     child.ID,
			AgentProfile: child.AgentProfile,
			Model:        child.Model,
			Cwd:          child.Cwd,
			UserPrompt:   prompt,
		})
		if sErr == nil && startRes.Blocked {
			reason := startRes.Reason
			if reason == "" {
				reason = "blocked by SubagentStart hook"
			}
			return toolsports.SubagentResult{}, fmt.Errorf("%w: %s", domain.ErrValidation, reason)
		}
	}

	spanCtx := ctx
	endSpan := func(string, map[string]any) {}
	if st, ok := r.cfg.Tracer.(ports.SpanTracer); ok {
		spanCtx, endSpan = st.Span(ctx, "subagent", "delegate_subagent", 0, map[string]any{
			"parent_thread_id": parent.ID,
			"child_thread_id":  child.ID,
			"depth":            childDepth,
			"mode":             string(childMode),
			"budget_tokens":    budget,
		})
	}

	// Persist the child's initial prompt and begin its turn synchronously inside the parent's
	// active concurrency slot (avoids deadlock when max_concurrent_turns == 1).
	turnID := r.cfg.NewID(prefixTurn)
	msg := domain.Message{
		ID:        r.cfg.NewID(prefixMessage),
		ThreadID:  child.ID,
		TurnID:    turnID,
		Role:      domain.RoleUser,
		Content:   prompt,
		CreatedAt: r.now(),
	}
	if _, _, err := r.cfg.Store.BeginTurn(spanCtx, msg, false, r.maxCost(), r.now()); err != nil {
		endSpan(spanStatusError, map[string]any{"error": err.Error()})
		return toolsports.SubagentResult{}, err
	}
	child.State = domain.StateRunning
	child.Queued = false

	// Announce the spawned child thread as working immediately so interactive clients
	// (umbral-code / umbral-desktop) list live subagents without waiting for turn end.
	childLock := r.attentionLock(child.ID)
	childLock.Lock()
	r.publish(ports.ThreadAttentionChanged{ThreadID: child.ID, AttentionState: attentionWorking})
	childLock.Unlock()

	// Track child turn so nested subagents and cancellation propagate properly.
	childCtx, cancel := context.WithCancel(spanCtx)
	ct := &turn{
		id:     turnID,
		cancel: cancel,
		done:   make(chan struct{}),
		live:   liveness{window: r.stallWindow(childCtx, child), lastAt: r.cfg.Now(), lastEvent: activityTurnStarted},
	}
	r.mu.Lock()
	r.turns[child.ID] = ct
	r.mu.Unlock()

	var stop domain.StopReason
	var childUsage domain.Usage
	var childTainted bool
	var resolvedModel string
	func() {
		defer close(ct.done)
		defer cancel()
		defer func() {
			r.mu.Lock()
			if r.turns[child.ID] == ct {
				delete(r.turns, child.ID)
			}
			r.mu.Unlock()
		}()
		stop, _, childUsage, childTainted, resolvedModel = r.runTurnDetailed(childCtx, child, msg, nil, nil, nil)
		ct.stop = stop
	}()

	// Deduct child's spent tokens and cost from the parent thread (REQ-HRN-007).
	if !r.addSubagentUsage(parent.ID, childUsage) {
		// Parent has no active running turn (e.g. direct call): persist deduction directly.
		_ = r.cfg.Store.FinishTurn(context.WithoutCancel(ctx), parent.ID, parent.State, false, childUsage, r.now())
	}

	if resolvedModel == "" {
		resolvedModel = child.Model
		if resolvedModel == "" && child.Agent != "" {
			resolvedModel = "acp/" + child.Agent
		}
		if resolvedModel == "" {
			resolvedModel = child.ModelClass
		}
	}

	var wtBranch string
	var wtChangedFiles []string
	var wtDiffStat string
	if child.WorktreeID != "" && r.cfg.Worktrees != nil {
		if wt, ok, aErr := r.cfg.Worktrees.Active(context.WithoutCancel(ctx), child.ID); aErr == nil && ok {
			wtBranch = wt.Branch
		}
		if dr, ok := r.cfg.Worktrees.(ports.WorktreeDiffReader); ok {
			if files, stat, dErr := dr.DiffSummary(context.WithoutCancel(ctx), child.WorktreeID); dErr == nil {
				wtChangedFiles = files
				wtDiffStat = stat
			}
		}
	}

	summary := r.distillChildSummary(context.WithoutCancel(ctx), child.ID, stop)
	if r.cfg.Hooks != nil {
		_, _ = r.cfg.Hooks.Dispatch(context.WithoutCancel(ctx), hooksdomain.EventSubagentStop, parent.Cwd, child.AgentProfile, hooksdomain.Payload{
			ThreadID:     child.ID,
			AgentProfile: child.AgentProfile,
			Model:        resolvedModel,
			Cwd:          child.Cwd,
			ToolOutput:   summary,
			Reason:       string(stop),
		})
	}
	status := "ok"
	if stop != domain.StopEndTurn {
		status = spanStatusError
	}
	spanExtra := map[string]any{
		"child_thread_id": child.ID,
		"agent_profile":   child.AgentProfile,
		"model":           resolvedModel,
		"stop_reason":     string(stop),
		"tainted":         childTainted,
		"tokens_used":     childUsage.InTokens + childUsage.OutTokens,
		"cost_micro_usd":  childUsage.CostMicroUSD,
	}
	if child.WorktreeID != "" {
		spanExtra["worktree_id"] = child.WorktreeID
		if wtBranch != "" {
			spanExtra["branch"] = wtBranch
		}
	}
	endSpan(status, spanExtra)

	return toolsports.SubagentResult{
		ChildThreadID: child.ID,
		AgentProfile:  child.AgentProfile,
		Model:         resolvedModel,
		StopReason:    string(stop),
		Summary:       summary,
		Tainted:       childTainted,
		WorktreeID:    child.WorktreeID,
		Branch:        wtBranch,
		ChangedFiles:  wtChangedFiles,
		DiffStat:      wtDiffStat,
	}, nil
}

// isForkTitle identifies continuation/branch threads created by Runtime.Fork (manual `/fork`
// or auto-continue hops). They share the parent's lineage via ParentThreadID for UI grouping
// and cost tracking, but are peer continuations — not nested subagent recursions.
func isForkTitle(title string) bool {
	s := strings.TrimSpace(title)
	return strings.HasPrefix(s, autoHopTitlePrefix) ||
		strings.HasPrefix(s, "fork: ") ||
		strings.HasPrefix(s, "fork (step ")
}

func (r *Runtime) subagentDepth(ctx context.Context, th domain.Thread, maxWalk int) (int, error) {
	depth := 0
	curr := th
	seen := map[string]bool{th.ID: true}
	for curr.ParentThreadID != "" {
		if !isForkTitle(curr.Title) {
			depth++
			if depth >= maxWalk {
				return depth, nil
			}
		}
		if seen[curr.ParentThreadID] {
			return depth, nil
		}
		seen[curr.ParentThreadID] = true
		parent, err := r.cfg.Store.Thread(ctx, curr.ParentThreadID)
		if err != nil {
			return depth, err
		}
		curr = parent
	}
	return depth, nil
}

func modeRank(m secdomain.Mode) (int, bool) {
	switch m {
	case secdomain.ModeAsk:
		return 0, true
	case secdomain.ModeNormal:
		return 1, true
	case secdomain.ModeAutoEdit:
		return 2, true
	default:
		return -1, false
	}
}

func resolveSubagentMode(parent domain.Thread, prof *agentdefsdomain.Profile, requested string) (secdomain.Mode, error) {
	// Start from the parent's ceiling (never full-auto).
	parentCeiling := parent.Mode
	if parentCeiling == "" || parentCeiling == secdomain.ModeFullAuto {
		parentCeiling = secdomain.ModeAutoEdit
	}
	pRank, ok := modeRank(parentCeiling)
	if !ok {
		parentCeiling = secdomain.ModeNormal
		pRank = 1
	}

	// Narrow ceiling further if the profile declares a stricter permission_mode.
	// A profile declaring a wider mode than the parent is clamped down to parentCeiling (REQ-AGP-004).
	effectiveCeiling := parentCeiling
	eRank := pRank
	if prof != nil && strings.TrimSpace(prof.PermissionMode) != "" {
		pm := secdomain.Mode(strings.TrimSpace(prof.PermissionMode))
		if pm != secdomain.ModeFullAuto {
			if pr, ok := modeRank(pm); ok && pr < eRank {
				effectiveCeiling = pm
				eRank = pr
			}
		}
	}

	req := strings.TrimSpace(requested)
	if req == "" {
		return effectiveCeiling, nil
	}
	if secdomain.Mode(req) == secdomain.ModeFullAuto {
		return "", fmt.Errorf("%w: subagent cannot run in full-auto mode", domain.ErrValidation)
	}
	rRank, ok := modeRank(secdomain.Mode(req))
	if !ok {
		return "", fmt.Errorf("%w: invalid subagent mode %q", domain.ErrValidation, req)
	}
	if rRank > pRank {
		return "", fmt.Errorf("%w: subagent mode %q cannot widen parent mode %q", domain.ErrValidation, req, parentCeiling)
	}
	if rRank > eRank {
		return "", fmt.Errorf("%w: subagent mode %q cannot widen profile %q permission_mode %q", domain.ErrValidation, req, prof.Name, effectiveCeiling)
	}
	return secdomain.Mode(req), nil
}

func (r *Runtime) distillChildSummary(ctx context.Context, childID string, stop domain.StopReason) string {
	var text string
	if msgs, err := r.cfg.Store.Messages(ctx, childID); err == nil {
		for i := len(msgs) - 1; i >= 0; i-- {
			if msgs[i].Role == domain.RoleAssistant && strings.TrimSpace(msgs[i].Content) != "" {
				text = strings.TrimSpace(msgs[i].Content)
				break
			}
		}
	}
	// When a subagent stops early (e.g. StopBudget) or emits no assistant text, append a
	// concise ledger of the tool actions it actually executed so the orchestrator knows
	// which files were edited or commands ran instead of guessing blind.
	if stop != domain.StopEndTurn || text == "" {
		if ledger := r.childToolLedger(ctx, childID); ledger != "" {
			if text == "" {
				text = fmt.Sprintf("subagent %s finished with stop_reason=%s (no final summary)\n%s", childID, stop, ledger)
			} else {
				text = fmt.Sprintf("%s\n\n[subagent stopped early (%s); executed actions:]\n%s", text, stop, ledger)
			}
		}
	}
	if text == "" {
		return fmt.Sprintf("subagent %s finished with stop_reason=%s (no assistant text)", childID, stop)
	}
	if len([]rune(text)) > maxDistilledSummaryChars {
		runes := []rune(text)
		text = string(runes[:min(len(runes), maxDistilledSummaryChars)]) + "\n...[truncated]"
	}
	return text
}

func (r *Runtime) childToolLedger(ctx context.Context, childID string) string {
	calls, err := r.cfg.Store.ToolCalls(ctx, childID)
	if err != nil || len(calls) == 0 {
		return ""
	}
	const maxListed = 12
	start := 0
	if len(calls) > maxListed {
		start = len(calls) - maxListed
	}
	var b strings.Builder
	for _, c := range calls[start:] {
		status := string(c.Status)
		args := strings.Join(strings.Fields(string(c.Args)), " ")
		if len([]rune(args)) > 120 {
			args = string([]rune(args)[:119]) + "…"
		}
		fmt.Fprintf(&b, "- %s (%s): %s\n", c.Tool, status, args)
	}
	return strings.TrimSpace(b.String())
}

func (r *Runtime) addSubagentUsage(parentThreadID string, u domain.Usage) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	tr := r.turns[parentThreadID]
	if tr == nil {
		return false
	}
	tr.subUsage.InTokens += u.InTokens
	tr.subUsage.OutTokens += u.OutTokens
	tr.subUsage.CostMicroUSD += u.CostMicroUSD
	return true
}

func (r *Runtime) subagentUsage(threadID string) domain.Usage {
	r.mu.Lock()
	defer r.mu.Unlock()
	tr := r.turns[threadID]
	if tr == nil {
		return domain.Usage{}
	}
	return tr.subUsage
}

func (r *Runtime) setLiveUsage(threadID string, u domain.Usage) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if tr := r.turns[threadID]; tr != nil {
		tr.liveUsage = u
	}
}

func (r *Runtime) activeTurnUsage(threadID string) domain.Usage {
	r.mu.Lock()
	defer r.mu.Unlock()
	tr := r.turns[threadID]
	if tr == nil {
		return domain.Usage{}
	}
	return domain.Usage{
		InTokens:     tr.liveUsage.InTokens + tr.subUsage.InTokens,
		OutTokens:    tr.liveUsage.OutTokens + tr.subUsage.OutTokens,
		CostMicroUSD: tr.liveUsage.CostMicroUSD + tr.subUsage.CostMicroUSD,
	}
}

func (r *Runtime) reserveSubagentBudget(parentID string, parentBudget, parentTokensUsed, requested, profBudget int64) (budget, reserved int64, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	tr := r.turns[parentID]
	var activeUsed, activeReserved int64
	if tr != nil {
		activeUsed = tr.liveUsage.InTokens + tr.liveUsage.OutTokens + tr.subUsage.InTokens + tr.subUsage.OutTokens
		activeReserved = tr.subReserved
	}
	remaining := parentBudget - parentTokensUsed - activeUsed - activeReserved
	if remaining <= 0 {
		return 0, 0, false
	}

	// Inside a live parent turn, keep a bounded synthesis headroom (min(12.5%, 80k)) on the
	// parent so concurrent fan-out subagents cannot consume 100% of the parent budget before
	// it reads their reports, while still giving coder subagents ample room to finish.
	pool := remaining
	if tr != nil && parentBudget > 0 {
		headroom := min(parentBudget/8, 80_000)
		if remaining > headroom {
			pool = remaining - headroom
		} else {
			pool = max(remaining/2, 1)
		}
	}

	switch {
	case requested > 0:
		budget = min(requested, remaining)
	case profBudget > 0:
		budget = min(profBudget, pool)
	default:
		budget = pool / 2
		if budget <= 0 {
			budget = pool
		}
	}
	if budget > remaining {
		budget = remaining
	}
	if tr != nil {
		tr.subReserved += budget
		reserved = budget
	}
	return budget, reserved, true
}

func (r *Runtime) releaseSubagentBudget(parentID string, reserved int64) {
	if reserved <= 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if tr := r.turns[parentID]; tr != nil {
		tr.subReserved -= reserved
		if tr.subReserved < 0 {
			tr.subReserved = 0
		}
	}
}

// resolveSubagentCwd validates an optional subagent working directory override, confining it to
// either the parent thread's CWD or one of the workspace's attached folder roots (REQ-HRN-007).
func (r *Runtime) resolveSubagentCwd(ctx context.Context, parent domain.Thread, raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return parent.Cwd, nil
	}
	cand := raw
	if !filepath.IsAbs(cand) {
		cand = filepath.Join(parent.Cwd, cand)
	}
	cand = filepath.Clean(cand)
	info, err := os.Stat(cand)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%w: subagent cwd %q is not an existing directory", domain.ErrValidation, raw)
	}
	candReal := evalSymlinksOrClean(cand)

	allowedRoots := []string{evalSymlinksOrClean(parent.Cwd)}
	if parent.WorkspaceID != "" && r.cfg.WorkspaceContext != nil {
		if items, err := r.cfg.WorkspaceContext.ListWorkspaceContext(ctx, parent.WorkspaceID); err == nil {
			for _, it := range items {
				if it.Kind == "folder" && strings.TrimSpace(it.Path) != "" {
					allowedRoots = append(allowedRoots, evalSymlinksOrClean(it.Path))
				}
			}
		}
	}
	for _, root := range allowedRoots {
		if root == "" {
			continue
		}
		if pathWithinRoot(candReal, root) {
			return cand, nil
		}
	}
	return "", fmt.Errorf("%w: subagent cwd %q is outside parent directory and attached workspace roots", domain.ErrValidation, raw)
}

func evalSymlinksOrClean(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return filepath.Clean(resolved)
	}
	return filepath.Clean(p)
}

func pathWithinRoot(target, root string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
