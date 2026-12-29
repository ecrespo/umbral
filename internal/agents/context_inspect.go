package agents

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strings"

	agentdefsdomain "github.com/ecrespo/umbral/internal/agentdefs/domain"
	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	ctxdomain "github.com/ecrespo/umbral/internal/context/domain"
	ctxports "github.com/ecrespo/umbral/internal/context/ports"
	llm "github.com/ecrespo/umbral/internal/llmgw/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

var _ ports.InspectContextThreads = (*Runtime)(nil)

// InspectContext computes a read-only, real-time breakdown of a native thread's context window
// usage across conversation, system prompt, built-in tools, rules files, workspace context,
// skills, MCP tools, compaction summary, and free space (API §5.60, DD-037, REQ-CTX-008).
func (r *Runtime) InspectContext(ctx context.Context, threadID string) (ports.ContextInspectResult, error) {
	threadID = strings.TrimSpace(threadID)
	if threadID == "" {
		return ports.ContextInspectResult{}, fmt.Errorf("%w: thread_id is required", domain.ErrValidation)
	}

	th, err := r.cfg.Store.Thread(ctx, threadID)
	if err != nil {
		return ports.ContextInspectResult{}, err
	}
	if th.Agent != "" {
		return ports.ContextInspectResult{}, fmt.Errorf("%w: hosted agent threads manage their own context", domain.ErrValidation)
	}

	cwd, mode := th.Cwd, th.Mode
	if place, pErr := r.place(ctx, th); pErr == nil {
		cwd, mode = place.Cwd, place.Mode
	}

	msgs, err := r.cfg.Store.Messages(ctx, th.ID)
	if err != nil {
		return ports.ContextInspectResult{}, err
	}
	calls, err := r.cfg.Store.ToolCalls(ctx, th.ID)
	if err != nil {
		return ports.ContextInspectResult{}, err
	}
	prevSummary, history, _ := rebuildHistory(msgs, calls)

	userTokens, agentTokens, toolCallTokens := estimateHistoryCategories(history)
	var summaryTokens int64
	if prevSummary != "" {
		summaryTokens = ctxdomain.EstimateText(ctxdomain.SummaryHeader() + prevSummary)
	}

	var activeProfile *agentdefsdomain.Profile
	if th.AgentProfile != "" && r.cfg.Profiles != nil {
		if prof, pErr := r.resolveProfile(ctx, th.AgentProfile, cwd); pErr == nil {
			activeProfile = prof
		}
	}

	systemToolsTokens, mcpToolsTokens := r.estimateToolCategories(mode, activeProfile)

	baseIn := ctxdomain.SystemInput{Cwd: cwd, Mode: string(mode)}
	var rules []ctxdomain.RulesFile
	if r.cfg.Context != nil {
		if rf, rErr := r.cfg.Context.Rules(ctx, cwd); rErr == nil {
			rules = rf
		}
		if g, gErr := r.cfg.Context.Git(ctx, cwd); gErr == nil {
			baseIn.Git = g
		}
	}
	basePrompt, _ := ctxdomain.RenderSystem(baseIn)
	basePrompt = appendProfileSystemPrompt(basePrompt, activeProfile)
	systemPromptTokens := ctxdomain.EstimateText(basePrompt)

	rulesTokens, systemFiles := estimateRulesCategory(baseIn, systemPromptTokens, rules)
	skillsTokens, skillFiles := r.estimateSkillsCategory(ctx, baseIn, systemPromptTokens)
	workspaceTokens, workspaceFiles := r.estimateWorkspaceCategory(ctx, th.WorkspaceID, baseIn, systemPromptTokens)

	usedTokens := userTokens + agentTokens + toolCallTokens +
		systemPromptTokens + systemToolsTokens + rulesTokens +
		workspaceTokens + skillsTokens + mcpToolsTokens + summaryTokens

	ctx = r.withProjectCtx(ctx, cwd)
	modelWin := r.cfg.Models.Window(ctx, th.ModelClass, th.Model)
	compactThreshold := r.compactThreshold()
	effectiveWin := effectiveCompactionWindow(modelWin, compactThreshold, th.BudgetTokens)
	windowTokens := modelWin
	if windowTokens <= 0 {
		windowTokens = effectiveWin
	}
	if windowTokens <= 0 {
		windowTokens = defaultMaxSoftCompactionWindow
	}
	winBudget := ctxdomain.NewBudget(windowTokens, 0)
	compactBudget := ctxdomain.NewBudget(effectiveWin, 0)
	autoCompactTokens := compactBudget.Available()

	freeTokens := windowTokens - usedTokens
	if freeTokens < 0 {
		freeTokens = 0
	}

	categories := []ports.ContextCategory{
		makeContextCategory("user_messages", "User messages", userTokens, windowTokens),
		makeContextCategory("agent_responses", "Agent responses", agentTokens, windowTokens),
		makeContextCategory("tool_calls", "Tool calls", toolCallTokens, windowTokens),
		makeContextCategory("system_prompt", "System prompt", systemPromptTokens, windowTokens),
		makeContextCategory("system_tools", "System tools", systemToolsTokens, windowTokens),
		makeContextCategory("rules", "Rules", rulesTokens, windowTokens),
		makeContextCategory("workspace", "Workspace context", workspaceTokens, windowTokens),
		makeContextCategory("skills", "Skills", skillsTokens, windowTokens),
		makeContextCategory("mcp_tools", "MCP tools", mcpToolsTokens, windowTokens),
	}
	if summaryTokens > 0 {
		categories = append(categories, makeContextCategory("compaction_summary", "Compaction summary", summaryTokens, windowTokens))
	}
	categories = append(categories, makeContextCategory("free_space", "Free space", freeTokens, windowTokens))

	modelLabel := th.Model
	if modelLabel == "" {
		modelLabel = th.ModelClass
	}

	subagents := r.inspectChildSubagents(ctx, th.ID)

	return ports.ContextInspectResult{
		ThreadID:              th.ID,
		AgentProfile:          th.AgentProfile,
		Model:                 modelLabel,
		ModelClass:            th.ModelClass,
		WindowTokens:          windowTokens,
		UsedTokens:            usedTokens,
		FreeTokens:            freeTokens,
		UsedPercent:           contextPercent(usedTokens, windowTokens),
		ReserveTokens:         winBudget.Reserve,
		AutoCompactTokens:     autoCompactTokens,
		AutoCompactPercent:    contextPercent(autoCompactTokens, windowTokens),
		AutoCompactConfigured: compactThreshold > 0,
		ThreadBudgetTokens:    th.BudgetTokens,
		ThreadTokensUsed:      th.TokensUsed,
		Categories:            categories,
		SkillFiles:            skillFiles,
		SystemFiles:           systemFiles,
		WorkspaceFiles:        workspaceFiles,
		Subagents:             subagents,
	}, nil
}

