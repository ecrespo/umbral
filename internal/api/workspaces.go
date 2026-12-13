package api

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	wsdomain "github.com/ecrespo/umbral/internal/workspaces/domain"
	wsports "github.com/ecrespo/umbral/internal/workspaces/ports"
)

// The workspace tree's wire surface (API Spec §5.4 to §5.6).
//
// Everything here is translation. The rule the module lives under is that it never learns a
// JSON-RPC code: it returns the sentinels in `workspaces/domain`, and `toWire` in
// errors.go turns them into the §5.4 table. What this file adds is the parameter names,
// the field names and the defaults the spec writes down but a Go signature cannot.

// Workspace is API Spec §4's `Workspace`.
type Workspace struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	CWD         string   `json:"cwd"`
	OrderIndex  int      `json:"order_index"`
	RollupState string   `json:"rollup_state"`
	TabIDs      []string `json:"tab_ids"`
	CreatedAt   int64    `json:"created_at"`
	ClosedAt    *int64   `json:"closed_at"`
}

// Tab is API Spec §4's `Tab`.
type Tab struct {
	ID            string `json:"id"`
	WorkspaceID   string `json:"workspace_id"`
	Label         string `json:"label"`
	OrderIndex    int    `json:"order_index"`
	FocusedPaneID string `json:"focused_pane_id"`
	CreatedAt     int64  `json:"created_at"`
	ClosedAt      *int64 `json:"closed_at"`
}

// Pane is API Spec §4's `Pane`.
//
// `attention_state` and `state_source` are on the wire from F0 although nothing reports
// them yet: the field being absent and the field saying `unknown` are different messages,
// and a client written against F0 should not have to change when F1 starts filling them
// (delta `2026-09-pane-attention-state`).
type Pane struct {
	ID          string   `json:"id"`
	TabID       string   `json:"tab_id"`
	WorkspaceID string   `json:"workspace_id"`
	SessionID   *string  `json:"session_id"`
	ThreadID    *string  `json:"thread_id"`
	Label       string   `json:"label"`
	CWD         string   `json:"cwd"`
	Command     []string `json:"command,omitempty"`
	// CommandPending says Umbral has not run Command: a restart and `layout.apply` leave
	// it waiting at the pane's prompt rather than executing it (REQ-TERM-011). Omitted when
	// false, like Command, so its absence reads as "nothing waiting".
	CommandPending bool              `json:"command_pending,omitempty"`
	Env            map[string]string `json:"env,omitempty"`
	Aliases        []string          `json:"aliases"`
	AttentionState string            `json:"attention_state"`
	StateSource    *string           `json:"state_source"`
	Metadata       map[string]any    `json:"metadata"`
	// DetectedAgent is the third-party agent running in the pane, null for none (REQ-XAG-001).
	// It is a label: nothing decides the pane's state from it.
	DetectedAgent *DetectedAgent `json:"detected_agent"`
	// ProgressState and ProgressPercent carry ephemeral OSC 9;4 progress bar state when active
	// (REQ-INT-008, DD-035). Omitted when inactive.
	ProgressState   string `json:"progress_state,omitempty"`
	ProgressPercent *int   `json:"progress_percent,omitempty"`
	// ListeningPorts lists up to 16 sorted local TCP ports owned by the pane's live PTY tree
	// (REQ-RMT-010, DD-036). Omitted when empty.
	ListeningPorts []int  `json:"listening_ports,omitempty"`
	CreatedAt      int64  `json:"created_at"`
	ClosedAt       *int64 `json:"closed_at"`
}

func toWireWorkspace(w wsdomain.Workspace) Workspace {
	ids := w.TabIDs
	if ids == nil {
		ids = []string{}
	}
	return Workspace{
		ID: w.ID, Label: w.Label, CWD: w.CWD, OrderIndex: w.OrderIndex,
		RollupState: string(w.RollupState), TabIDs: ids,
		CreatedAt: w.CreatedAt.UnixMilli(), ClosedAt: millisPtr(w.ClosedAt),
	}
}

