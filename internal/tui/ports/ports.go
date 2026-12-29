// Package ports is what the TUI model renders from. The implementation lives in
// `internal/tui/adapters/`, and `cmd/umbral-code` is the only place that picks one.
package ports

import (
	"context"
	"errors"

	sessdomain "github.com/ecrespo/umbral/internal/sessions/domain"
)

// Screen is one session's VT state as the client sees it.
//
// The client keeps its own, because DD-001 sends it bytes rather than cells: the daemon's
// emulator is authoritative for snapshots and for the block history, and this one exists
// only to turn the stream into something that can be drawn inside a pane. They are the
// same implementation on purpose — two emulators reading one byte stream are two chances
// to disagree about what the user is looking at.
type Screen interface {
	// Write feeds it the bytes of a snapshot or of a `session.output` notification. The
	// two are the same kind of thing: replayable VT (REQ-TERM-004).
	Write(p []byte) (int, error)
	// Resize changes the screen's dimensions. The caller is responsible for telling the
	// daemon too, through `session.resize`: this only changes what the client draws.
	Resize(size sessdomain.Size) error
	// Lines renders the visible screen, one string per row, top to bottom. Exactly
	// `size.Rows` entries, so a caller can place them without counting.
	Lines() ([]string, error)
	// Cursor reports the cursor's cell.
	Cursor() (x, y uint16, err error)
	// AtPrompt reports whether the cursor sits at a shell prompt or its input, as the
	// OSC 133 markers say; false on the alternate screen and when no marker was seen.
	AtPrompt() (bool, error)
	// Reset empties the screen and its scrollback, leaving it as a newly created one of
	// the same size.
	//
	// It exists because a snapshot's replay contract is precise: feeding it to an *empty*
	// emulator of the same size reproduces the daemon's screen. Writing one into a screen
	// that already holds the session's history would layer the fresh rows over stale
	// ones, which is what re-attaching after a dropped subscription would otherwise do.
	Reset() error
	// Close releases it.
	Close() error
}

// ScrollableScreen is an optional Screen capability backed by libghostty's scrollback
// viewport (`ScrollViewportDelta` / `ScrollViewportBottom`, REQ-TUI-014).
type ScrollableScreen interface {
	ScrollViewport(delta int)
	ScrollBottom()
	ScrollOffset() int
}

// ScreenFactory builds a screen of a given size. `cmd/umbral-code` supplies it, so the
// model never names an implementation and the tests can hand it a fake.
type ScreenFactory func(size sessdomain.Size) (Screen, error)

// Daemon is what the TUI needs from `umbrald`. It is a narrow view of the JSON-RPC
// surface, not a mirror of it: the model calls these and nothing else, so a fake in a test
// is a few methods rather than a socket.
//
// Every method is the client's, so every one can fail because the daemon went away. The
// model treats that as a disconnection to recover from rather than as a fatal error.
type Daemon interface {
	// CreateSession starts a shell and returns it.
	CreateSession(ctx context.Context, size sessdomain.Size) (sessdomain.Session, error)
	// Subscribe attaches to a session and returns the screen as it stands, as replayable
	// VT, plus the sequence number that snapshot is current as of (REQ-TERM-004). Output
	// after it arrives as notifications.
	Subscribe(ctx context.Context, sessionID string) (snapshot []byte, seq uint64, err error)
	// Input sends keystrokes to a session.
	Input(ctx context.Context, sessionID string, data []byte) error
	// Resize tells the daemon a session's pane changed size (REQ-TERM-007).
	Resize(ctx context.Context, sessionID string, size sessdomain.Size) error
	// Blocks lists a session's blocks, newest first.
	Blocks(ctx context.Context, sessionID string, limit int) ([]sessdomain.Block, error)

	// CreateThread starts an agent thread working in cwd, in the default mode, belonging to
	// workspaceID, or to none when it is "" (`thread.create`, REQ-ORC-003).
	CreateThread(ctx context.Context, cwd, workspaceID string) (threadID string, err error)
	// Threads lists the threads that are not ephemeral, of every workspace, with the
	// workspace the daemon has focused (`session.snapshot`): the panel shows the focused
	// workspace's (REQ-ORC-003).
	Threads(ctx context.Context) (ThreadList, error)
	// Send sends a message to a thread, with its attachments (`thread.send`). The adapter
	// gives every call a fresh client_msg_id (REQ-AGT-015); the panel never retries a send,
	// so there is no second call that would need the first one's.
	Send(ctx context.Context, threadID, text string, attachments []Attachment) (turnID string, err error)
	// Respond answers an approval: decision `approve` or `deny`, scope `once`, `thread` or
	// `always` (`approval.respond`).
	Respond(ctx context.Context, approvalID, decision, scope string) error
	// Cancel stops a thread's running turn (`thread.cancel`). stopped is false when there
	// was no turn to stop: the daemon answered `stopped_at: null`.
	Cancel(ctx context.Context, threadID string) (stopped bool, err error)
	// Focus tells the daemon this client views threadID, or no thread when it is ""
	// (`thread.focus`, REQ-AGT-016).
	Focus(ctx context.Context, threadID string) error
	// Approvals lists the approvals still pending, of every thread, oldest first
	// (`approval.list`).
	Approvals(ctx context.Context) ([]Approval, error)
	// McpServers lists the configured MCP servers with their live state (`mcp.server.list`),
	// and Skills the installed skills (`skill.list`). A daemon without that module answers an
	// empty list, not an error: having no MCP client or skill store is a configuration.
	McpServers(ctx context.Context) ([]McpServer, error)
	Skills(ctx context.Context) ([]Skill, error)
	// McpTools is a server's live tool listing with its digest (`mcp.server.tools`), and
	// TrustMcp trusts the server pinned to digest (`mcp.server.trust`, REQ-SEC-006). A digest
	// that is no longer the server's, or a server no longer connected, is ErrMcpToolsChanged.
	McpTools(ctx context.Context, name string) (McpListing, error)
	TrustMcp(ctx context.Context, name, digest string) error
	// PluginKeys is every installed plugin's key bindings with the argv each runs
	// (`plugin.list`, delta `2026-10-plugins`); a daemon without plugins answers none.
	PluginKeys(ctx context.Context) ([]PluginKey, error)
	// TakeOver gives the user a thread's terminal and returns its session
	// (`thread.take_over`, REQ-FTU-002); HandBack gives it back to the agent
	// (`thread.hand_back`).
	TakeOver(ctx context.Context, threadID string) (sessionID string, err error)
	HandBack(ctx context.Context, threadID string) error
	// Provider authentication and config reload (REQ-TUI-005).
	AuthStatus(ctx context.Context) ([]ProviderAuth, error)
	SetProviderKey(ctx context.Context, providerID, secret string) error
	DeleteProviderKey(ctx context.Context, providerID string) error
	StartOAuth(ctx context.Context, providerID string) (OAuthFlow, error)
	OAuthStatus(ctx context.Context, flowID string) (OAuthFlow, error)
	CancelOAuth(ctx context.Context, flowID string) error
	LogoutProvider(ctx context.Context, providerID string) error
	TestProvider(ctx context.Context, providerID string) (ProviderTestResult, error)
	ReloadConfig(ctx context.Context) error
	// Local trace inspection and annotation (REQ-TRC-002).
	TraceList(ctx context.Context, limit int) ([]TraceTurn, error)
	TraceGet(ctx context.Context, traceID string) (TraceDetail, error)
	TraceAnnotate(ctx context.Context, traceID, label string, score *float64, comment string) (TraceAnnotation, error)
	// Events is closed when the connection ends; the model then shows a disconnected
	// state instead of a frozen screen.
	Events() <-chan Event
}

