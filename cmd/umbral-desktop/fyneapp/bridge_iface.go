package fyneapp

import (
	"encoding/json"
	"fmt"

	"github.com/ecrespo/umbral/internal/desktop"
)

// BridgeClient is the narrow RPC and terminal surface satisfied by *internal/desktop.Bridge
// and by fake bridges in headless tests.
type BridgeClient interface {
	Call(method string, params json.RawMessage) (json.RawMessage, error)
	Attach(sessionID string, cols, rows int) error
	Detach(sessionID string) error
	Input(sessionID, data string) error
	Resize(sessionID string, cols, rows int) error
	Threads(workspaceID string) ([]desktop.ThreadRow, error)
	McpTools(name string) (desktop.McpListing, error)
	TrustMcp(name, digest string) (json.RawMessage, error)
	AddMcpServer(p desktop.McpAddParams) error
	RemoveMcpServer(name string) error
	Models(refresh bool) ([]desktop.ModelView, error)
	DefaultModel() (string, error)
	SetThreadModel(threadID, model string) error
	SetThreadMode(threadID, mode string) error
	SetThreadBudget(threadID string, budgetTokens int64) error
	ForkThread(threadID string) (string, error)
	CompactThread(threadID, focus string) (desktop.CompactResultView, error)
	ThreadContext(threadID string) (desktop.ContextUsageView, error)
	Skills() ([]desktop.SkillView, error)
	InspectSkill(path string) (desktop.SkillManifestView, error)
	InstallSkill(path, expectedSHA256 string, replace bool) error
	SetSkillEnabled(name string, enabled bool) error
	RemoveSkill(name string) error
	AuthStatus() ([]desktop.ProviderAuthView, error)
	AuthSetKey(providerID, secret string) error
	AuthDeleteKey(providerID string) error
	AuthStartOAuth(providerID string) (desktop.OAuthFlowView, error)
	AuthOAuthStatus(flowID string) (desktop.OAuthFlowView, error)
	AuthCancelOAuth(flowID string) error
	AuthLogout(providerID string) error
	ProviderTest(providerID string) (desktop.ProviderTestResult, error)
	ConfigReload() error
	TraceList(limit int) ([]desktop.TraceTurnView, error)
	TraceGet(traceID string) (desktop.TraceDetailView, error)
	TraceAnnotate(traceID, label string, score *float64, comment string) (desktop.TraceAnnotationView, error)
	EvalCaseFromTrace(dataset, traceID, caseName string) (string, error)
	EvalListRuns(dataset string, limit int) ([]desktop.EvalRunView, error)
	EvalCompare(baselineRunID, candidateRunID string) (desktop.EvalComparisonView, error)
	UsageSummary(period string) (desktop.UsageSummaryView, error)
	ConfigHistory(limit int) ([]desktop.ConfigRevisionView, error)
	ConfigSnapshot(message string) (desktop.ConfigRevisionView, bool, error)
	ConfigRollback(revision string) error
	WorkspaceContextList(workspaceID string) ([]desktop.WorkspaceContextItemView, error)
	WorkspaceContextAdd(workspaceID, kind, path, label string, writeApproved bool) (desktop.WorkspaceContextItemView, error)
	WorkspaceContextRemove(workspaceID, id string) (bool, error)
	WorkspaceContextClear(workspaceID, kind string) (int, error)
	WorkspaceContextSetWriteApproved(workspaceID, id string, approved bool) (desktop.WorkspaceContextItemView, error)
	RecordingStart(sessionID, threadID, workspaceID, title string) (desktop.RecordingView, error)
	RecordingStop(recordingID string) (desktop.RecordingView, error)
	RecordingPause(recordingID string) (desktop.RecordingView, error)
	RecordingResume(recordingID string) (desktop.RecordingView, error)
	RecordingList() ([]desktop.RecordingView, error)
	RecordingExport(recordingID, format, outputPath string) (desktop.RecordingExportView, error)
	RecordingDelete(recordingID string) error
	SSHHostList() ([]desktop.SSHHostView, error)
	SSHHostDiscover() ([]desktop.SSHHostView, error)
	SSHHostAdd(p desktop.SSHHostAddParams) (desktop.SSHHostView, error)
	SSHHostRemove(name string) (bool, error)
	SSHHostTest(name string) (desktop.SSHHostTestView, error)
	SSHHostTrustFingerprint(name, fingerprint string) (desktop.SSHHostView, error)
	SSHForwardList(host string) ([]desktop.SSHForwardView, error)
	SSHForwardAdd(host string, remotePort int, remoteHost string, localPort int) (desktop.SSHForwardView, error)
	SSHForwardRemove(id string) (bool, error)
	SetThreadAgentProfile(threadID, profileName string) error
	AgentProfileList(repoRoot string, includeDisabled bool) ([]desktop.AgentProfileView, error)
	AgentProfileGet(id string) (desktop.AgentProfileView, error)
	AgentProfileCreate(p desktop.AgentProfileCreateParams) (desktop.AgentProfileView, error)
	AgentProfileUpdate(p desktop.AgentProfileUpdateParams) (desktop.AgentProfileView, error)
	AgentProfileSetEnabled(id string, enabled bool) (desktop.AgentProfileView, error)
	AgentProfileDelete(id string) (bool, error)
	AgentProfileImport(sourcePath, scope, repoRoot string) (desktop.AgentProfileImportResult, error)
	HookList(repoRoot string, includeDisabled bool) ([]desktop.HookView, error)
	HookCreate(p desktop.HookCreateParams) (desktop.HookView, error)
	HookSetEnabled(id string, enabled bool) (desktop.HookView, error)
	HookTrust(id, expectedSHA256 string) (desktop.HookView, error)
	HookTest(id, tool, threadID, cwd string) (desktop.HookTestResultView, error)
	HookDelete(id string) (bool, error)
	IndexStatus(rootPath string) ([]desktop.IndexRootStatusView, error)
	IndexBuild(rootPath string, force bool) (desktop.IndexBuildStatsView, error)
	IndexSearch(rootPath, query string, topK int) (desktop.IndexSearchResultView, error)
	IndexClear(rootPath string) (bool, error)
	SettingsGet() (desktop.FullConfigView, error)
	SettingsUpdate(settings *desktop.SettingsPatchParams, models *desktop.ModelsPatchParams, message string) (desktop.SettingsUpdateView, error)
	OnboardingComplete(req desktop.OnboardingCompleteParams) (desktop.OnboardingCompleteView, error)
	ResizePane(paneID string, ratio float64) error
	CreateTab(workspaceID, label string) (string, error)
	RenameTab(tabID, label string) error
	CloseTab(tabID string) error
	RenameWorkspace(workspaceID, label string) error
	CloseWorkspace(workspaceID string) error
	ThreadPanesList(threadID string) ([]desktop.BoundPaneView, error)
	ThreadArtifactsList(threadID string) ([]desktop.ThreadArtifactView, error)
	ThreadPanesAttach(threadID string, paneIDs []string, primaryPaneID string) ([]desktop.BoundPaneView, error)
	ThreadPanesDetach(threadID string, paneIDs []string) ([]desktop.BoundPaneView, error)
	ThreadsFiltered(workspaceID, tabID, paneID string) ([]desktop.ThreadRow, error)
	CreateThreadWithPanes(workspaceID, cwd, mode, model, title string, paneIDs []string) (string, error)
	RenameThread(threadID, title string) error
	SetThreadPinned(threadID string, pinned bool) error
	DeleteThread(threadID string) error
	TakeOverThread(threadID string) error
	HandBackThread(threadID string) error
}

func callJSON(b BridgeClient, method string, params, out any) error {
	var rawParams json.RawMessage
	if params == nil {
		rawParams = json.RawMessage(`{}`)
	} else {
		enc, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("encode %s params: %w", method, err)
		}
		rawParams = enc
	}
	resp, err := b.Call(method, rawParams)
	if err != nil {
		return err
	}
	if out == nil || len(resp) == 0 {
		return nil
	}
	if err := json.Unmarshal(resp, out); err != nil {
		return fmt.Errorf("decode %s result: %w", method, err)
	}
	return nil
}
