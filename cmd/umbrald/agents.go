package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	agentdefsports "github.com/ecrespo/umbral/internal/agentdefs/ports"
	"github.com/ecrespo/umbral/internal/agents"
	"github.com/ecrespo/umbral/internal/agents/adapters/threadstore"
	agentsports "github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/config"
	"github.com/ecrespo/umbral/internal/context/adapters/local"
	"github.com/ecrespo/umbral/internal/context/adapters/skills"
	ctxdomain "github.com/ecrespo/umbral/internal/context/domain"
	ctxports "github.com/ecrespo/umbral/internal/context/ports"
	harnessdomain "github.com/ecrespo/umbral/internal/harness/domain"
	harnessports "github.com/ecrespo/umbral/internal/harness/ports"
	hooksports "github.com/ecrespo/umbral/internal/hooks/ports"
	"github.com/ecrespo/umbral/internal/llmgw"
	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	llmports "github.com/ecrespo/umbral/internal/llmgw/ports"
	"github.com/ecrespo/umbral/internal/obs"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/sessions"
	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
	sessports "github.com/ecrespo/umbral/internal/sessions/ports"
	"github.com/ecrespo/umbral/internal/store"
	"github.com/ecrespo/umbral/internal/tools/adapters/builtin"
	"github.com/ecrespo/umbral/internal/tools/adapters/registry"
	toolsdomain "github.com/ecrespo/umbral/internal/tools/domain"
	toolsports "github.com/ecrespo/umbral/internal/tools/ports"
)

// agentDeps is what the agent runtime is built from.
type agentDeps struct {
	logger   *slog.Logger
	db       *store.Store
	bus      *bus.Bus
	gateway  *gateway
	egress   llmports.EgressLog
	terminal sessports.AgentTerminal
	// keys drives the same PTY for terminal_interact (T-F2-20).
	keys     sessports.AgentKeys
	sessions *sessions.Service
	blocks   *sessions.Reader
	metrics  *obs.Metrics
	tracer   agentsports.Tracer
	// maxCost is the thread cost cap now in force, in micro-USD (REQ-AGT-008).
	maxCost func() int64
	// redact and policy are the rules in force (REQ-SEC-010).
	redact func(string) string
	policy func() secdomain.Policy
	// stallLocal and stallRemote are `[waits]`'s stall windows (REQ-AUT-008); zero takes
	// the runtime's defaults.
	stallLocal, stallRemote time.Duration
	// maxTurns is `[agents] max_concurrent_turns` (REQ-ORC-002).
	maxTurns int
	// defaultBudgetTokens is `[agents] default_budget_tokens` (REQ-AGT-008); zero keeps 400,000.
	defaultBudgetTokens int64
	// compactThresholdTokens is `[agents] compact_threshold_tokens` (REQ-CTX-004); zero uses
	// the runtime's budget-aware automatic default.
	compactThresholdTokens int64
	// defaultAgentProfile / defaultSubagentProfile are `[agents] default_profile` and
	// `default_subagent_profile` (DD-045, REQ-AGP-007).
	defaultAgentProfile    string
	defaultSubagentProfile string
	// autoContinue / autoContinueMaxHops are `[agents] auto_continue` and
	// `auto_continue_max_hops` (DD-046, REQ-HRN-009).
	autoContinue        bool
	autoContinueMaxHops int
	// skills is the skill store: each turn's catalog and skill_load's reader (T-F1-36).
	skills *skills.Service
	// worktrees is the worktree engine a thread's turns run in (T-F2-03).
	worktrees agentsports.Worktrees
	// agents hosts the threads created with an `agent` (T-F2-07).
	agents agentsports.ExternalAgents
	// profiles resolves declarative multi-agent profiles (DD-038, REQ-AGP-001..005).
	profiles agentdefsports.Registry
	// hooks dispatches declarative lifecycle hooks (DD-039, REQ-HOK-001..006).
	hooks hooksports.Dispatcher
	// harness is the composable Loop 1/2 middleware pipeline and its [harness] profile (T-HRN-06).
	harness        harnessports.Runner
	harnessProfile harnessdomain.Profile
	// configVer exposes local config history, diff, and mediated config_propose_change (REQ-CFG-003).
	configVer toolsports.ConfigManager
	// sandbox executes on-demand and taint-escalated sandboxed commands (REQ-SBX-010..013).
	sandbox toolsports.SandboxRunner
	// targetExec routes agent tools to direct SSH targets (DD-032, REQ-RMT-006).
	targetExec toolsports.TargetExecutor
	// semIndex serves the built-in `semantic_search` tool (DD-040, REQ-IDX-004).
	semIndex toolsports.SemanticSearcher
}