func toWireTab(t wsdomain.Tab) Tab {
	return Tab{
		ID: t.ID, WorkspaceID: t.WorkspaceID, Label: t.Label, OrderIndex: t.OrderIndex,
		FocusedPaneID: t.FocusedPaneID,
		CreatedAt:     t.CreatedAt.UnixMilli(), ClosedAt: millisPtr(t.ClosedAt),
	}
}

// Layout and LayoutNode are API Spec §4's `Layout` and its nodes.
//
// They exist here although `wsdomain` already has a JSON codec for the same tree, and the
// duplication is deliberate. Data Model §2.4b puts the portable tree in `tabs.layout_json`,
// which makes the domain codec a *storage* format the spec asks for; putting the same
// struct on the wire would make `internal/api` stop being the only package that knows the
// wire format (Tech Design line 340). It also fixes something visible: the stored form
// omits empty fields to keep the column small, and a client reading §4 expects
// `focused_pane_id` and `root` to be present — as null — on a tab whose last pane closed.
type Layout struct {
	WorkspaceID   string      `json:"workspace_id"`
	TabID         string      `json:"tab_id"`
	FocusedPaneID string      `json:"focused_pane_id"`
	Root          *LayoutNode `json:"root"`
}

// LayoutNode is one position in the tree: a pane or a split of two children.
type LayoutNode struct {
	Type string `json:"type"`

	PaneID  string            `json:"pane_id,omitempty"`
	Label   string            `json:"label,omitempty"`
	CWD     string            `json:"cwd,omitempty"`
	Command []string          `json:"command,omitempty"`
	Env     map[string]string `json:"env,omitempty"`

	Direction string      `json:"direction,omitempty"`
	Ratio     float64     `json:"ratio,omitempty"`
	First     *LayoutNode `json:"first,omitempty"`
	Second    *LayoutNode `json:"second,omitempty"`
}

func toWireLayout(l wsdomain.Layout) Layout {
	return Layout{
		WorkspaceID: l.WorkspaceID, TabID: l.TabID,
		FocusedPaneID: l.FocusedPaneID, Root: toWireNode(l.Root),
	}
}

func toWireNode(n *wsdomain.Node) *LayoutNode {
	if n == nil {
		return nil
	}
	return &LayoutNode{
		Type: string(n.Type), PaneID: n.PaneID, Label: n.Label, CWD: n.CWD,
		Command: n.Command, Env: n.Env,
		Direction: string(n.Direction), Ratio: n.Ratio,
		First: toWireNode(n.First), Second: toWireNode(n.Second),
	}
}

// DetectedAgent is API Spec §4's `Pane.detected_agent`.
type DetectedAgent struct {
	Name        string `json:"name"`
	StateSource string `json:"state_source"`
}

func toWireDetectedAgent(a *wsdomain.DetectedAgent) *DetectedAgent {
	if a == nil {
		return nil
	}
	return &DetectedAgent{Name: a.Name, StateSource: a.StateSource}
}

func toWirePane(p wsdomain.Pane) Pane {
	aliases := p.Aliases
	if aliases == nil {
		aliases = []string{}
	}
	var progressState string
	var progressPct *int
	if p.ProgressState != "" && p.ProgressState != "none" {
		progressState = p.ProgressState
		if p.ProgressState != "indeterminate" {
			pct := p.ProgressPercent
			progressPct = &pct
		}
	}
	return Pane{
		ID: p.ID, TabID: p.TabID, WorkspaceID: p.WorkspaceID,
		SessionID: emptyAsNull(p.SessionID), ThreadID: emptyAsNull(p.ThreadID),
		Label: p.Label, CWD: p.CWD, Command: p.Command, CommandPending: p.CommandPending, Env: p.Env,
		Aliases: aliases, AttentionState: string(p.AttentionState),
		StateSource: emptyAsNull(p.StateSource), Metadata: toWireMetadata(p.Metadata),
		DetectedAgent:   toWireDetectedAgent(p.DetectedAgent),
		ProgressState:   progressState,
		ProgressPercent: progressPct,
		ListeningPorts:  p.ListeningPorts,
		CreatedAt:       p.CreatedAt.UnixMilli(), ClosedAt: millisPtr(p.ClosedAt),
	}
}