// ErrApprovalGone is Respond's error for an approval that was already decided or has
// expired (`CONFLICT`, `NOT_FOUND`): there is nothing left to answer.
var ErrApprovalGone = errors.New("the approval was already decided or has expired")

// ErrMcpToolsChanged is TrustMcp's error when the server's tools are no longer the ones
// shown (`CONFLICT`): nothing was trusted, and the listing is to be shown again.
var ErrMcpToolsChanged = errors.New("the server's tools changed since they were shown")

// Attachment is one of thread.send's attachments: kind `file`, `dir` or `block`, and the
// path or block id it names (REQ-CTX-002).
type Attachment struct {
	Kind string
	Ref  string
}

// Approval is a tool call waiting for the user (API §4's Approval, the fields the panel
// shows).
type Approval struct {
	ID       string
	ThreadID string
	Tool     string
	Risk     string
	Reason   string
	Summary  string
	Diff     string
}

// ThreadList is the daemon's threads and its focused workspace, "" when none is focused.
// Seq is the snapshot's envelope `seq` (API §5.3): listings are asked for concurrently, and
// one older than the last applied is stale.
type ThreadList struct {
	Seq         uint64
	WorkspaceID string
	Threads     []Thread
}

// ProviderAuth is one configured provider's live authentication state (`auth.status`, REQ-TUI-005).
type ProviderAuth struct {
	ProviderID    string
	Type          string
	Kind          string
	KeyringPath   string
	Authenticated bool
	ExpiresAtMs   int64
	HasRefresh    bool
	Reason        string
}

// ModelInfo is one discovered model entry returned by `model.list` (API Spec §5.26).
type ModelInfo struct {
	ID            string
	Provider      string
	Local         bool
	Health        string
	Reason        string
	ContextWindow int64
}

// ModelSelector is an optional Daemon capability for listing discovered models, inspecting
// the default routed model, and selecting a provider/model for the active or next thread
// (`model.list`, `model.route`, `thread.create`, `thread.update`, REQ-AGT-010, REQ-LLM-002).
type ModelSelector interface {
	Models(ctx context.Context, refresh bool) ([]ModelInfo, error)
	DefaultModel(ctx context.Context) (string, error)
	CreateThreadWithModel(ctx context.Context, cwd, workspaceID, model string) (string, error)
	SetThreadModel(ctx context.Context, threadID, model string) error
}

// SessionCWDCreator is an optional Daemon capability for creating shell sessions in an
// explicit working directory (`session.create` with `cwd`, API Spec §5.9, REQ-TUI-014).
type SessionCWDCreator interface {
	CreateSessionInCWD(ctx context.Context, size sessdomain.Size, cwd string) (sessdomain.Session, error)
}

// BlockGetter is an optional Daemon capability for fetching the plain text output of a
// recorded command block (`block.get`, API Spec §5.16, REQ-TUI-014).
type BlockGetter interface {
	BlockOutput(ctx context.Context, blockID string) (string, error)
}

// ThreadModeController is an optional Daemon capability for creating threads with a specific
// permission mode (`ask`, `normal`, `auto-edit`) and switching mode live (`thread.update`).
type ThreadModeController interface {
	CreateThreadWithOptions(ctx context.Context, cwd, workspaceID, model, mode string) (string, error)
	SetThreadMode(ctx context.Context, threadID, mode string) error
}

// PatternApprovalResponder is an optional Daemon capability for answering an approval with
// a daemon-validated safe command prefix pattern (`approval.respond` `pattern`, API §5.25).
type PatternApprovalResponder interface {
	RespondWithPattern(ctx context.Context, approvalID, decision, scope, pattern string) error
}

// ThreadBudgetController is an optional Daemon capability for extending a thread's token budget
// (`thread.update` `budget_tokens`) or forking into a fresh budget (`thread.fork`).
type ThreadBudgetController interface {
	SetThreadBudget(ctx context.Context, threadID string, budgetTokens int64) error
	ForkThread(ctx context.Context, threadID string) (string, error)
}

// ProjectModelsView describes the active per-project model routing override returned by
// `config.project.get` / `config.project.update` (API §5.67, DD-047, REQ-CFG-008).
type ProjectModelsView struct {
	Root                   string
	SourcePath             string
	HasOverride            bool
	Policy                 string
	Offline                *bool
	MaxCostUSDPerThread    *float64
	Classes                map[string][]string
	Roles                  map[string]map[string]string
	DefaultModel           string
	DefaultProfile         string
	DefaultSubagentProfile string
	EffectiveModel         string
}

// ProjectModelsUpdate carries optional fields for `config.project.update` (API §5.67).
type ProjectModelsUpdate struct {
	CWD          string
	Scope        string
	Policy       *string
	DefaultModel *string
	Classes      map[string][]string
	Reset        bool
}

// ProjectModelsClient is an optional Daemon capability for reading and writing per-project
// `.umbral/models(.local).toml` routing overrides (DD-047, REQ-CFG-008).
type ProjectModelsClient interface {
	ProjectModelsGet(ctx context.Context, cwd string) (ProjectModelsView, error)
	ProjectModelsUpdate(ctx context.Context, req ProjectModelsUpdate) (ProjectModelsView, error)
}