// newRuntime wires the agent runtime (T-F1-13) to the modules it reaches through their ports:
// the thread store, the model router, the tool registry and the context gatherer. It returns
// the registry too, where the MCP client puts its servers' tools (T-F1-17).
func newRuntime(ctx context.Context, d agentDeps) (*agents.Runtime, *registry.Registry, error) {
	st, err := threadstore.New(d.db)
	if err != nil {
		return nil, nil, err
	}
	var rtRef atomic.Pointer[agents.Runtime]
	builtins := builtin.Config{
		Fetch:         builtin.FetchConfig{Egress: d.egress, Redact: d.redact},
		Terminal:      d.terminal,
		Keys:          d.keys,
		Plans:         runtimePlanUpdater{rt: &rtRef},
		Subagents:     runtimeSubagentRunner{rt: &rtRef},
		ConfigVer:     d.configVer,
		Sandbox:       d.sandbox,
		TargetExec:    d.targetExec,
		SemanticIndex: d.semIndex,
		Artifacts:     runtimeArtifactPublisher{rt: &rtRef},
	}
	if d.sessions != nil {
		builtins.Panes = runtimeBoundPaneReader{rt: &rtRef, sessions: d.sessions, blocks: d.blocks}
	}
	// Set only when there is a store: a nil *skills.Service in an interface is not nil.
	var catalog ctxports.SkillCatalog
	if d.skills != nil {
		builtins.Skills, catalog = d.skills, d.skills
	}
	tools, err := registry.New(builtin.All(builtins)...)
	if err != nil {
		return nil, nil, err
	}
	var cfgDir string
	if sp, spErr := config.SettingsPath(); spErr == nil {
		cfgDir = filepath.Dir(sp)
	}
	rt, err := agents.New(ctx, agents.Config{
		Store:            st,
		Models:           routerModels{router: d.gateway.router},
		Tools:            tools,
		Bus:              d.bus,
		Context:          local.New(local.Config{Blocks: blockText{reader: d.blocks}, ConfigDir: cfgDir}),
		WorkspaceContext: storeWorkspaceContextReader{db: d.db},
		NewID:            store.NewID,
		Metrics:          d.metrics,
		Tracer:           d.tracer,
		Logger:           d.logger,
		IsRepo:           isRepo,
		Policy:           d.policy,
		Skills:           catalog,

		Worktrees: d.worktrees,
		Agents:    d.agents,
		Profiles:  d.profiles,
		Hooks:     d.hooks,

		MaxCostMicroUSD: d.maxCost,
		StallLocal:      d.stallLocal,
		StallRemote:     d.stallRemote,

		MaxConcurrentTurns:     d.maxTurns,
		DefaultBudgetTokens:    d.defaultBudgetTokens,
		CompactThresholdTokens: d.compactThresholdTokens,
		DefaultAgentProfile:    d.defaultAgentProfile,
		DefaultSubagentProfile: d.defaultSubagentProfile,
		AutoContinue:           d.autoContinue,
		AutoContinueMaxHops:    d.autoContinueMaxHops,
		Harness:                d.harness,
		HarnessProfile:         d.harnessProfile,
		ProjectRouting: func(cwd string) *llmdomain.ProjectRouting {
			pr, loadErr := config.LoadProjectModels(cwd)
			if loadErr != nil {
				if d.logger != nil {
					d.logger.Warn("project models config invalid; using global routing", "cwd", cwd, "error", loadErr)
				}
				return nil
			}
			return pr
		},
	})
	if err == nil {
		rtRef.Store(rt)
	}
	return rt, tools, err
}

type runtimePlanUpdater struct {
	rt *atomic.Pointer[agents.Runtime]
}

type storeWorkspaceContextReader struct {
	db *store.Store
}

func (r storeWorkspaceContextReader) ListWorkspaceContext(ctx context.Context, workspaceID string) ([]agentsports.WorkspaceContextItem, error) {
	if r.db == nil || workspaceID == "" {
		return nil, nil
	}
	items, err := r.db.ListWorkspaceContext(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]agentsports.WorkspaceContextItem, len(items))
	for i, it := range items {
		out[i] = agentsports.WorkspaceContextItem{
			ID:            it.ID,
			Kind:          it.Kind,
			Path:          it.Path,
			Label:         it.Label,
			MimeType:      it.MimeType,
			Bytes:         it.Bytes,
			WriteApproved: it.WriteApproved,
		}
	}
	return out, nil
}

func (u runtimePlanUpdater) UpdatePlanJSON(ctx context.Context, threadID string, stepsJSON json.RawMessage) error {
	rt := u.rt.Load()
	if rt == nil {
		return errors.New("agents runtime not initialized")
	}
	return rt.UpdatePlanJSON(ctx, threadID, stepsJSON)
}

type runtimeSubagentRunner struct {
	rt *atomic.Pointer[agents.Runtime]
}

func (s runtimeSubagentRunner) DelegateSubagent(ctx context.Context, req toolsports.SubagentRequest) (toolsports.SubagentResult, error) {
	rt := s.rt.Load()
	if rt == nil {
		return toolsports.SubagentResult{}, errors.New("agents runtime not initialized")
	}
	return rt.DelegateSubagent(ctx, req)
}

type runtimeArtifactPublisher struct {
	rt *atomic.Pointer[agents.Runtime]
}

