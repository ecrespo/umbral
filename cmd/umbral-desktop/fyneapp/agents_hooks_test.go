package fyneapp_test

import (
	"encoding/json"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"github.com/ecrespo/umbral/cmd/umbral-desktop/fyneapp"
	"github.com/ecrespo/umbral/internal/desktop"
)

func TestDesktopAgentsAndHooksViewsCRUDAndTrust_REQ_DSK_017(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := test.NewApp()
	defer a.Quit()

	w, shell := fyneapp.NewShellWindow(a, "0.1.0-test")
	fb := newFakeBridge()
	fb.agentProfiles = []desktop.AgentProfileView{
		{
			ID:          "agp_builtin_build",
			Name:        "build",
			Scope:       "builtin",
			Mode:        "primary",
			Runtime:     "native",
			Description: "Default implementation agent",
			Model:       "anthropic/claude-sonnet-4-5",
			Isolation:   "inherit",
			Enabled:     true,
		},
		{
			ID:             "agp_proj_explorer",
			Name:           "local-explorer",
			Scope:          "project",
			Mode:           "subagent",
			Runtime:        "native",
			Description:    "Local-only fast repo explorer",
			Model:          "ollama/qwen2.5-coder:32b",
			FallbackModels: []string{"ollama/llama3.2:latest"},
			LocalOnly:      true,
			Isolation:      "worktree",
			Enabled:        true,
		},
	}
	fb.hooks = []desktop.HookView{
		{
			ID:          "hok_proj_fmt",
			Name:        "go-fmt-check",
			Scope:       "project",
			Event:       "PostToolUse",
			Matcher:     "edit_file",
			HandlerType: "command",
			Command:     "gofmt -l .",
			FailMode:    "open",
			SHA256:      "0123456789abcdef0123456789abcdef",
			TrustState:  "held",
			Enabled:     true,
		},
	}
	fb.handlers["thread.get"] = func(_ json.RawMessage) (json.RawMessage, error) {
		return json.RawMessage(`{"id":"thr_desk_1","title":"Main","mode":"normal","state":"idle","cwd":"/repo","messages":[]}`), nil
	}
	var sentText string
	fb.handlers["thread.send"] = func(raw json.RawMessage) (json.RawMessage, error) {
		var p struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(raw, &p)
		sentText = p.Text
		return json.RawMessage(`{}`), nil
	}

	shell.MountWorkspace(w, fb, t.TempDir())

	// 1. Verify Agents and Hooks tabs are mounted and localized.
	tabs := strings.Join(shell.TabTitles(), ",")
	if !strings.Contains(tabs, "Agents") || !strings.Contains(tabs, "Hooks") {
		t.Fatalf("expected Agents and Hooks tabs, got: %s", tabs)
	}

	// 2. AgentsView CRUD: refresh, create heterogeneous provider/model + worktree,
	//    toggle enable/disable, built-in delete refusal, user delete, and import.
	agv := shell.AgentsView()
	if err := agv.Refresh("/repo"); err != nil {
		t.Fatalf("AgentsView.Refresh: %v", err)
	}
	if len(agv.Profiles()) != 2 {
		t.Fatalf("loaded profiles = %d, want 2", len(agv.Profiles()))
	}

	created, err := agv.CreateProfile(desktop.AgentProfileCreateParams{
		Scope:          "user",
		Name:           "go-tdd-worker",
		Description:    "Writes failing tests first",
		Mode:           "subagent",
		Runtime:        "native",
		Model:          "openai/o3",
		FallbackModels: []string{"anthropic/claude-sonnet-4-5"},
		LocalOnly:      false,
		Isolation:      "worktree",
		SystemPrompt:   "Write failing tests first.",
	})
	if err != nil {
		t.Fatalf("CreateProfile: %v", err)
	}
	if created.Model != "openai/o3" || created.Isolation != "worktree" {
		t.Fatalf("unexpected created profile: %+v", created)
	}

	if _, err := agv.SetEnabled(created.ID, false); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	if err := agv.DeleteProfile("agp_builtin_build"); err == nil {
		t.Fatal("expected error deleting built-in agent profile")
	}
	if err := agv.DeleteProfile(created.ID); err != nil {
		t.Fatalf("DeleteProfile(user): %v", err)
	}
	imp, err := agv.ImportProfiles(".claude/agents", "project")
	if err != nil || len(imp.Imported) != 1 {
		t.Fatalf("ImportProfiles: res=%+v err=%v", imp, err)
	}

	// 3. HooksView: held badge, SHA-256 trust approval, dry-run tester, create/toggle/delete.
	hkv := shell.HooksView()
	if err := hkv.Refresh("/repo"); err != nil {
		t.Fatalf("HooksView.Refresh: %v", err)
	}
	if hkv.HeldCount() != 1 {
		t.Fatalf("HeldCount = %d, want 1", hkv.HeldCount())
	}
	if !strings.Contains(strings.Join(shell.TabTitles(), ","), "Hooks (1)") {
		t.Fatalf("expected Hooks (1) held badge, got: %v", shell.TabTitles())
	}

	trusted, err := hkv.TrustHook("hok_proj_fmt", "0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("TrustHook: %v", err)
	}
	if trusted.TrustState != "trusted" || fb.trustedHooks["hok_proj_fmt"] != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("unexpected trust result: %+v map=%v", trusted, fb.trustedHooks)
	}
	if hkv.HeldCount() != 0 {
		t.Fatalf("HeldCount after trust = %d, want 0", hkv.HeldCount())
	}

	testRes, err := hkv.TestHook("hok_proj_fmt", "edit_file")
	if err != nil {
		t.Fatalf("TestHook: %v", err)
	}
	if testRes.Decision != "allow" || !strings.Contains(testRes.StdoutRedacted, "gofmt clean") {
		t.Fatalf("unexpected TestHook result: %+v", testRes)
	}
	if _, ok := hkv.LastTestResult("hok_proj_fmt"); !ok {
		t.Fatal("LastTestResult not stored")
	}

	newHook, err := hkv.CreateHook(desktop.HookCreateParams{
		Scope:       "user",
		Name:        "pre-commit-prompt",
		Event:       "PreToolUse",
		Matcher:     "run_command",
		HandlerType: "prompt",
		Model:       "ollama/qwen2.5-coder:32b",
		LocalOnly:   true,
		FailMode:    "closed",
	})
	if err != nil {
		t.Fatalf("CreateHook: %v", err)
	}
	if _, err := hkv.SetEnabled(newHook.ID, false); err != nil {
		t.Fatalf("Hook SetEnabled: %v", err)
	}
	if err := hkv.DeleteHook(newHook.ID); err != nil {
		t.Fatalf("DeleteHook: %v", err)
	}

	// 4. Slash commands `/agents`, `/hooks`, `/agent <name>`, and `@agent:<name>` delegation.
	tv := shell.ThreadsView()
	if err := tv.OpenThread("thr_desk_1"); err != nil {
		t.Fatalf("OpenThread: %v", err)
	}

	if err := tv.SendPrompt("/agents"); err != nil {
		t.Fatalf("SendPrompt(/agents): %v", err)
	}
	if err := tv.SendPrompt("/hooks"); err != nil {
		t.Fatalf("SendPrompt(/hooks): %v", err)
	}
	if err := tv.SendPrompt("/agent local-explorer"); err != nil {
		t.Fatalf("SendPrompt(/agent local-explorer): %v", err)
	}
	if fb.activeAgentSet["thr_desk_1"] != "local-explorer" {
		t.Fatalf("activeAgentSet[thr_desk_1] = %q, want local-explorer", fb.activeAgentSet["thr_desk_1"])
	}
	if err := tv.SendPrompt("@agent:local-explorer inspect internal/hooks"); err != nil {
		t.Fatalf("SendPrompt(@agent:...): %v", err)
	}
	if !strings.Contains(sentText, "delegate_subagent") || !strings.Contains(sentText, "local-explorer") {
		t.Fatalf("expected @agent expansion in sentText, got %q", sentText)
	}

	// 5. Context Usage modal renders active agent profile and delegated subagent with worktree jump (REQ-AGP-006).
	ctxObj := fyneapp.BuildContextUsageContentWithActions(
		desktop.ContextUsageView{
			ThreadID:     "thr_desk_1",
			AgentProfile: "build",
			Model:        "anthropic/claude-sonnet-4-5",
			WindowTokens: 200_000,
			UsedTokens:   20_000,
			Subagents: []desktop.ContextSubagentView{
				{
					ThreadID:     "thr_sub_1",
					AgentProfile: "local-explorer",
					Model:        "ollama/qwen2.5-coder:32b",
					WorktreeID:   "wt_sub_01",
					State:        "completed",
					TokensUsed:   3400,
				},
			},
		},
		nil,
		nil,
		func(_ string) {},
	)
	if ctxObj == nil {
		t.Fatal("BuildContextUsageContentWithActions returned nil")
	}
}