// OAuthFlow is the live state of a daemon-owned OAuth 2.0 login flow (`auth.oauth.*`).
type OAuthFlow struct {
	FlowID          string
	ProviderID      string
	Flow            string
	State           string
	AuthURL         string
	VerificationURI string
	UserCode        string
	ExpiresAtMs     int64
	Error           string
}

// ProviderTestResult is the result of probing a provider via `provider.test`.
type ProviderTestResult struct {
	ProviderID  string
	OK          bool
	ModelsCount int
	LatencyMs   int64
	Error       string
}

// PlanStep is one structured item in a thread's persisted plan checklist (REQ-HRN-006).
type PlanStep struct {
	ID     string
	Title  string
	Status string
	Notes  string
}

// Thread is a thread as the panel lists it (API §4's Thread): WorkspaceID and WorktreeID are
// "" for none. Agent is the hosted ACP agent's name, "" for Umbral's own (REQ-ACP-001), and
// EgressVisibility `observed`, `unobserved` or `confined` (REQ-ACP-007).
type Thread struct {
	ID          string
	Title       string
	CWD         string
	WorkspaceID string
	WorktreeID  string
	// ParentThreadID links a subagent or forked child thread to its parent (REQ-HRN-007/008).
	ParentThreadID string
	// Plan holds the thread's persisted checklist steps (REQ-HRN-006).
	Plan []PlanStep
	// Attention is `attention_state`; State is the thread's `state`.
	Attention        string
	State            string
	Mode             string
	BudgetTokens     int64
	TokensUsed       int64
	Queued           bool
	Agent            string
	EgressVisibility string
	// Sandbox is `confined` or `unconfined` for a hosted thread, "" for Umbral's own and for
	// a daemon that does not say (REQ-SBX-003).
	Sandbox string
}

// McpServer is an MCP server as the panel shows it (API §4's McpServer): LastError is ""
// when there is none.
type McpServer struct {
	Name      string
	Transport string
	Trust     string
	State     string
	LastError string
	Tools     []string
	// Held are the tools listed and not offered until the user trusts the server
	// (`held`, REQ-SEC-006).
	Held []string
}

// McpAddParams configures a new MCP server registered via `mcp.server.add` (API §5.27).
type McpAddParams struct {
	Name      string
	Transport string // "stdio" or "streamable-http"
	Command   string
	Args      []string
	URL       string
}

// McpListing is what `mcp.server.tools` answers: the digest a trust is pinned to and every
// tool, its input schema as the JSON text the server sent.
type McpListing struct {
	Name   string
	Digest string
	Tools  []McpTool
}

// McpTool is one tool of a listing: everything the digest covers, as the model would read it.
type McpTool struct {
	Name        string
	Description string
	InputSchema string
}

// Skill is an installed skill as the panel shows it (API §4's Skill).
type Skill struct {
	Name        string
	Description string
	Version     string
	Origin      string
	SHA256      string
	Enabled     bool
}

// SkillManifest is what `skill.inspect` returns before `skill.install` (API §5.42).
type SkillManifest struct {
	Name        string
	Description string
	Version     string
	Files       []string
	SizeBytes   int64
	SHA256      string
}

// ExtensionsManager is an optional Daemon capability for managing MCP servers and skills
// directly from the TUI (`alt+e`, REQ-MCP-001, REQ-SKL-001, REQ-TUI-004).
type ExtensionsManager interface {
	AddMcpServer(ctx context.Context, p McpAddParams) error
	RemoveMcpServer(ctx context.Context, name string) error
	InspectSkill(ctx context.Context, path string) (SkillManifest, error)
	InstallSkill(ctx context.Context, path, expectedSHA256 string, replace bool) error
	SetSkillEnabled(ctx context.Context, name string, enabled bool) error
	RemoveSkill(ctx context.Context, name string) error
}

// ThreadMessage is one persisted message returned by `thread.get` (`include_messages: true`,
// API Spec §5.23).
type ThreadMessage struct {
	ID        string
	Role      string
	Content   string
	CreatedAt int64
}

// SessionResumer is an optional Daemon capability for re-attaching to live shell sessions
// (`--resume` / `--session`, API §5.10) and loading persisted thread transcripts (`thread.get`,
// API §5.23).
type SessionResumer interface {
	ListSessions(ctx context.Context) ([]sessdomain.Session, error)
	ThreadMessages(ctx context.Context, threadID string, limit int) ([]ThreadMessage, error)
}

// PluginKey is a plugin's key binding: Key, as Bubble Tea names it, types Argv at the focused
// pane's prompt.
type PluginKey struct {
	Key, Plugin, Command string
	Argv                 []string
}

// EventKind says what an Event carries.
type EventKind int

