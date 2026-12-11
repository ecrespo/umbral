package agents

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	ctxdomain "github.com/ecrespo/umbral/internal/context/domain"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

type fakeInspectGatherer struct {
	rules []ctxdomain.RulesFile
	git   *ctxdomain.GitContext
}

func (f fakeInspectGatherer) Rules(_ context.Context, _ string) ([]ctxdomain.RulesFile, error) {
	return f.rules, nil
}

func (f fakeInspectGatherer) Git(_ context.Context, _ string) (*ctxdomain.GitContext, error) {
	return f.git, nil
}

func (f fakeInspectGatherer) Attach(_ context.Context, _ string, ref ctxdomain.Ref) (ctxdomain.Attachment, error) {
	return ctxdomain.Attachment{Kind: ref.Kind, Ref: ref.Ref, Content: "notes content for " + ref.Ref}, nil
}

type fakeInspectSkills struct {
	entries []ctxdomain.CatalogEntry
}

func (f fakeInspectSkills) Catalog(_ context.Context) ([]ctxdomain.CatalogEntry, error) {
	return f.entries, nil
}

type fakeInspectWSContext struct {
	items []ports.WorkspaceContextItem
}

func (f fakeInspectWSContext) ListWorkspaceContext(_ context.Context, _ string) ([]ports.WorkspaceContextItem, error) {
	return f.items, nil
}

func TestInspectContextBreakdownCategoriesAndFiles_REQ_CTX_008(t *testing.T) {
	t.Parallel()
	ctx := t.Context()

	repoDir := t.TempDir()
	agentsMD := filepath.Join(repoDir, "AGENTS.md")
	extraDir := filepath.Join(repoDir, "extra")
	notesMD := filepath.Join(repoDir, "notes.md")

	rig := newRig(t)
	rig.tools.tools["read_file"] = &fakeTool{risk: secdomain.RiskReadOnly}
	rig.tools.tools["mcp_github_list_prs"] = &fakeTool{risk: secdomain.RiskNetwork}
	rig.models.window = 200_000
	rig.rt.cfg.Context = fakeInspectGatherer{
		rules: []ctxdomain.RulesFile{{Path: agentsMD, Content: "line1\nline2\nline3\n"}},
		git:   &ctxdomain.GitContext{Root: repoDir, Branch: "develop", Status: " M a.go"},
	}
	rig.rt.cfg.Skills = fakeInspectSkills{
		entries: []ctxdomain.CatalogEntry{
			{Name: "umbral-core-guide", Description: "Core guide for Umbral architecture and shortcuts."},
		},
	}
	rig.rt.cfg.WorkspaceContext = fakeInspectWSContext{
		items: []ports.WorkspaceContextItem{
			{ID: "wci_1", Kind: "folder", Path: extraDir, Label: "extra", WriteApproved: true},
			{ID: "wci_2", Kind: "file", Path: notesMD, Label: "notes.md"},
		},
	}
	rig.rt.cfg.CompactThresholdTokens = 100_000

	th := rig.thread(t, domain.CreateParams{
		Workspace:    "w1",
		Cwd:          repoDir,
		Title:        "inspect me",
		Model:        "google/gemini-2.5-pro",
		ModelClass:   "code",
		BudgetTokens: 400_000,
	})
	rig.store.messages = append(rig.store.messages,
		domain.Message{ID: "msg_u1", ThreadID: th.ID, Role: domain.RoleUser, Content: "Please inspect our architecture and list PRs."},
		domain.Message{ID: "msg_a1", ThreadID: th.ID, Role: domain.RoleAssistant, Content: "Sure, checking read_file and PRs now."},
	)
	if err := rig.store.SaveToolCall(ctx, domain.ToolCall{
		ID:        "tc_1",
		ThreadID:  th.ID,
		MessageID: "msg_a1",
		Tool:      "read_file",
		Args:      json.RawMessage(`{"path":"AGENTS.md"}`),
		Status:    domain.ToolOK,
		Result:    "contents of AGENTS.md",
	}); err != nil {
		t.Fatalf("SaveToolCall: %v", err)
	}

	res, err := rig.rt.InspectContext(ctx, th.ID)
	if err != nil {
		t.Fatalf("InspectContext: %v", err)
	}
	if res.ThreadID != th.ID || res.Model != "google/gemini-2.5-pro" || res.WindowTokens != 200_000 {
		t.Fatalf("unexpected header: %+v", res)
	}
	if !res.AutoCompactConfigured || res.AutoCompactTokens <= 0 || res.AutoCompactTokens >= res.WindowTokens {
		t.Fatalf("unexpected auto-compact fields: %+v", res)
	}
	if res.UsedTokens <= 0 || res.FreeTokens != res.WindowTokens-res.UsedTokens {
		t.Fatalf("used=%d free=%d window=%d", res.UsedTokens, res.FreeTokens, res.WindowTokens)
	}

	byKey := map[string]ports.ContextCategory{}
	for _, cat := range res.Categories {
		byKey[cat.Key] = cat
	}
	for _, reqKey := range []string{"user_messages", "agent_responses", "tool_calls", "system_prompt", "system_tools", "rules", "workspace", "skills", "mcp_tools", "free_space"} {
		cat, ok := byKey[reqKey]
		if !ok {
			t.Fatalf("missing category %q in %+v", reqKey, res.Categories)
		}
		if cat.Tokens <= 0 {
			t.Fatalf("category %q expected >0 tokens, got %+v", reqKey, cat)
		}
	}
	if len(res.SkillFiles) != 1 || res.SkillFiles[0].Name != "umbral-core-guide" || res.SkillFiles[0].Tokens <= 0 {
		t.Fatalf("unexpected skill files: %+v", res.SkillFiles)
	}
	if len(res.SystemFiles) != 1 || res.SystemFiles[0].Path != agentsMD || res.SystemFiles[0].Lines != 3 {
		t.Fatalf("unexpected system files: %+v", res.SystemFiles)
	}
	if len(res.WorkspaceFiles) != 2 || res.WorkspaceFiles[0].Detail != "RW" {
		t.Fatalf("unexpected workspace files: %+v", res.WorkspaceFiles)
	}

	// Validation: missing thread_id fails with ErrValidation.
	if _, err := rig.rt.InspectContext(ctx, ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("empty thread_id err = %v, want ErrValidation", err)
	}
}