// millisPtr renders a nullable timestamp as UTC epoch milliseconds (Art. 6), keeping the
// key present so a client can tell "still open" from "closed at an unknown time".
func millisPtr(t *time.Time) *int64 {
	if t == nil {
		return nil
	}
	ms := t.UnixMilli()
	return &ms
}

// emptyAsNull renders an absent string as JSON null rather than "". API Spec §4 types these
// fields as `string | null`, and a client told a pane's session is the empty string would
// have to know that means "none".
func emptyAsNull(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// tree returns the workspaces port or the error a daemon without one owes its client.
func (c *conn) tree() (wsports.Workspaces, error) {
	if c.server.cfg.Workspaces == nil {
		return nil, fmt.Errorf("%w: the workspace tree is not wired in", ErrNotImplemented)
	}
	return c.server.cfg.Workspaces, nil
}

// decode unmarshals parameters, turning a malformed object into the validation error the
// §5.4 table expects rather than a decoder error nobody can act on.
func decode(raw json.RawMessage, into any, method string) error {
	if len(raw) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, into); err != nil {
		return ValidationError(method + " parameters are not an object")
	}
	return nil
}

// --- workspace.* -----------------------------------------------------------------

type createWorkspaceParams struct {
	CWD      string `json:"cwd"`
	Label    string `json:"label" api:"optional"`
	TabLabel string `json:"tab_label" api:"optional"`
	Focus    *bool  `json:"focus"`
}

func handleWorkspaceCreate(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params createWorkspaceParams
	if err := decode(raw, &params, "workspace.create"); err != nil {
		return nil, err
	}
	if err := secdomain.ValidateEnvAndCWD(nil, params.CWD); err != nil {
		return nil, ValidationError(err.Error(), ErrorField{Field: "cwd", Issue: issueUnsafe})
	}

	result, err := tree.CreateWorkspace(ctx, wsdomain.CreateWorkspaceParams{
		CWD: params.CWD, Label: params.Label, TabLabel: params.TabLabel,
		// `focus?: true` in §5.4 means the default is true, which a bare bool cannot say.
		Focus: optionalBool(params.Focus, true),
	})
	if err != nil {
		return nil, err
	}
	return workspaceCreateResult{
		Workspace: toWireWorkspace(result.Workspace),
		Tab:       toWireTab(result.Tab),
		RootPane:  toWirePane(result.RootPane),
	}, nil
}

// optionalBool applies the default an omitted `focus?: true` implies.
func optionalBool(v *bool, fallback bool) bool {
	if v == nil {
		return fallback
	}
	return *v
}

func handleWorkspaceList(ctx context.Context, c *conn, _ json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	workspaces, err := tree.ListWorkspaces(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]Workspace, 0, len(workspaces))
	for _, w := range workspaces {
		items = append(items, toWireWorkspace(w))
	}
	return workspaceListResult{Items: items}, nil
}

// One struct per method, rather than one per namespace.
//
// These were three shared structs until T-F0-17, and `api.schema` is what made the cost
// visible: a published shape for `workspace.close` that listed `label`, and one for
// `tab.create` that listed `tab_id`, would be telling clients about members the method does
// not read. Decoding tolerated the extra fields; the contract could not.

// workspaceIDParams is `workspace.focus` and `tab.list`: a workspace and nothing else.
type workspaceIDParams struct {
	WorkspaceID string `json:"workspace_id"`
}

// workspaceRenameParams is §5.4's `rename`.
type workspaceRenameParams struct {
	WorkspaceID string `json:"workspace_id"`
	Label       string `json:"label"`
}

// workspaceCloseParams is §5.4's `close`. `close_panes` defaults to true, which is why it
// is a pointer: absent and false are different answers.
type workspaceCloseParams struct {
	WorkspaceID string `json:"workspace_id"`
	ClosePanes  *bool  `json:"close_panes"`
}

func handleWorkspaceFocus(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params workspaceIDParams
	if err := decode(raw, &params, "workspace.focus"); err != nil {
		return nil, err
	}
	workspace, err := tree.FocusWorkspace(ctx, params.WorkspaceID)
	if err != nil {
		return nil, err
	}
	return workspaceResult{Workspace: toWireWorkspace(workspace)}, nil
}