// The events the TUI reacts to. Everything else the daemon publishes is ignored rather
// than an error: API Spec §9 makes new notifications an additive change, and a client that
// failed on one it did not know would break on every daemon upgrade.
const (
	// EventOutput is a chunk of a session's output (`session.output`).
	EventOutput EventKind = iota
	// EventBlockClosed is a command that finished (`block.closed`), which is when the
	// block list changes.
	EventBlockClosed
	// EventSessionExited is a shell that ended (`session.exited`).
	EventSessionExited
	// EventUnsubscribed is one subscription dropped for falling behind
	// (`session.unsubscribed`, API Spec §6 and §8). The connection is still up and the
	// recovery is to subscribe again, which brings a fresh snapshot; it is not a
	// disconnection.
	EventUnsubscribed
	// EventDisconnected is the stream ending. Err says why.
	EventDisconnected
	// EventReconnecting is the daemon closing the stream while this client dials it again, as
	// on a live handoff (REQ-HND-001); Err says why it closed. EventReconnected is the new
	// connection: every subscription and the thread list are gone with the old one, and the
	// model attaches again from fresh snapshots.
	EventReconnecting
	EventReconnected
	// EventThreadDelta is a chunk of a thread's answer (`thread.delta`); Reasoning marks
	// the model's thinking rather than its answer.
	EventThreadDelta
	// EventToolCall is a tool call's status change (`thread.tool_call`).
	EventToolCall
	// EventApprovalRequested is a turn paused on the user (`approval.requested`).
	EventApprovalRequested
	// EventTurnFinished is a turn's end (`thread.turn_finished`).
	EventTurnFinished
	// EventThreadUpdated reports live mid-turn thread metadata updates including cumulative
	// token usage (`thread.updated`, API §6).
	EventThreadUpdated
	// EventThreadAutoContinued reports autonomous context continuation (Auto-Fork) from a
	// parent thread into a fresh child thread (`thread.auto_continued`, DD-046, REQ-HRN-009).
	EventThreadAutoContinued
	// EventNotification is a notification for the user (`notification.posted`, API Spec
	// §5.35): Title, Text as its body, and Sound.
	EventNotification
	// EventMcpServerState is an MCP server's state change (`mcp.server_state`), and
	// EventSkillChanged a skill installed, replaced, enabled, disabled or removed
	// (`skill.changed`). Both carry nothing: the panel lists again, which the daemon answers
	// from what it stored before it published (DD-007).
	EventMcpServerState
	EventSkillChanged
	// EventPluginChanged is a plugin installed or removed (`plugin.changed`): the TUI lists
	// its key bindings again.
	EventPluginChanged
	// EventAttentionChanged is a thread's attention state changing
	// (`thread.attention_changed`), and EventWorkspaceFocused the daemon's focused workspace
	// changing (`workspace.focused`, or `workspace.closed`, which can move it). The panel
	// lists its threads again on either.
	EventAttentionChanged
	EventWorkspaceFocused
	// EventWorkspaceContextChanged reports `workspace.context_changed` (REQ-WS-009, REQ-TUI-006).
	EventWorkspaceContextChanged
	// EventBlockSuggestion is a local model's one line for a failed block
	// (`block.suggestion`, REQ-AAI-001): BlockID and SessionID, and Text.
	EventBlockSuggestion
	// EventRemoteState is a remote host's link changing (`remote.state_changed`,
	// REQ-RMT-002): Host and Status, its state. Panes of a host that comes back are attached
	// again.
	EventRemoteState
	// EventPlanUpdated is a thread's structured plan checklist updating (`thread.plan_updated`,
	// REQ-HRN-006).
	EventPlanUpdated
	// EventContextCompacted reports automatic or on-demand context compaction
	// (`context.compacted`, API §6, REQ-CTX-004).
	EventContextCompacted
	// EventPaneUpdated reports live pane updates including OSC 9;4 progress and OSC 7501 state
	// (`pane.updated`, API §6, REQ-INT-007, REQ-INT-008, REQ-TUI-011).
	EventPaneUpdated
	// EventPaneStateChanged reports a pane's effective attention state change
	// (`pane.state_changed`, API §6, REQ-INT-007, REQ-TUI-011).
	EventPaneStateChanged
)

// Event is one thing that happened, flattened so the model does not decode JSON.
type Event struct {
	Kind      EventKind
	SessionID string
	// Data is the output bytes, for EventOutput.
	Data []byte
	// Seq is the sequence number of an output chunk: the session's own, from
	// `session.output`'s params (REQ-TERM-004, API Spec §5.11). It is not the envelope
	// counter of §6 — that one numbers notifications across the whole daemon, and a client
	// that anchored a screen to it would place bytes against the wrong ruler.
	Seq uint64
	// Err is why the connection ended, for EventDisconnected.
	Err error
	// Reason is why a subscription was dropped, for EventUnsubscribed.
	Reason string
	// Host is the remote host, for EventRemoteState.
	Host string
	// CWD is where a closed block's command ran, for EventBlockClosed.
	CWD string
	// BlockID is the closed block, for EventBlockClosed, and the block a suggestion is for, for
	// EventBlockSuggestion.
	BlockID string

	// ThreadID names the thread of the agent events.
	ThreadID string
	// TurnID names the finished turn for EventTurnFinished.
	TurnID string
	// Text and Reasoning are a delta's, for EventThreadDelta.
	Text      string
	Reasoning bool
	// ToolCallID, Tool, Status, ArgSummary and ResultSummary are a tool call's, for EventToolCall.
	ToolCallID    string
	Tool          string
	Status        string
	ArgSummary    string
	ResultSummary string
	// InTokens / OutTokens carry per-turn token usage on EventTurnFinished.
	InTokens  int64
	OutTokens int64
	// Skill is the skill a `skill_load` call names, from its args, for EventToolCall.
	Skill string
	// Approval is what is asked, for EventApprovalRequested.
	Approval Approval
	// Thread carries the updated thread snapshot for EventThreadUpdated.
	Thread *Thread
	// ParentThreadID, ChildThreadID, RootThreadID, Hop, and MaxHops are carried by
	// EventThreadAutoContinued (DD-046, REQ-HRN-009).
	ParentThreadID string
	ChildThreadID  string
	RootThreadID   string
	Hop            int
	MaxHops        int
	// StopReason is how the turn ended, for EventTurnFinished.
	StopReason string
	// Title and Sound are a notification's, for EventNotification; its body is in Text.
	Title string
	Sound string
	// PlanSteps is the updated structured checklist for EventPlanUpdated (REQ-HRN-006).
	PlanSteps []PlanStep
	// BeforeTokens and AfterTokens are reported by EventContextCompacted (REQ-CTX-004).
	BeforeTokens int64
	AfterTokens  int64
	// PaneID, AttentionState, StateSource, ProgressState, and ProgressPercent are carried by
	// EventPaneUpdated / EventPaneStateChanged (REQ-INT-007, REQ-INT-008, REQ-TUI-011).
	PaneID          string
	AttentionState  string
	StateSource     string
	ProgressState   string
	ProgressPercent int
}

// TraceTurn is a compact local trace summary displayed in the TUI alt+t overlay (REQ-TRC-002).
type TraceTurn struct {
	TurnID       string
	ThreadID     string
	TraceID      string
	Status       string
	StopReason   string
	Steps        int
	InTokens     int
	OutTokens    int
	CostMicroUSD int64
}

// TraceSpan is a span inside a trace detail.
type TraceSpan struct {
	Kind   string
	Name   string
	Status string
	Error  string
}

// TraceAnnotation is a human/automated label attached to a trace.
type TraceAnnotation struct {
	ID      string
	TraceID string
	Label   string
	Score   *float64
	Comment string
}

// UsageTotals holds aggregated token, cost, and call counts (REQ-OBS-006).
type UsageTotals struct {
	Calls        int64
	OKCalls      int64
	ErrorCalls   int64
	InTokens     int64
	OutTokens    int64
	CostMicroUSD int64
}

// ProviderUsage is one provider's usage row for the TUI alt+u overlay.
type ProviderUsage struct {
	Provider string
	UsageTotals
}

