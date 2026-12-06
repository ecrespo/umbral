package fyneapp_test

import (
	"encoding/json"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestThreadsViewModelPickerAndPromptHistory_REQ_AGT_010(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	fb := newFakeBridge()
	fb.modelsFn = func(bool) ([]desktop.ModelView, error) {
		return []desktop.ModelView{
			{ID: "gemini/gemini-2.5-flash", Provider: "gemini", Health: "ready"},
			{ID: "ollama/gpt-oss:20b", Provider: "ollama", Local: true, Health: "ready"},
			{ID: "ollama/qwen2.5:14b", Provider: "ollama", Local: true, Health: "ready"},
		}, nil
	}
	fb.defaultModelFn = func() (string, error) {
		return "ollama/gpt-oss:20b", nil
	}
	var switched []string
	fb.setThreadModelFn = func(tid, model string) error {
		switched = append(switched, tid+":"+model)
		return nil
	}
	fb.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{
			"id":"thr_1",
			"title":"Parity test",
			"state":"idle",
			"model":"ollama/gpt-oss:20b",
			"messages":[
				{"role":"user","text":"first prompt"},
				{"role":"assistant","text":"first reply"},
				{"role":"user","text":"second prompt"}
			]
		}`), nil
	}
	fb.handlers["thread.send"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"ok":true}`), nil
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	tv := fyneapp.NewThreadsView(fb, sb)

	if err := tv.RefreshModels(false); err != nil {
		t.Fatalf("RefreshModels() error: %v", err)
	}
	if got := tv.ActiveModel(); got != "ollama/gpt-oss:20b" {
		t.Fatalf("ActiveModel() = %q, want ollama/gpt-oss:20b", got)
	}
	provs := tv.Providers()
	if len(provs) != 3 || provs[0] != "all" || provs[1] != "gemini" || provs[2] != "ollama" {
		t.Fatalf("Providers() = %v, want [all gemini ollama]", provs)
	}

	tv.SelectProvider("ollama")
	if got := len(tv.FilteredModels()); got != 2 {
		t.Fatalf("FilteredModels(ollama) len = %d, want 2", got)
	}
	tv.SelectProvider("gemini")
	if got := len(tv.FilteredModels()); got != 1 {
		t.Fatalf("FilteredModels(gemini) len = %d, want 1", got)
	}

	// OpenThread seeds prompt history from user messages.
	if err := tv.OpenThread("thr_1"); err != nil {
		t.Fatalf("OpenThread(thr_1) error: %v", err)
	}
	if hist := tv.PromptHistory(); len(hist) != 2 || hist[0] != "first prompt" || hist[1] != "second prompt" {
		t.Fatalf("PromptHistory() = %v, want [first prompt, second prompt]", hist)
	}

	// Switching model on an open thread invokes thread.set_model via BridgeClient.
	if err := tv.SelectModel("gemini/gemini-2.5-flash"); err != nil {
		t.Fatalf("SelectModel() error: %v", err)
	}
	if len(switched) != 1 || switched[0] != "thr_1:gemini/gemini-2.5-flash" {
		t.Fatalf("SetThreadModel calls = %v, want [thr_1:gemini/gemini-2.5-flash]", switched)
	}
	if got := tv.ActiveModel(); got != "gemini/gemini-2.5-flash" {
		t.Fatalf("ActiveModel() after switch = %q, want gemini/gemini-2.5-flash", got)
	}

	// Prompt history navigation preserves unsent draft and steps backward/forward.
	if got := tv.HistoryPrev("draft text"); got != "second prompt" {
		t.Fatalf("HistoryPrev #1 = %q, want second prompt", got)
	}
	if got := tv.HistoryPrev("second prompt"); got != "first prompt" {
		t.Fatalf("HistoryPrev #2 = %q, want first prompt", got)
	}
	if got := tv.HistoryNext("first prompt"); got != "second prompt" {
		t.Fatalf("HistoryNext #1 = %q, want second prompt", got)
	}
	if got := tv.HistoryNext("second prompt"); got != "draft text" {
		t.Fatalf("HistoryNext #2 = %q, want restored draft text", got)
	}

	// Sending a new prompt appends it to prompt history.
	if err := tv.SendPrompt("third prompt"); err != nil {
		t.Fatalf("SendPrompt() error: %v", err)
	}
	if got := tv.HistoryPrev(""); got != "third prompt" {
		t.Fatalf("HistoryPrev after SendPrompt = %q, want third prompt", got)
	}
}