func estimateHistoryCategories(history []llm.Message) (userTokens, agentTokens, toolCallTokens int64) {
	for _, m := range history {
		switch m.Role {
		case llm.RoleUser:
			userTokens += ctxdomain.EstimateMessage(m)
		case llm.RoleAssistant:
			agentTokens += 4 + ctxdomain.EstimateText(m.Text)
			for _, tc := range m.ToolCalls {
				toolCallTokens += ctxdomain.EstimateText(tc.Name) + ctxdomain.EstimateText(tc.Input)
			}
		case llm.RoleTool:
			toolCallTokens += ctxdomain.EstimateMessage(m)
		}
	}
	return userTokens, agentTokens, toolCallTokens
}

func (r *Runtime) estimateToolCategories(mode secdomain.Mode, prof *agentdefsdomain.Profile) (systemTools, mcpTools int64) {
	if r.cfg.Tools == nil {
		return 0, 0
	}
	for _, spec := range r.cfg.Tools.Specs() {
		if !secdomain.Exposed(mode, spec.Risk) || !profileAllowsTool(prof, spec.Name) {
			continue
		}
		tok := ctxdomain.EstimateText(spec.Name) + ctxdomain.EstimateText(spec.Description)
		if schema, err := json.Marshal(spec.InputSchema); err == nil {
			tok += ctxdomain.EstimateText(string(schema))
		}
		if strings.HasPrefix(spec.Name, "mcp_") {
			mcpTools += tok
		} else {
			systemTools += tok
		}
	}
	return systemTools, mcpTools
}