// ModelUsage is one (provider, model_id) usage row for the TUI alt+u overlay.
type ModelUsage struct {
	Provider string
	ModelID  string
	UsageTotals
}

// UsageSummary is the aggregated usage summary returned by usage.summary (REQ-OBS-006).
type UsageSummary struct {
	Period     string
	SinceMS    int64
	Total      UsageTotals
	ByProvider []ProviderUsage
	ByModel    []ModelUsage
}

// UsageReader is an optional daemon port serving usage.summary (REQ-OBS-006).
type UsageReader interface {
	UsageSummary(ctx context.Context, period string) (UsageSummary, error)
}

// WorkspaceContextItem is one persistent folder, file, or image attached to a workspace
// (`workspace.context.*`, REQ-WS-009, REQ-TUI-006).
type WorkspaceContextItem struct {
	ID            string
	WorkspaceID   string
	Kind          string
	Path          string
	Label         string
	MimeType      string
	SizeBytes     int64
	WriteApproved bool
	CreatedAt     int64
}

// WorkspaceContextManager is an optional daemon port serving `workspace.context.*`
// (REQ-WS-009, REQ-TUI-006).
type WorkspaceContextManager interface {
	WorkspaceContextList(ctx context.Context, workspaceID string) ([]WorkspaceContextItem, error)
	WorkspaceContextAdd(ctx context.Context, workspaceID, kind, path, label string, writeApproved bool) (WorkspaceContextItem, error)
	WorkspaceContextRemove(ctx context.Context, workspaceID, id string) (bool, error)
	WorkspaceContextClear(ctx context.Context, workspaceID, kind string) (int, error)
	WorkspaceContextSetWriteApproved(ctx context.Context, workspaceID, id string, approved bool) (WorkspaceContextItem, error)
}

// Recording describes a terminal/agent session recording (`recording.*`, REQ-REC-004).
type Recording struct {
	ID             string
	Kind           string
	SessionID      string
	ThreadID       string
	Title          string
	State          string
	DurationMS     int64
	BytesWritten   int64
	RedactionCount int64
}

// RecordingManager is an optional daemon port for session recording controls in the TUI (REQ-REC-004).
type RecordingManager interface {
	RecordingStart(ctx context.Context, sessionID, threadID, workspaceID, title string) (Recording, error)
	RecordingStop(ctx context.Context, recordingID string) (Recording, error)
	RecordingPause(ctx context.Context, recordingID string) (Recording, error)
	RecordingResume(ctx context.Context, recordingID string) (Recording, error)
	RecordingList(ctx context.Context) ([]Recording, error)
}

// SSHHost describes a saved or ~/.ssh/config discovered SSH host (`ssh.host.*`, REQ-TUI-008).
type SSHHost struct {
	ID                   string
	Name                 string
	Hostname             string
	Port                 int
	Username             string
	IdentityFile         string
	RemoteCWD            string
	Mode                 string
	KnownHostFingerprint string
	Source               string
	State                string
}

// SSHTestResult describes the result of testing an SSH host (including SHA-256 TOFU prompts).
type SSHTestResult struct {
	Name            string
	OK              bool
	Fingerprint     string
	UnknownHostKey  bool
	HostKeyMismatch bool
	Message         string
}

// SSHHostManager is an optional daemon port for the TUI `alt+h` execution target selector (REQ-TUI-008).
type SSHHostManager interface {
	SSHHostList(ctx context.Context) ([]SSHHost, error)
	SSHHostDiscover(ctx context.Context) ([]SSHHost, error)
	SSHHostAdd(ctx context.Context, host SSHHost) (SSHHost, error)
	SSHHostTest(ctx context.Context, name string) (SSHTestResult, error)
	SSHHostTrustFingerprint(ctx context.Context, name, fingerprint string) (SSHHost, error)
}

// CompactResult is `thread.compact`'s answer for the TUI `/compact` command (API §5.58).
type CompactResult struct {
	BeforeTokens   int64
	AfterTokens    int64
	Compacted      bool
	SummaryPreview string
}

// ThreadCompactor is an optional daemon port serving `thread.compact` (API §5.58, REQ-CTX-004).
type ThreadCompactor interface {
	CompactThread(ctx context.Context, threadID, focus string) (CompactResult, error)
}

// ContextCategory is one token-usage category returned by `thread.context` (API §5.60).
type ContextCategory struct {
	Key     string
	Label   string
	Tokens  int64
	Percent float64
}

// ContextFileEntry is one loaded skill, rules file, or workspace item returned by `thread.context`.
type ContextFileEntry struct {
	Kind           string
	Name           string
	Path           string
	Detail         string
	Tokens         int64
	Lines          int
	TruncatedBytes int64
}

// ContextSubagentEntry summarizes one child subagent thread in `/context` (REQ-AGP-006).
type ContextSubagentEntry struct {
	ThreadID     string
	Title        string
	AgentProfile string
	Model        string
	ModelClass   string
	WorktreeID   string
	State        string
	TokensUsed   int64
	CostMicroUSD int64
}

// ContextUsage is `thread.context`'s read-only snapshot for `/context` (API §5.60, REQ-CTX-008, REQ-AGP-006).
type ContextUsage struct {
	ThreadID              string
	AgentProfile          string
	Model                 string
	ModelClass            string
	WindowTokens          int64
	UsedTokens            int64
	FreeTokens            int64
	UsedPercent           float64
	ReserveTokens         int64
	AutoCompactTokens     int64
	AutoCompactPercent    float64
	AutoCompactConfigured bool
	ThreadBudgetTokens    int64
	ThreadTokensUsed      int64
	Categories            []ContextCategory
	SkillFiles            []ContextFileEntry
	SystemFiles           []ContextFileEntry
	WorkspaceFiles        []ContextFileEntry
	Subagents             []ContextSubagentEntry
}

// ThreadContextInspector is an optional daemon port serving `thread.context` (API §5.60, REQ-CTX-008).
type ThreadContextInspector interface {
	InspectThreadContext(ctx context.Context, threadID string) (ContextUsage, error)
}

// TraceDetail is the full trace inspected in the TUI.
type TraceDetail struct {
	Turn        TraceTurn
	Spans       []TraceSpan
	Annotations []TraceAnnotation
}

