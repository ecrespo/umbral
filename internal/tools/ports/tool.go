// Package ports is the ports layer of the tools module: the interface every tool implements,
// built-in or MCP, and the registry the agent runtime calls them through.
package ports

import (
	"context"
	"encoding/json"

	llmdomain "github.com/ecrespo/umbral/internal/llmgw/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/domain"
)

// Tool is one tool the model can call.
type Tool interface {
	Spec() domain.Spec
	// Action is what the policy engine decides on (security.Decide): the risk and the target
	// its rules match — the path, the URL or the command line. Input has passed the schema.
	Action(env domain.Env, input json.RawMessage) (secdomain.Action, error)
	// Summary is one line for an approval prompt and for `tool_calls.result_summary`.
	Summary(input json.RawMessage) string
	// Run performs the call. The registry calls it only under a grant that allows it.
	Run(ctx context.Context, env domain.Env, input json.RawMessage) (domain.Result, error)
}

// Previewer is a tool that can show what it would change before it runs: the unified diff
// `approval.requested` carries for write_file and edit_file (REQ-AGT-012).
type Previewer interface {
	Preview(ctx context.Context, env domain.Env, input json.RawMessage) (string, error)
}

// Partial is a Previewer that can run with only some hunks of its preview applied: the ones the
// user accepted (REQ-DSK-002, delta `2026-10-hunks-file-tree`, decision 4). keep holds their ids.
type Partial interface {
	Previewer
	RunHunks(ctx context.Context, env domain.Env, input json.RawMessage, keep map[string]bool) (domain.Result, error)
}

// Registry is the tools the agent runtime offers the model (REQ-AGT-002).
type Registry interface {
	// Specs lists every tool, ordered by name.
	Specs() []domain.Spec
	// Action validates the call's input and returns what to hand to security.Decide.
	Action(env domain.Env, call domain.Call) (secdomain.Action, error)
	// Preview returns the tool's diff, or "" for a tool that has none.
	Preview(ctx context.Context, env domain.Env, call domain.Call) (string, error)
	// Invoke runs the call if its grant allows it.
	Invoke(ctx context.Context, env domain.Env, call domain.Call, grant domain.Grant) (domain.Result, error)
}

// EgressLog records a request a tool sends off the machine (Art. 4, REQ-SEC-002): the same
// `egress_log` model calls are recorded in.
type EgressLog interface {
	Record(ctx context.Context, rec llmdomain.EgressRecord) error
}

// SkillReader is the skill store as skill_load reads it (REQ-SKL-004): an enabled skill's
// SKILL.md when file is empty, or one file of its stored bundle, never anything outside it.
type SkillReader interface {
	ReadSkill(ctx context.Context, name, file string) ([]byte, error)
}

// SkillOriginReader is an optional extension of SkillReader that also reports the skill's
// origin ("builtin" for compile-time embedded first-party skills, "user" for user-installed
// bundles) so skill_load can keep third-party skills tainted while treating embedded first-party
// product docs as untainted (DD-030, REQ-SKL-008).
type SkillOriginReader interface {
	SkillReader
	ReadSkillWithOrigin(ctx context.Context, name, file string) (data []byte, origin string, err error)
}

// PlanUpdater persists a thread's structured plan checklist from the built-in `plan_update`
// tool (REQ-HRN-006).
type PlanUpdater interface {
	UpdatePlanJSON(ctx context.Context, threadID string, stepsJSON json.RawMessage) error
}

// SubagentRequest configures a scoped child thread launched by `delegate_subagent`
// (REQ-HRN-007, REQ-AGP-002, REQ-AGP-004, REQ-WT-009).
type SubagentRequest struct {
	ParentThreadID string
	Agent          string
	Title          string
	Prompt         string
	Cwd            string
	Mode           string
	Model          string
	ModelClass     string
	Isolation      string
	MaxSteps       int
	BudgetTokens   int64
}

// SubagentResult returns the distilled summary, routing metadata, optional worktree report,
// and taint flag from a child thread.
type SubagentResult struct {
	ChildThreadID string
	AgentProfile  string
	Model         string
	StopReason    string
	Summary       string
	Tainted       bool
	WorktreeID    string
	Branch        string
	ChangedFiles  []string
	DiffStat      string
}

// SubagentRunner executes a scoped child thread on behalf of `delegate_subagent` (REQ-HRN-007).
type SubagentRunner interface {
	DelegateSubagent(ctx context.Context, req SubagentRequest) (SubagentResult, error)
}

// ConfigRevisionInfo is one local Git configuration revision visible to `config_history` (REQ-CFG-003).
type ConfigRevisionInfo struct {
	Hash        string
	ShortHash   string
	Message     string
	Author      string
	TimestampMs int64
	Files       []string
}

// ConfigDiffInfo is the unified diff returned by `config_diff` (REQ-CFG-003).
type ConfigDiffInfo struct {
	From string
	To   string
	Diff string
}

// ConfigProposeResult reports the validated local Git snapshots recorded by `config_propose_change`.
type ConfigProposeResult struct {
	File           string
	BeforeRevision string
	AfterRevision  string
}