func estimateRulesCategory(baseIn ctxdomain.SystemInput, baseTokens int64, rules []ctxdomain.RulesFile) (int64, []ports.ContextFileEntry) {
	if len(rules) == 0 {
		return 0, []ports.ContextFileEntry{}
	}
	withRules := baseIn
	withRules.Rules = rules
	rendered, _ := ctxdomain.RenderSystem(withRules)
	delta := ctxdomain.EstimateText(rendered) - baseTokens
	if delta < 0 {
		delta = 0
	}
	files := make([]ports.ContextFileEntry, 0, len(rules))
	for _, rf := range rules {
		lines := countTextLines(rf.Content)
		detail := fmt.Sprintf("1-%d lines", lines)
		if rf.TruncatedBytes > 0 {
			detail = fmt.Sprintf("1-%d lines (+%dB truncated)", lines, rf.TruncatedBytes)
		}
		files = append(files, ports.ContextFileEntry{
			Kind:           "rules",
			Name:           filepath.Base(rf.Path),
			Path:           rf.Path,
			Detail:         detail,
			Tokens:         ctxdomain.EstimateText(rf.Content),
			Lines:          lines,
			TruncatedBytes: rf.TruncatedBytes,
		})
	}
	return delta, files
}

func (r *Runtime) estimateSkillsCategory(ctx context.Context, baseIn ctxdomain.SystemInput, baseTokens int64) (int64, []ports.ContextFileEntry) {
	if r.cfg.Skills == nil {
		return 0, []ports.ContextFileEntry{}
	}
	entries, err := r.cfg.Skills.Catalog(ctx)
	if err != nil || len(entries) == 0 {
		return 0, []ports.ContextFileEntry{}
	}
	metaByName := map[string]ctxdomain.Skill{}
	if skStore, ok := r.cfg.Skills.(ctxports.Skills); ok {
		if all, lErr := skStore.List(ctx); lErr == nil {
			for _, sk := range all {
				metaByName[sk.Name] = sk
			}
		}
	}
	withSkills := baseIn
	withSkills.Skills = entries
	rendered, _ := ctxdomain.RenderSystem(withSkills)
	delta := ctxdomain.EstimateText(rendered) - baseTokens
	if delta < 0 {
		delta = 0
	}
	files := make([]ports.ContextFileEntry, 0, len(entries))
	for _, e := range entries {
		skPath := "skill:" + e.Name + "/" + ctxdomain.SkillFileName
		detail := "enabled"
		if sk, ok := metaByName[e.Name]; ok {
			if sk.Origin == ctxdomain.SkillOriginBuiltin {
				skPath = "builtin:umbral/" + e.Name + "/" + ctxdomain.SkillFileName
				detail = "builtin"
			} else if strings.TrimSpace(sk.Source) != "" {
				skPath = filepath.Join(sk.Source, ctxdomain.SkillFileName)
				detail = "user"
			}
		}
		tok := ctxdomain.EstimateText("- " + e.Name + ": " + e.Description + "\n")
		files = append(files, ports.ContextFileEntry{
			Kind:   "skill",
			Name:   e.Name,
			Path:   skPath,
			Detail: detail,
			Tokens: tok,
		})
	}
	return delta, files
}