// AgentProfile is one declarative agent/subagent profile shown in `/agents` (API §5.61, REQ-TUI-013).
type AgentProfile struct {
	ID              string
	Name            string
	Scope           string
	RepoRoot        string
	FilePath        string
	Mode            string
	Runtime         string
	ACPAgent        string
	Description     string
	Model           string
	ModelClass      string
	FallbackModels  []string
	LocalOnly       bool
	ReasoningEffort string
	PermissionMode  string
	Isolation       string
	Tools           []string
	DisallowedTools []string
	Skills          []string
	MCPServers      []string
	MaxSteps        int
	BudgetTokens    int64
	SystemPrompt    string
	SHA256          string
	Enabled         bool
}

// AgentProfileCreate configures creating a new declarative profile from `/agents`.
type AgentProfileCreate struct {
	Scope          string
	RepoRoot       string
	Name           string
	Mode           string
	Runtime        string
	ACPAgent       string
	Description    string
	Model          string
	ModelClass     string
	FallbackModels []string
	LocalOnly      bool
	PermissionMode string
	Isolation      string
	Tools          []string
	SystemPrompt   string
}

// AgentProfileImportResult reports profiles imported from foreign directories.
type AgentProfileImportResult struct {
	Imported []AgentProfile
	Warnings []string
}

// AgentProfileClient is an optional daemon port serving `agent.profile.*` (API §5.61, REQ-TUI-013).
type AgentProfileClient interface {
	ListAgentProfiles(ctx context.Context, repoRoot string, includeDisabled bool) ([]AgentProfile, error)
	CreateAgentProfile(ctx context.Context, req AgentProfileCreate) (AgentProfile, error)
	SetAgentProfileEnabled(ctx context.Context, id string, enabled bool) (AgentProfile, error)
	DeleteAgentProfile(ctx context.Context, id string) (bool, error)
	ImportAgentProfiles(ctx context.Context, sourcePath, scope, repoRoot string) (AgentProfileImportResult, error)
	SetThreadAgentProfile(ctx context.Context, threadID, profileName string) error
}

// HookView is one declarative lifecycle hook with SHA-256 trust state shown in `/hooks` (API §5.62, REQ-TUI-013).
type HookView struct {
	ID             string
	Name           string
	Scope          string
	RepoRoot       string
	AgentName      string
	FilePath       string
	Event          string
	Matcher        string
	HandlerType    string
	Command        string
	PromptTemplate string
	Model          string
	ModelClass     string
	LocalOnly      bool
	WasmPlugin     string
	TimeoutMs      int
	FailMode       string
	SHA256         string
	Enabled        bool
	TrustState     string
	TrustedSHA256  string
}

// HookCreate configures creating a new declarative hook from `/hooks`.
type HookCreate struct {
	Scope          string
	RepoRoot       string
	Name           string
	Event          string
	Matcher        string
	HandlerType    string
	Command        string
	PromptTemplate string
	Model          string
	ModelClass     string
	LocalOnly      bool
	WasmPlugin     string
	TimeoutMs      int
	FailMode       string
}

// HookTestResult is `hook.test`'s dry-run answer.
type HookTestResult struct {
	Decision       string
	Reason         string
	SystemMessage  string
	ExitCode       int
	DurationMs     int64
	Blocked        bool
	StdoutRedacted string
	StderrRedacted string
}

// HookClient is an optional daemon port serving `hook.*` (API §5.62, REQ-TUI-013).
type HookClient interface {
	ListHooks(ctx context.Context, repoRoot string, includeDisabled bool) ([]HookView, error)
	CreateHook(ctx context.Context, req HookCreate) (HookView, error)
	SetHookEnabled(ctx context.Context, id string, enabled bool) (HookView, error)
	TrustHook(ctx context.Context, id, expectedSHA256 string) (HookView, error)
	TestHook(ctx context.Context, id, tool, threadID, cwd string) (HookTestResult, error)
	DeleteHook(ctx context.Context, id string) (bool, error)
}

// IndexRootStatus is one locally indexed workspace root view (API §5.63, REQ-IDX-006).
type IndexRootStatus struct {
	ID         string
	RootPath   string
	State      string
	Mode       string
	EmbedModel string
	EmbedDims  int
	FileCount  int
	ChunkCount int
	LastError  string
}

// IndexBuildStats summarizes an incremental `index.build` run.
type IndexBuildStats struct {
	Root          IndexRootStatus
	FilesAdded    int
	FilesUpdated  int
	FilesRemoved  int
	FilesSkipped  int
	ChunksIndexed int
	DurationMs    int64
}

// IndexSearchHit is one ranked code snippet returned by `index.search`.
type IndexSearchHit struct {
	Path      string
	Symbol    string
	Kind      string
	StartLine int
	EndLine   int
	Score     float64
	Snippet   string
}

// IndexSearchResult is `index.search`'s answer.
type IndexSearchResult struct {
	Mode       string
	EmbedModel string
	Hits       []IndexSearchHit
}

// IndexClient is an optional daemon port serving `index.*` (API §5.63, REQ-IDX-006).
type IndexClient interface {
	IndexStatus(ctx context.Context, rootPath string) ([]IndexRootStatus, error)
	IndexBuild(ctx context.Context, rootPath string, force bool) (IndexBuildStats, error)
	IndexSearch(ctx context.Context, rootPath, query string, topK int) (IndexSearchResult, error)
	IndexClear(ctx context.Context, rootPath string) (bool, error)
}