func TestMCPViewAddAndRemoveServersPreservingTrust_REQ_MCP_001(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	var added []desktop.McpAddParams
	var removed []string
	servers := make(map[string]fyneapp.McpServerInfo)

	fb := newFakeBridge()
	fb.handlers["mcp.server.list"] = func(json.RawMessage) (json.RawMessage, error) {
		items := make([]fyneapp.McpServerInfo, 0, len(servers))
		for _, s := range servers {
			items = append(items, s)
		}
		return json.Marshal(map[string]any{"items": items})
	}
	fb.addMcpFn = func(p desktop.McpAddParams) error {
		added = append(added, p)
		servers[p.Name] = fyneapp.McpServerInfo{
			Name:  p.Name,
			State: "connected",
			Trust: "untrusted",
			Held:  []string{"tool_a"},
		}
		return nil
	}
	fb.removeMcpFn = func(name string) error {
		removed = append(removed, name)
		delete(servers, name)
		return nil
	}

	sb := fyneapp.NewStatusBar("0.1.0-test")
	mv := fyneapp.NewMCPView(fb, sb)

	// Empty inputs rejected locally without RPC.
	if err := mv.AddServer("", "npx -y foo"); err == nil {
		t.Fatal("expected error for empty MCP server name")
	}
	if err := mv.AddServer("files", "   "); err == nil {
		t.Fatal("expected error for empty MCP target")
	}
	if len(added) != 0 {
		t.Fatalf("expected 0 AddMcpServer calls on invalid input, got %d", len(added))
	}

	// Stdio command parsing with quoted argument.
	if err := mv.AddServer("files", `npx -y "@modelcontextprotocol/server-filesystem" /tmp`); err != nil {
		t.Fatalf("AddServer(stdio) error: %v", err)
	}
	if len(added) != 1 || added[0].Transport != "stdio" || added[0].Command != "npx" || len(added[0].Args) != 3 {
		t.Fatalf("stdio AddMcpServer = %+v", added)
	}
	if added[0].Args[1] != "@modelcontextprotocol/server-filesystem" {
		t.Fatalf("quoted arg = %q, want unquoted package name", added[0].Args[1])
	}

	// Streamable HTTP URL auto-detection.
	if err := mv.AddServer("remote", "https://mcp.example.test/v1"); err != nil {
		t.Fatalf("AddServer(http) error: %v", err)
	}
	if len(added) != 2 || added[1].Transport != "streamable-http" || added[1].URL != "https://mcp.example.test/v1" {
		t.Fatalf("http AddMcpServer = %+v", added[1])
	}
	if len(mv.Servers()) != 2 {
		t.Fatalf("Servers() len = %d, want 2", len(mv.Servers()))
	}

	// Remove one server and confirm refresh reflects removal.
	if err := mv.RemoveServer("files"); err != nil {
		t.Fatalf("RemoveServer(files) error: %v", err)
	}
	if len(removed) != 1 || removed[0] != "files" {
		t.Fatalf("RemoveMcpServer calls = %v, want [files]", removed)
	}
	if len(mv.Servers()) != 1 || mv.Servers()[0].Name != "remote" {
		t.Fatalf("remaining servers = %+v, want only [remote]", mv.Servers())
	}
}