func (r *Runtime) estimateWorkspaceCategory(ctx context.Context, workspaceID string, baseIn ctxdomain.SystemInput, baseTokens int64) (int64, []ports.ContextFileEntry) {
	if workspaceID == "" || r.cfg.WorkspaceContext == nil {
		return 0, []ports.ContextFileEntry{}
	}
	items, err := r.cfg.WorkspaceContext.ListWorkspaceContext(ctx, workspaceID)
	if err != nil || len(items) == 0 {
		return 0, []ports.ContextFileEntry{}
	}
	tr := &turnRun{r: r, workspaceItems: items}
	withWS := baseIn
	tr.gatherWorkspacePromptContext(ctx, &withWS)
	rendered, _ := ctxdomain.RenderSystem(withWS)
	delta := ctxdomain.EstimateText(rendered) - baseTokens
	if delta < 0 {
		delta = 0
	}
	attByPath := make(map[string]ctxdomain.Attachment, len(withWS.WorkspaceFiles))
	for _, att := range withWS.WorkspaceFiles {
		attByPath[att.Ref] = att
	}
	entries := make([]ports.ContextFileEntry, 0, len(items))
	var imageTokens int64
	for _, it := range items {
		label := it.Label
		if label == "" {
			label = filepath.Base(it.Path)
		}
		switch it.Kind {
		case wsCtxKindFolder:
			detail := "RO"
			if it.WriteApproved {
				detail = "RW"
			}
			tok := ctxdomain.EstimateText("- " + label + " (" + detail + ") path=" + it.Path + "\n")
			entries = append(entries, ports.ContextFileEntry{
				Kind:   wsCtxKindFolder,
				Name:   label,
				Path:   it.Path,
				Detail: detail,
				Tokens: tok,
			})
		case wsCtxKindFile:
			var tok int64
			var lines int
			if att, ok := attByPath[it.Path]; ok {
				renderedAtt := att.Render()
				tok = ctxdomain.EstimateText(renderedAtt)
				lines = countTextLines(renderedAtt)
			}
			entries = append(entries, ports.ContextFileEntry{
				Kind:   wsCtxKindFile,
				Name:   label,
				Path:   it.Path,
				Detail: "attached file",
				Tokens: tok,
				Lines:  lines,
			})
		case wsCtxKindImage:
			est := int64(1024)
			if it.Bytes > 0 {
				est = min(max(it.Bytes/750, 256), 2048)
			}
			imageTokens += est
			detail := "image"
			if it.MimeType != "" {
				detail = it.MimeType
			}
			entries = append(entries, ports.ContextFileEntry{
				Kind:   wsCtxKindImage,
				Name:   label,
				Path:   it.Path,
				Detail: detail,
				Tokens: est,
			})
		}
	}
	return delta + imageTokens, entries
}

func (r *Runtime) inspectChildSubagents(ctx context.Context, parentID string) []ports.ContextSubagentEntry {
	cs, ok := r.cfg.Store.(ports.ChildThreadStore)
	if !ok {
		return []ports.ContextSubagentEntry{}
	}
	children, err := cs.ChildThreads(ctx, parentID)
	if err != nil || len(children) == 0 {
		return []ports.ContextSubagentEntry{}
	}
	out := make([]ports.ContextSubagentEntry, 0, len(children))
	for _, ch := range children {
		model := ch.Model
		if model == "" && ch.Agent != "" {
			model = "acp/" + ch.Agent
		}
		if model == "" {
			model = ch.ModelClass
		}
		out = append(out, ports.ContextSubagentEntry{
			ThreadID:     ch.ID,
			Title:        ch.Title,
			AgentProfile: ch.AgentProfile,
			Model:        model,
			ModelClass:   ch.ModelClass,
			WorktreeID:   ch.WorktreeID,
			State:        string(ch.State),
			TokensUsed:   ch.TokensUsed,
			CostMicroUSD: ch.CostMicroUSD,
		})
	}
	return out
}

func makeContextCategory(key, label string, tokens, window int64) ports.ContextCategory {
	return ports.ContextCategory{
		Key:     key,
		Label:   label,
		Tokens:  tokens,
		Percent: contextPercent(tokens, window),
	}
}

func contextPercent(tokens, window int64) float64 {
	if window <= 0 || tokens <= 0 {
		return 0
	}
	p := float64(tokens) * 100.0 / float64(window)
	return math.Round(p*10.0) / 10.0
}

func countTextLines(s string) int {
	if s == "" {
		return 0
	}
	n := strings.Count(s, "\n")
	if !strings.HasSuffix(s, "\n") {
		n++
	}
	return n
}