func handleWorkspaceRename(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params workspaceRenameParams
	if err := decode(raw, &params, "workspace.rename"); err != nil {
		return nil, err
	}
	workspace, err := tree.RenameWorkspace(ctx, params.WorkspaceID, params.Label)
	if err != nil {
		return nil, err
	}
	return workspaceResult{Workspace: toWireWorkspace(workspace)}, nil
}

func handleWorkspaceClose(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params workspaceCloseParams
	if err := decode(raw, &params, "workspace.close"); err != nil {
		return nil, err
	}
	// §5.4: `close_panes?: true`. Leaving the terminals running is the deliberate choice,
	// not the default.
	if err := tree.CloseWorkspace(ctx, params.WorkspaceID, optionalBool(params.ClosePanes, true)); err != nil {
		return nil, err
	}
	return closedResult{Closed: true}, nil
}

// --- tab.* -------------------------------------------------------------------------

// tabCreateParams is §5.5's `create`.
type tabCreateParams struct {
	WorkspaceID string `json:"workspace_id"`
	Label       string `json:"label" api:"optional"`
	Focus       *bool  `json:"focus"`
}

// tabParams is `tab.focus`, `tab.close` and `pane.list`: a tab and nothing else.
type tabParams struct {
	TabID string `json:"tab_id"`
}

// tabRenameParams is §5.5's `rename`.
type tabRenameParams struct {
	TabID string `json:"tab_id"`
	Label string `json:"label"`
}

func handleTabCreate(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params tabCreateParams
	if err := decode(raw, &params, "tab.create"); err != nil {
		return nil, err
	}
	tab, pane, err := tree.CreateTab(ctx, params.WorkspaceID, params.Label,
		optionalBool(params.Focus, true))
	if err != nil {
		return nil, err
	}
	return tabCreateResult{Tab: toWireTab(tab), RootPane: toWirePane(pane)}, nil
}

func handleTabList(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params workspaceIDParams
	if err := decode(raw, &params, "tab.list"); err != nil {
		return nil, err
	}
	tabs, err := tree.ListTabs(ctx, params.WorkspaceID)
	if err != nil {
		return nil, err
	}
	items := make([]Tab, 0, len(tabs))
	for _, t := range tabs {
		items = append(items, toWireTab(t))
	}
	return tabListResult{Items: items}, nil
}

func handleTabFocus(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params tabParams
	if err := decode(raw, &params, "tab.focus"); err != nil {
		return nil, err
	}
	tab, err := tree.FocusTab(ctx, params.TabID)
	if err != nil {
		return nil, err
	}
	return tabResult{Tab: toWireTab(tab)}, nil
}

func handleTabRename(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params tabRenameParams
	if err := decode(raw, &params, "tab.rename"); err != nil {
		return nil, err
	}
	tab, err := tree.RenameTab(ctx, params.TabID, params.Label)
	if err != nil {
		return nil, err
	}
	return tabResult{Tab: toWireTab(tab)}, nil
}

func handleTabClose(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params tabParams
	if err := decode(raw, &params, "tab.close"); err != nil {
		return nil, err
	}
	if err := tree.CloseTab(ctx, params.TabID); err != nil {
		return nil, err
	}
	return closedResult{Closed: true}, nil
}

// --- pane.* ------------------------------------------------------------------------

type splitParams struct {
	PaneID    string            `json:"pane_id"`
	Direction string            `json:"direction"`
	Ratio     float64           `json:"ratio" api:"optional"`
	CWD       string            `json:"cwd" api:"optional"`
	Command   []string          `json:"command" api:"optional"`
	Env       map[string]string `json:"env" api:"optional"`
	Focus     *bool             `json:"focus"`
}

func handlePaneSplit(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params splitParams
	if err := decode(raw, &params, "pane.split"); err != nil {
		return nil, err
	}
	if err := secdomain.ValidateEnvAndCWD(params.Env, params.CWD); err != nil {
		return nil, ValidationError(err.Error(), ErrorField{Field: "env", Issue: issueUnsafe})
	}
	if err := secdomain.ValidateArgv(params.Command); err != nil {
		return nil, ValidationError(err.Error(), ErrorField{Field: fieldCommand, Issue: issueUnsafe})
	}
	pane, layout, err := tree.SplitPane(ctx, wsdomain.SplitParams{
		PaneID: params.PaneID, Direction: wsdomain.SplitDirection(params.Direction),
		Ratio: params.Ratio, CWD: params.CWD, Command: params.Command, Env: params.Env,
		Focus: optionalBool(params.Focus, true),
	})
	if err != nil {
		return nil, err
	}
	return paneSplitResult{Pane: toWirePane(pane), Layout: toWireLayout(layout)}, nil
}