// FullSettingsView mirrors API §5.64's structured `config.toml` snapshot (DD-041, REQ-CFG-007).
type FullSettingsView struct {
	DesktopTheme                 string `json:"desktop_theme"`
	DesktopAccent                string `json:"desktop_accent,omitempty"`
	DesktopLanguage              string `json:"desktop_language"`
	DesktopSidebarCollapsed      bool   `json:"desktop_sidebar_collapsed"`
	OnboardingCompleted          bool   `json:"onboarding_completed"`
	OnboardingVersion            int    `json:"onboarding_version"`
	OnboardingCompletedAt        string `json:"onboarding_completed_at,omitempty"`
	MaxConcurrentTurns           int    `json:"max_concurrent_turns"`
	DefaultBudgetTokens          int64  `json:"default_budget_tokens"`
	CompactThresholdTokens       int64  `json:"compact_threshold_tokens"`
	DefaultAgentProfile          string `json:"default_profile,omitempty"`
	DefaultSubagentProfile       string `json:"default_subagent_profile,omitempty"`
	AutoContinue                 bool   `json:"auto_continue"`
	AutoContinueMaxHops          int    `json:"auto_continue_max_hops"`
	HarnessProfile               string `json:"harness_profile"`
	HarnessDoomLoopThreshold     int    `json:"harness_doom_loop_threshold"`
	HarnessDoomLoopWindow        int    `json:"harness_doom_loop_window"`
	HarnessToolRepairConsecutive int    `json:"harness_tool_repair_consecutive"`
	HarnessToolRepairPerTurn     int    `json:"harness_tool_repair_per_turn"`
	HarnessReadOnlyParallelLimit int    `json:"harness_readonly_parallel_limit"`
	HarnessOffloadThresholdBytes int    `json:"harness_offload_threshold_bytes"`
	HarnessVerifyCommand         string `json:"harness_verify_command,omitempty"`
	HarnessVerifyTimeoutS        int    `json:"harness_verify_timeout_s"`
	HarnessMaxVerifyRetries      int    `json:"harness_max_verify_retries"`
	HarnessRubricModel           string `json:"harness_rubric_model,omitempty"`
	HarnessRubricPrompt          string `json:"harness_rubric_prompt,omitempty"`
	IndexEnabled                 bool   `json:"index_enabled"`
	IndexAllowRemoteEmbeddings   bool   `json:"index_allow_remote_embeddings"`
	IndexMaxFileBytes            int    `json:"index_max_file_bytes"`
	IndexMaxChunksPerRoot        int    `json:"index_max_chunks_per_root"`
	IndexChunkLines              int    `json:"index_chunk_lines"`
	IndexChunkOverlapLines       int    `json:"index_chunk_overlap_lines"`
	ActiveAIEnabled              bool   `json:"active_ai_enabled"`
	ActiveAIPerMinute            int    `json:"active_ai_per_minute"`
	MaxMessageBytes              int    `json:"max_message_bytes"`
	NotificationsEnabled         bool   `json:"notifications_enabled"`
	PaneHistory                  bool   `json:"pane_history"`
	AllowEnvSecrets              bool   `json:"allow_env_secrets"`
	RulesCheck                   bool   `json:"rules_check"`
	RulesURL                     string `json:"rules_url"`
	RetentionRawOutputDays       int    `json:"retention_raw_output_days"`
	RetentionPlainOutputDays     int    `json:"retention_plain_output_days"`
	RetentionClosedStructureDays int    `json:"retention_closed_structure_days"`
	RetentionAuditDays           int    `json:"retention_audit_days"`
	StallLocalS                  int    `json:"stall_local_s"`
	StallRemoteS                 int    `json:"stall_remote_s"`
	WorktreeCommitTimeoutS       int    `json:"worktree_commit_timeout_s"`
	OTelEndpoint                 string `json:"otel_endpoint,omitempty"`
	RemoteSSH                    string `json:"remote_ssh,omitempty"`
	RemoteUmb                    string `json:"remote_umb,omitempty"`
}

// ConfigProviderView describes one configured provider without raw secrets.
type ConfigProviderView struct {
	ID         string            `json:"id"`
	Type       string            `json:"type"`
	BaseURL    string            `json:"base_url,omitempty"`
	Credential string            `json:"credential,omitempty"`
	Health     string            `json:"health"`
	Reason     string            `json:"reason,omitempty"`
	Roles      map[string]string `json:"roles,omitempty"`
}

// ModelsConfigView is the secret-free summary of `models.toml`.
type ModelsConfigView struct {
	Policy              string               `json:"policy"`
	Offline             bool                 `json:"offline"`
	MaxCostUSDPerThread float64              `json:"max_cost_usd_per_thread"`
	BreakerFailures     int                  `json:"breaker_failures"`
	BreakerCooldownS    int                  `json:"breaker_cooldown"`
	Classes             map[string][]string  `json:"classes"`
	Providers           []ConfigProviderView `json:"providers"`
}

// OnboardingStatusView reports onboarding completion and local Ollama discovery.
type OnboardingStatusView struct {
	Completed           bool     `json:"completed"`
	NeedsOnboarding     bool     `json:"needs_onboarding"`
	Version             int      `json:"version"`
	CompletedAt         string   `json:"completed_at,omitempty"`
	OllamaDetected      bool     `json:"ollama_detected"`
	OllamaModels        []string `json:"ollama_models"`
	ConfiguredProviders int      `json:"configured_providers"`
}

// FullConfigView is `config.settings.get`'s answer (§5.64).
type FullConfigView struct {
	Settings   FullSettingsView     `json:"settings"`
	Models     ModelsConfigView     `json:"models"`
	Onboarding OnboardingStatusView `json:"onboarding"`
	ConfigDir  string               `json:"config_dir"`
}