func (p runtimeArtifactPublisher) PublishArtifact(ctx context.Context, req toolsports.PublishArtifactRequest) (toolsports.PublishedArtifact, error) {
	rt := p.rt.Load()
	if rt == nil {
		return toolsports.PublishedArtifact{}, errors.New("agents runtime not initialized")
	}
	art, err := rt.PublishArtifact(ctx, agentsports.PublishArtifactParams{
		ThreadID: req.ThreadID,
		Path:     req.Path,
		Title:    req.Title,
		Kind:     req.Kind,
	})
	if err != nil {
		return toolsports.PublishedArtifact{}, err
	}
	return toolsports.PublishedArtifact{
		ID:          art.ID,
		ThreadID:    art.ThreadID,
		Title:       art.Title,
		Kind:        string(art.Kind),
		MimeType:    art.MimeType,
		Filename:    art.Filename,
		StoragePath: art.StoragePath,
		Bytes:       art.Bytes,
		SHA256:      art.SHA256,
	}, nil
}

type runtimeBoundPaneReader struct {
	rt       *atomic.Pointer[agents.Runtime]
	sessions *sessions.Service
	blocks   *sessions.Reader
}

func (r runtimeBoundPaneReader) ReadBoundPane(ctx context.Context, threadID, paneID string, maxBlocks int) (toolsports.BoundPaneSnapshot, error) {
	rt := r.rt.Load()
	if rt == nil {
		return toolsports.BoundPaneSnapshot{}, errors.New("agents runtime not initialized")
	}
	bound, err := rt.ListBoundPanes(ctx, threadID)
	if err != nil {
		return toolsports.BoundPaneSnapshot{}, err
	}
	targetID := strings.TrimSpace(paneID)
	var matched *int
	for i := range bound {
		if bound[i].PaneID == targetID {
			idx := i
			matched = &idx
			break
		}
	}
	if matched == nil {
		return toolsports.BoundPaneSnapshot{}, fmt.Errorf("%w: pane %q is not bound to this thread", toolsdomain.ErrNotAuthorized, targetID)
	}
	bp := bound[*matched]
	snap := toolsports.BoundPaneSnapshot{
		PaneID:    bp.PaneID,
		TabID:     bp.TabID,
		Title:     bp.Label,
		Cwd:       bp.CWD,
		Role:      bp.Role,
		SessionID: bp.SessionID,
	}
	if bp.SessionID != "" && r.sessions != nil {
		if text, _, _, serr := r.sessions.ScreenText(ctx, bp.SessionID); serr == nil {
			snap.ScreenText = text
		}
	}
	if bp.SessionID != "" && r.blocks != nil && maxBlocks > 0 {
		if page, lerr := r.blocks.List(ctx, sessdomain.BlockFilter{SessionID: bp.SessionID, Limit: maxBlocks}); lerr == nil {
			for _, blk := range page.Items {
				summary := toolsports.PaneBlockSummary{
					ID:       blk.ID,
					Command:  blk.Command,
					ExitCode: blk.ExitCode,
				}
				if _, out, gerr := r.blocks.Get(ctx, blk.ID, bp.SessionID, sessdomain.IncludePlain); gerr == nil {
					summary.Plain = out.Plain
				}
				snap.RecentBlocks = append(snap.RecentBlocks, summary)
			}
		}
	}
	return snap, nil
}

// routerModels is the runtime's model gateway: the router, a thread's model or class.
type routerModels struct {
	router *llmgw.Router
}

func (m routerModels) Stream(ctx context.Context, call agentsports.ModelCall) (iter.Seq2[llmdomain.Event, error], error) {
	return m.router.Stream(ctx, llmgw.Call{
		ThreadID: call.ThreadID, TurnID: call.TurnID, StepIndex: call.StepIndex, Class: call.Class, Model: call.Model, Request: call.Request,
	})
}

func (m routerModels) Window(ctx context.Context, class, model string) int64 {
	return m.router.Window(ctx, class, model)
}

// blockText is the context module's view of the block history, for `@block` attachments.
type blockText struct {
	reader *sessions.Reader
}

func (b blockText) BlockText(ctx context.Context, id string) (ctxdomain.BlockText, error) {
	block, out, err := b.reader.Get(ctx, id, "", sessdomain.IncludePlain)
	if err != nil {
		return ctxdomain.BlockText{}, err
	}
	return ctxdomain.BlockText{ID: block.ID, Command: block.Command, ExitCode: block.ExitCode, Plain: out.Plain}, nil
}

func (m routerModels) Available(ctx context.Context, class, model string) bool {
	return m.router.Available(ctx, class, model)
}

func (m routerModels) Local(ctx context.Context, class, model string) bool {
	return m.router.Local(ctx, class, model)
}

func (m routerModels) SupportsVision(ctx context.Context, class, model string) bool {
	return m.router.SupportsVision(ctx, class, model)
}

func (m routerModels) ResolveProviderRole(ctx context.Context, providerID, role string) string {
	return m.router.ResolveProviderRole(ctx, providerID, role)
}