// ConfigManager lets Umbral's agent inspect local config history/diffs and propose validated,
// user-approved configuration edits with before/after local Git snapshots (REQ-CFG-003).
type ConfigManager interface {
	ConfigDir() string
	History(ctx context.Context, limit int) ([]ConfigRevisionInfo, error)
	Diff(ctx context.Context, from, to string) (ConfigDiffInfo, error)
	ProposeChange(ctx context.Context, file, content, message string) (ConfigProposeResult, error)
}

// SandboxRunRequest configures an on-demand or taint-escalated sandboxed command execution
// (REQ-SBX-010, REQ-SBX-011, REQ-SBX-013).
type SandboxRunRequest struct {
	Command        string
	WorkDir        string
	Isolation      string // "kernel" (default) or "vm" (QEMU MicroVM)
	AllowNetwork   bool
	Ephemeral      bool
	TimeoutSeconds int
}

// SandboxRunResult returns bounded output, exit code, and enforcement mechanism from a
// sandboxed command execution.
type SandboxRunResult struct {
	ExitCode  int
	Output    string
	Mechanism string
	Confined  bool
}

// SandboxRunner executes a command inside an isolated kernel or VM sandbox on demand.
type SandboxRunner interface {
	RunSandboxed(ctx context.Context, req SandboxRunRequest) (SandboxRunResult, error)
	CanConfineKernel() bool
	CanConfineVM() bool
}

// TargetCommandResult holds bounded output and exit status from a remote command execution
// (DD-032, REQ-RMT-006).
type TargetCommandResult struct {
	ExitCode  int
	Output    string
	Truncated bool
}

// TargetDirEntry describes one remote directory entry returned over SFTP.
type TargetDirEntry struct {
	Name  string
	IsDir bool
	Size  int64
}

// TargetExecutor executes shell, file, and search operations against a non-local
// ExecutionTarget (such as "ssh:<name>", DD-032, REQ-RMT-006). Every call is gated by
// security.Decide() before reaching TargetExecutor, and remote outputs are marked Tainted.
type TargetExecutor interface {
	RunCommand(ctx context.Context, target, cwd, command string, timeoutSeconds int) (TargetCommandResult, error)
	ReadFile(ctx context.Context, target, path string, maxBytes int64) ([]byte, bool, error)
	WriteFile(ctx context.Context, target, path string, data []byte) error
	ListDir(ctx context.Context, target, path string, maxEntries int) ([]TargetDirEntry, error)
	Grep(ctx context.Context, target, cwd, pattern, path string, maxMatches int) (string, error)
	Glob(ctx context.Context, target, cwd, pattern string, maxMatches int) ([]string, error)
}

// SemanticSearchOptions configures one local hybrid semantic search call (`semantic_search`, REQ-IDX-004).
type SemanticSearchOptions struct {
	RootPath   string
	Query      string
	TopK       int
	PathPrefix string
	Kind       string
}

// SemanticSearchHit is one ranked code chunk returned by `semantic_search`.
type SemanticSearchHit struct {
	Path      string
	Symbol    string
	Kind      string
	StartLine int
	EndLine   int
	Score     float64
	Snippet   string
}

// SemanticSearchResult holds ranked chunks and retrieval mode (`hybrid` or `lexical_only`).
type SemanticSearchResult struct {
	Mode       string
	EmbedModel string
	Hits       []SemanticSearchHit
}

// SemanticSearcher queries Umbral's local hybrid semantic code index (DD-040, REQ-IDX-004).
type SemanticSearcher interface {
	Search(ctx context.Context, opts SemanticSearchOptions) (SemanticSearchResult, error)
}

// PaneBlockSummary is one recent command block from a bound user terminal pane (REQ-AGT-019).
type PaneBlockSummary struct {
	ID       string
	Command  string
	ExitCode *int
	Plain    string
}

// BoundPaneSnapshot is the read-only screen and recent-block snapshot of a bound user terminal
// pane returned to the `read_pane` tool (DD-042, REQ-AGT-019).
type BoundPaneSnapshot struct {
	PaneID       string
	TabID        string
	Title        string
	Cwd          string
	Role         string
	SessionID    string
	ScreenText   string
	RecentBlocks []PaneBlockSummary
}

// PaneReader reads the live screen text and recent command blocks of a user terminal pane
// explicitly bound to threadID in `thread_panes` (DD-042, REQ-AGT-019). Any pane not bound to
// threadID MUST be refused with domain.ErrNotAuthorized.
type PaneReader interface {
	ReadBoundPane(ctx context.Context, threadID, paneID string, maxBlocks int) (BoundPaneSnapshot, error)
}

// PublishArtifactRequest carries inputs from the `publish_artifact` built-in tool (DD-043, REQ-AGT-020).
type PublishArtifactRequest struct {
	ThreadID string
	Path     string
	Title    string
	Kind     string
}

// PublishedArtifact summarizes one immutable deliverable recorded in `thread_artifacts` (DD-043).
type PublishedArtifact struct {
	ID          string
	ThreadID    string
	Title       string
	Kind        string
	MimeType    string
	Filename    string
	StoragePath string
	Bytes       int64
	SHA256      string
}

// ArtifactPublisher persists a workspace deliverable into `$XDG_DATA_HOME/umbral/artifacts/<thread_id>/`
// and emits `thread.artifact_created` (DD-043, REQ-AGT-020).
type ArtifactPublisher interface {
	PublishArtifact(ctx context.Context, req PublishArtifactRequest) (PublishedArtifact, error)
}