func TestSkillsViewInspectInstallToggleAndRemove_REQ_SKL_001(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	installed := []desktop.SkillView{}
	var installDigest string

	fb := newFakeBridge()
	fb.skillsFn = func() ([]desktop.SkillView, error) {
		out := make([]desktop.SkillView, len(installed))
		copy(out, installed)
		return out, nil
	}
	fb.inspectSkillFn = func(path string) (desktop.SkillManifestView, error) {
		return desktop.SkillManifestView{
			Name:        "git-helper",
			Description: "Helpful git workflow",
			Version:     "1.0.0",
			SHA256:      "sha256:deadbeef",
			SizeBytes:   512,
			Files:       []string{"SKILL.md"},
		}, nil
	}
	fb.installSkillFn = func(path, expectedSHA256 string, _ bool) error {
		installDigest = expectedSHA256
		installed = append(installed, desktop.SkillView{
			Name:        "git-helper",
			Description: "Helpful git workflow",
			Version:     "1.0.0",
			Enabled:     true,
		})
		return nil
	}
	fb.setSkillEnabledFn = func(name string, enabled bool) error {
		for i := range installed {
			if installed[i].Name == name {
				installed[i].Enabled = enabled
			}
		}
		return nil
	}
	fb.removeSkillFn = func(name string) error {
		next := installed[:0]
		for _, sk := range installed {
			if sk.Name != name {
				next = append(next, sk)
			}
		}
		installed = next
		return nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	if logo := shell.StatusBar().Logo(); logo == nil || logo.Resource == nil || logo.Resource.Name() != "io.github.ecrespo.Umbral.png" {
		t.Fatalf("StatusBar.Logo() = %+v, want embedded io.github.ecrespo.Umbral.png", logo)
	}
	var threadsRefreshedWS string
	fb.threadsFn = func(wsID string) ([]desktop.ThreadRow, error) {
		threadsRefreshedWS = wsID
		return nil, nil
	}
	shell.MountWorkspace(w, fb, "/home/tester")
	shell.WorkspaceView().ApplySnapshot(fyneapp.Snapshot{
		Focused:    fyneapp.FocusState{WorkspaceID: "w1", TabID: "w1:t1"},
		Workspaces: []fyneapp.WorkspaceInfo{{ID: "w1", Label: "qa"}},
		Tabs:       []fyneapp.TabInfo{{ID: "w1:t1", WorkspaceID: "w1", Label: "main"}},
	})
	if threadsRefreshedWS != "w1" {
		t.Fatalf("ThreadsView not auto-refreshed on workspace focus; got %q, want w1", threadsRefreshedWS)
	}

	sv := shell.SkillsView()
	if sv == nil {
		t.Fatal("Shell.SkillsView() is nil after MountWorkspace")
	}

	// ConfirmInstall before Inspect must fail locally.
	if err := sv.ConfirmInstall(false); err == nil {
		t.Fatal("ConfirmInstall before Inspect should fail")
	}

	// Inspect then ConfirmInstall pins exact SHA-256 digest.
	if err := sv.Inspect("/tmp/git-helper"); err != nil {
		t.Fatalf("Inspect() error: %v", err)
	}
	if man := sv.InspectedManifest(); man == nil || man.SHA256 != "sha256:deadbeef" {
		t.Fatalf("InspectedManifest() = %+v, want sha256:deadbeef", man)
	}
	if err := sv.ConfirmInstall(false); err != nil {
		t.Fatalf("ConfirmInstall() error: %v", err)
	}
	if installDigest != "sha256:deadbeef" {
		t.Fatalf("InstallSkill digest = %q, want sha256:deadbeef", installDigest)
	}
	if len(sv.Skills()) != 1 || !sv.Skills()[0].Enabled {
		t.Fatalf("Skills() after install = %+v, want 1 enabled skill", sv.Skills())
	}

	// Toggle disable -> re-enable -> remove.
	if err := sv.SetEnabled("git-helper", false); err != nil {
		t.Fatalf("SetEnabled(false) error: %v", err)
	}
	if sv.Skills()[0].Enabled {
		t.Fatal("expected git-helper to be disabled")
	}
	if err := sv.Remove("git-helper"); err != nil {
		t.Fatalf("Remove() error: %v", err)
	}
	if len(sv.Skills()) != 0 {
		t.Fatalf("Skills() after remove = %+v, want empty", sv.Skills())
	}
	if !strings.Contains(shell.StatusText(), "removed skill git-helper") {
		t.Fatalf("StatusText() = %q, want removed skill git-helper", shell.StatusText())
	}
}

func TestDesktopCWDAndThreadModeControls_REQ_AGT_010(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	var wsCWD string
	var createdParams map[string]string
	var switchedMode string

	fb := newFakeBridge()
	fb.handlers["workspace.create"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p map[string]string
		_ = json.Unmarshal(raw, &p)
		wsCWD = p["cwd"]
		return json.RawMessage(`{"workspace":{"id":"w2"}}`), nil
	}
	fb.handlers["session.snapshot"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"focused":{"workspace_id":"w2"},"workspaces":[{"id":"w2","label":"books"}]}`), nil
	}
	fb.handlers["thread.create"] = func(raw json.RawMessage) (json.RawMessage, error) {
		_ = json.Unmarshal(raw, &createdParams)
		return json.RawMessage(`{"id":"thr_books"}`), nil
	}
	fb.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"id":"thr_books","title":"Books","state":"idle","mode":"auto-edit","cwd":"/home/tester/books","messages":[]}`), nil
	}
	fb.setThreadModeFn = func(tid, mode string) error {
		switchedMode = tid + ":" + mode
		return nil
	}

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	shell.MountWorkspace(w, fb, "/home/tester")

	// Workspace creation expands ~/books against homeDir.
	if err := shell.WorkspaceView().CreateWorkspace("~/books"); err != nil {
		t.Fatalf("CreateWorkspace(~/books) error: %v", err)
	}
	if wsCWD != "/home/tester/books" {
		t.Fatalf("workspace.create cwd = %q, want /home/tester/books", wsCWD)
	}

	// Thread creation expands ~/books, passes mode=auto-edit, and exposes ActiveCWD.
	tv := shell.ThreadsView()
	if err := tv.CreateThread("~/books", "auto-edit"); err != nil {
		t.Fatalf("CreateThread() error: %v", err)
	}
	if createdParams["cwd"] != "/home/tester/books" || createdParams["mode"] != "auto-edit" {
		t.Fatalf("thread.create params = %+v, want cwd=/home/tester/books mode=auto-edit", createdParams)
	}
	if got := tv.ActiveCWD(); got != "/home/tester/books" {
		t.Fatalf("ActiveCWD() = %q, want /home/tester/books", got)
	}

	// Switching mode on open thread invokes SetThreadMode.
	if err := tv.SelectMode("normal"); err != nil {
		t.Fatalf("SelectMode(normal) error: %v", err)
	}
	if switchedMode != "thr_books:normal" {
		t.Fatalf("SetThreadMode = %q, want thr_books:normal", switchedMode)
	}
	if got := tv.ActiveMode(); got != "normal" {
		t.Fatalf("ActiveMode() = %q, want normal", got)
	}
}