type paneResizeParams struct {
	PaneID string  `json:"pane_id"`
	Ratio  float64 `json:"ratio"`
}

type paneResizeResult struct {
	Layout Layout `json:"layout"`
}

func handlePaneResize(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params paneResizeParams
	if err := decode(raw, &params, "pane.resize"); err != nil {
		return nil, err
	}
	layout, err := tree.ResizePane(ctx, params.PaneID, params.Ratio)
	if err != nil {
		return nil, err
	}
	return paneResizeResult{Layout: toWireLayout(layout)}, nil
}

// paneParams is `pane.get`, `pane.focus` and `pane.close`.
type paneParams struct {
	PaneID string `json:"pane_id"`
}

// paneRenameParams is §5.6's `rename`.
type paneRenameParams struct {
	PaneID string `json:"pane_id"`
	Label  string `json:"label"`
}

func handlePaneList(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params tabParams
	if err := decode(raw, &params, "pane.list"); err != nil {
		return nil, err
	}
	panes, err := tree.ListPanes(ctx, params.TabID)
	if err != nil {
		return nil, err
	}
	items := make([]Pane, 0, len(panes))
	for _, p := range panes {
		items = append(items, toWirePane(p))
	}
	return paneListResult{Items: items}, nil
}

func handlePaneGet(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params paneParams
	if err := decode(raw, &params, "pane.get"); err != nil {
		return nil, err
	}
	pane, err := tree.GetPane(ctx, params.PaneID)
	if err != nil {
		return nil, err
	}
	return paneResult{Pane: toWirePane(pane)}, nil
}

func handlePaneFocus(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params paneParams
	if err := decode(raw, &params, "pane.focus"); err != nil {
		return nil, err
	}
	pane, err := tree.FocusPane(ctx, params.PaneID)
	if err != nil {
		return nil, err
	}
	return paneResult{Pane: toWirePane(pane)}, nil
}

func handlePaneRename(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params paneRenameParams
	if err := decode(raw, &params, "pane.rename"); err != nil {
		return nil, err
	}
	pane, err := tree.RenamePane(ctx, params.PaneID, params.Label)
	if err != nil {
		return nil, err
	}
	return paneResult{Pane: toWirePane(pane)}, nil
}

type moveParams struct {
	PaneID      string `json:"pane_id"`
	Destination struct {
		Type        string `json:"type"`
		TabID       string `json:"tab_id"`
		WorkspaceID string `json:"workspace_id"`
		Label       string `json:"label"`
	} `json:"destination"`
}

func handlePaneMove(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params moveParams
	if err := decode(raw, &params, "pane.move"); err != nil {
		return nil, err
	}
	moved, err := tree.MovePane(ctx, wsdomain.MoveParams{
		PaneID: params.PaneID,
		Destination: wsdomain.MoveDestination{
			Type:        wsdomain.MoveDestinationType(params.Destination.Type),
			TabID:       params.Destination.TabID,
			WorkspaceID: params.Destination.WorkspaceID,
			Label:       params.Destination.Label,
		},
	})
	if err != nil {
		return nil, err
	}
	return paneMoveResult{
		Pane:                toWirePane(moved.Pane),
		PreviousPaneID:      moved.PreviousPaneID,
		PreviousWorkspaceID: moved.PreviousWorkspaceID,
		Layout:              toWireLayout(moved.Layout),
	}, nil
}

func handlePaneClose(ctx context.Context, c *conn, raw json.RawMessage) (any, error) {
	tree, err := c.tree()
	if err != nil {
		return nil, err
	}
	var params paneParams
	if err := decode(raw, &params, "pane.close"); err != nil {
		return nil, err
	}
	if err := tree.ClosePane(ctx, params.PaneID); err != nil {
		return nil, err
	}
	return closedResult{Closed: true}, nil
}