// SettingsPatch carries optional `config.toml` updates for `config.settings.update`.
type SettingsPatch struct {
	DesktopTheme                 *string `json:"desktop_theme,omitempty"`
	DesktopAccent                *string `json:"desktop_accent,omitempty"`
	DesktopLanguage              *string `json:"desktop_language,omitempty"`
	DesktopSidebarCollapsed      *bool   `json:"desktop_sidebar_collapsed,omitempty"`
	OnboardingCompleted          *bool   `json:"onboarding_completed,omitempty"`
	MaxConcurrentTurns           *int    `json:"max_concurrent_turns,omitempty"`
	DefaultBudgetTokens          *int64  `json:"default_budget_tokens,omitempty"`
	CompactThresholdTokens       *int64  `json:"compact_threshold_tokens,omitempty"`
	DefaultAgentProfile          *string `json:"default_profile,omitempty"`
	DefaultSubagentProfile       *string `json:"default_subagent_profile,omitempty"`
	AutoContinue                 *bool   `json:"auto_continue,omitempty"`
	AutoContinueMaxHops          *int    `json:"auto_continue_max_hops,omitempty"`
	HarnessProfile               *string `json:"harness_profile,omitempty"`
	HarnessDoomLoopThreshold     *int    `json:"harness_doom_loop_threshold,omitempty"`
	HarnessDoomLoopWindow        *int    `json:"harness_doom_loop_window,omitempty"`
	HarnessToolRepairConsecutive *int    `json:"harness_tool_repair_consecutive,omitempty"`
	HarnessToolRepairPerTurn     *int    `json:"harness_tool_repair_per_turn,omitempty"`
	HarnessReadOnlyParallelLimit *int    `json:"harness_readonly_parallel_limit,omitempty"`
	HarnessOffloadThresholdBytes *int    `json:"harness_offload_threshold_bytes,omitempty"`
	HarnessVerifyCommand         *string `json:"harness_verify_command,omitempty"`
	HarnessVerifyTimeoutS        *int    `json:"harness_verify_timeout_s,omitempty"`
	HarnessMaxVerifyRetries      *int    `json:"harness_max_verify_retries,omitempty"`
	HarnessRubricModel           *string `json:"harness_rubric_model,omitempty"`
	HarnessRubricPrompt          *string `json:"harness_rubric_prompt,omitempty"`
	IndexEnabled                 *bool   `json:"index_enabled,omitempty"`
	IndexAllowRemoteEmbeddings   *bool   `json:"index_allow_remote_embeddings,omitempty"`
	IndexMaxFileBytes            *int    `json:"index_max_file_bytes,omitempty"`
	IndexMaxChunksPerRoot        *int    `json:"index_max_chunks_per_root,omitempty"`
	IndexChunkLines              *int    `json:"index_chunk_lines,omitempty"`
	IndexChunkOverlapLines       *int    `json:"index_chunk_overlap_lines,omitempty"`
	ActiveAIEnabled              *bool   `json:"active_ai_enabled,omitempty"`
	ActiveAIPerMinute            *int    `json:"active_ai_per_minute,omitempty"`
	MaxMessageBytes              *int    `json:"max_message_bytes,omitempty"`
	NotificationsEnabled         *bool   `json:"notifications_enabled,omitempty"`
	PaneHistory                  *bool   `json:"pane_history,omitempty"`
	AllowEnvSecrets              *bool   `json:"allow_env_secrets,omitempty"`
	RulesCheck                   *bool   `json:"rules_check,omitempty"`
	RulesURL                     *string `json:"rules_url,omitempty"`
	RetentionRawOutputDays       *int    `json:"retention_raw_output_days,omitempty"`
	RetentionPlainOutputDays     *int    `json:"retention_plain_output_days,omitempty"`
	RetentionClosedStructureDays *int    `json:"retention_closed_structure_days,omitempty"`
	RetentionAuditDays           *int    `json:"retention_audit_days,omitempty"`
	StallLocalS                  *int    `json:"stall_local_s,omitempty"`
	StallRemoteS                 *int    `json:"stall_remote_s,omitempty"`
	WorktreeCommitTimeoutS       *int    `json:"worktree_commit_timeout_s,omitempty"`
	OTelEndpoint                 *string `json:"otel_endpoint,omitempty"`
	RemoteSSH                    *string `json:"remote_ssh,omitempty"`
	RemoteUmb                    *string `json:"remote_umb,omitempty"`
}

// OAuthPatch configures a provider's `[providers.oauth]` block (delta `2026-12-provider-patch-oauth`).
type OAuthPatch struct {
	Preset          string   `json:"preset"`
	Flow            string   `json:"flow,omitempty"`
	ClientID        string   `json:"client_id,omitempty"`
	ClientSecretRef string   `json:"client_secret_ref,omitempty"`
	AuthURL         string   `json:"auth_url,omitempty"`
	TokenURL        string   `json:"token_url,omitempty"`
	DeviceURL       string   `json:"device_url,omitempty"`
	Scopes          []string `json:"scopes,omitempty"`
	KeyringPath     string   `json:"keyring_path,omitempty"`
}

// ProviderPatch configures one provider entry in `models.toml` (references only, no plaintext secrets).
type ProviderPatch struct {
	ID          string      `json:"id"`
	Type        string      `json:"type"`
	BaseURL     string      `json:"base_url,omitempty"`
	APIKeyRef   string      `json:"api_key_ref,omitempty"`
	OAuth       *OAuthPatch `json:"oauth,omitempty"`
	MaxParallel int         `json:"max_parallel,omitempty"`
}

// ModelsPatch carries optional `models.toml` updates.
type ModelsPatch struct {
	Policy              *string             `json:"policy,omitempty"`
	Offline             *bool               `json:"offline,omitempty"`
	MaxCostUSDPerThread *float64            `json:"max_cost_usd_per_thread,omitempty"`
	BreakerFailures     *int                `json:"breaker_failures,omitempty"`
	BreakerCooldownS    *int                `json:"breaker_cooldown,omitempty"`
	Classes             map[string][]string `json:"classes,omitempty"`
	UpsertProvider      *ProviderPatch      `json:"upsert_provider,omitempty"`
	RemoveProviderID    string              `json:"remove_provider_id,omitempty"`
}

// SettingsUpdateResult is `config.settings.update`'s answer.
type SettingsUpdateResult struct {
	Settings        FullSettingsView `json:"settings"`
	Models          ModelsConfigView `json:"models"`
	AppliedLive     []string         `json:"applied_live"`
	RestartRequired []string         `json:"restart_required"`
	SnapshotRev     string           `json:"snapshot_rev,omitempty"`
}

// OnboardingCompleteRequest drives `config.onboarding.complete` (§5.64).
type OnboardingCompleteRequest struct {
	Skip         bool                `json:"skip,omitempty"`
	Language     string              `json:"language,omitempty"`
	Theme        string              `json:"theme,omitempty"`
	Offline      *bool               `json:"offline,omitempty"`
	RouterPolicy string              `json:"router_policy,omitempty"`
	Provider     *ProviderPatch      `json:"provider,omitempty"`
	APIKey       string              `json:"api_key,omitempty"`
	Classes      map[string][]string `json:"classes,omitempty"`
	Settings     *SettingsPatch      `json:"settings,omitempty"`
}

// OnboardingCompleteResult is `config.onboarding.complete`'s answer.
type OnboardingCompleteResult struct {
	Onboarding      OnboardingStatusView `json:"onboarding"`
	Settings        FullSettingsView     `json:"settings"`
	Models          ModelsConfigView     `json:"models"`
	RestartRequired []string             `json:"restart_required"`
	SnapshotRev     string               `json:"snapshot_rev,omitempty"`
}

// SettingsClient is an optional daemon port serving `config.settings.*` and `config.onboarding.*`
// (API §5.64, REQ-CFG-007, REQ-ONB-001..003).
type SettingsClient interface {
	SettingsGet(ctx context.Context) (FullConfigView, error)
	SettingsUpdate(ctx context.Context, settings *SettingsPatch, models *ModelsPatch, message string) (SettingsUpdateResult, error)
	OnboardingComplete(ctx context.Context, req OnboardingCompleteRequest) (OnboardingCompleteResult, error)
}