func TestThreadsViewStickyComposerToolCallsAndInlineApprovals_REQ_DSK_002(t *testing.T) {
	a := test.NewApp()
	defer a.Quit()
	fyneapp.ConfigureApp(a)

	var responded map[string]any
	fb := newFakeBridge()
	fb.handlers["thread.get"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{
			"id":"thr_chat",
			"title":"Organize books",
			"state":"running",
			"mode":"normal",
			"cwd":"/home/tester/books",
			"messages":[
				{"role":"user","text":"organiza los PDFs"},
				{"role":"assistant","text":""},
				{"role":"assistant","text":"   "},
				{"role":"assistant","text":"Listo, revisando la carpeta."}
			]
		}`), nil
	}
	fb.handlers["approval.list"] = func(json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"items":[]}`), nil
	}
	fb.handlers["approval.respond"] = func(raw json.RawMessage) (json.RawMessage, error) {
		_ = json.Unmarshal(raw, &responded)
		return json.RawMessage(`{}`), nil
	}

	tv := fyneapp.NewThreadsView(fb, fyneapp.NewStatusBar("0.1.0-test"))
	approvalNotified := 0
	tv.SetOnApprovalChange(func() { approvalNotified++ })

	if err := tv.OpenThread("thr_chat"); err != nil {
		t.Fatalf("OpenThread(thr_chat) error: %v", err)
	}

	// Empty assistant tool-call placeholders must be omitted.
	msgs := tv.Messages()
	if len(msgs) != 2 {
		t.Fatalf("Messages() len = %d (%+v), want 2 (empty assistant placeholders skipped)", len(msgs), msgs)
	}

	// Live tool call appears and updates in-place by ID.
	tv.HandleToolCall(json.RawMessage(`{"id":"tc_1","thread_id":"thr_chat","tool":"run_command","status":"running","args":{"command":"mv a.pdf ai/"}}`))
	if got := tv.Messages(); len(got) != 3 || !strings.Contains(got[2].Text, "run_command [running]") {
		t.Fatalf("after tool running: %+v", got)
	}
	tv.HandleToolCall(json.RawMessage(`{"id":"tc_1","thread_id":"thr_chat","tool":"run_command","status":"ok","result_summary":"exit 0"}`))
	if got := tv.Messages(); len(got) != 3 || !strings.Contains(got[2].Text, "run_command [ok] — exit 0") {
		t.Fatalf("after tool ok (should update in place): %+v", got)
	}

	// Foreign thread approval is ignored; active thread approval appears inline.
	tv.HandleApprovalRequested(json.RawMessage(`{"id":"apr_other","thread_id":"thr_other","tool":"run_command","risk":"Exec","summary":"ls"}`))
	if ids := tv.InlineApprovalIDs(); len(ids) != 0 {
		t.Fatalf("foreign approval leaked into open chat: %v", ids)
	}
	tv.HandleApprovalRequested(json.RawMessage(`{"id":"apr_1","thread_id":"thr_chat","tool":"run_command","risk":"Exec","reason":"policy","summary":"mv a.pdf ai/"}`))
	if ids := tv.InlineApprovalIDs(); len(ids) != 1 || ids[0] != "apr_1" {
		t.Fatalf("InlineApprovalIDs() = %v, want [apr_1]", ids)
	}

	// Answering inline approval calls approval.respond, removes it from chat, and notifies ApprovalsView.
	if err := tv.RespondApproval("apr_1", "approve", "once"); err != nil {
		t.Fatalf("RespondApproval() error: %v", err)
	}
	if responded["approval_id"] != "apr_1" || responded["decision"] != "approve" || responded["scope"] != "once" {
		t.Fatalf("approval.respond payload = %+v", responded)
	}
	if len(tv.InlineApprovalIDs()) != 0 {
		t.Fatalf("expected inline approvals cleared, got %v", tv.InlineApprovalIDs())
	}
	if approvalNotified != 1 {
		t.Fatalf("onApprovalChange count = %d, want 1", approvalNotified)
	}

	// TurnFinished records non-end_turn stop reason cleanly and detail layout is non-nil.
	tv.HandleTurnFinished(json.RawMessage(`{"thread_id":"thr_chat","stop_reason":"max_steps"}`))
	if got := tv.Messages(); len(got) != 4 || !strings.Contains(got[3].Text, "max_steps") {
		t.Fatalf("after turn_finished(max_steps): %+v", got)
	}
	// RefreshApprovals (triggered on tab switch back to Threads) preserves live messages.
	tv.HandleDelta(json.RawMessage(`{"thread_id":"thr_chat","kind":"text","text":"streaming reply"}`))
	tv.RefreshApprovals()
	if got := tv.Messages(); len(got) != 5 || got[4].Text != "streaming reply" {
		t.Fatalf("RefreshApprovals wiped live streamed message: %+v", got)
	}
	if tv.DetailLayout() == nil {
		t.Fatal("DetailLayout() is nil")
	}
}
