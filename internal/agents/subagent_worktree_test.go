package agents

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	agentdefsdomain "github.com/ecrespo/umbral/internal/agentdefs/domain"
	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	toolsdomain "github.com/ecrespo/umbral/internal/tools/domain"
	toolsports "github.com/ecrespo/umbral/internal/tools/ports"
)

type fakeSubagentWorktrees struct {
	mu           sync.Mutex
	baseDir      string
	created      map[string]ports.Worktree // threadID -> worktree
	byID         map[string]ports.Worktree
	changedFiles map[string][]string
	diffStat     map[string]string
	mergeCalled  int
}

func (w *fakeSubagentWorktrees) Create(_ context.Context, threadID, cwd, _ string) (ports.Worktree, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.created == nil {
		w.created = map[string]ports.Worktree{}
		w.byID = map[string]ports.Worktree{}
	}
	wtPath := filepath.Join(w.baseDir, "wt-"+threadID)
	if err := os.MkdirAll(wtPath, 0o750); err != nil {
		return ports.Worktree{}, err
	}
	wt := ports.Worktree{
		ID:       "wtr_" + threadID,
		Path:     wtPath,
		RepoRoot: cwd,
		Branch:   "umbral/" + threadID,
	}
	w.created[threadID] = wt
	w.byID[wt.ID] = wt
	return wt, nil
}

func (w *fakeSubagentWorktrees) Active(_ context.Context, threadID string) (ports.Worktree, bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	wt, ok := w.created[threadID]
	return wt, ok, nil
}

func (w *fakeSubagentWorktrees) DiffSummary(_ context.Context, worktreeID string) ([]string, string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.changedFiles[worktreeID], w.diffStat[worktreeID], nil
}

// TestSubagentWorktreeIsolationAndNoAutoMerge_REQ_WT_009 verifies REQ-WT-009:
//  1. A subagent profile with `isolation: worktree` (or explicit `isolation: "worktree"`)
//     creates a dedicated git worktree for the child thread before its turn runs.
//  2. Child tools execute with Cwd and WriteRoot strictly confined inside the worktree.
//  3. SubagentResult returns worktree_id, branch, changed_files, and diff_stat.
//  4. The parent's main working copy is untouched and no auto-merge occurs.
func TestSubagentWorktreeIsolationAndNoAutoMerge_REQ_WT_009(t *testing.T) {
	posixLines(t)
	repoRoot := t.TempDir()
	wtBase := t.TempDir()
	mainFile := filepath.Join(repoRoot, "main.go")
	if err := os.WriteFile(mainFile, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	wts := &fakeSubagentWorktrees{
		baseDir:      wtBase,
		changedFiles: map[string][]string{},
		diffStat:     map[string]string{},
	}
	profiles := &fakeProfileRegistry{
		profiles: map[string]agentdefsdomain.Profile{
			"wt-coder": {
				Name:           "wt-coder",
				Mode:           agentdefsdomain.ModeSubagent,
				Runtime:        agentdefsdomain.RuntimeNative,
				Model:          "anthropic/claude-sonnet-4-6",
				PermissionMode: "auto-edit",
				Isolation:      agentdefsdomain.IsolationWorktree,
				SystemPrompt:   "Work only inside your isolated worktree.",
				Enabled:        true,
			},
		},
	}

	tracer := &recordingSpanTracer{}
	var observedCwd, observedWriteRoot string
	r := newRigWith(t, func(cfg *Config) {
		cfg.Profiles = profiles
		cfg.Worktrees = wts
		cfg.Tracer = tracer
	},
		callTool("write_file", `{"path":"feature.go","content":"package main\nfunc Feature() {}\n"}`),
		answer("implemented feature in worktree"),
	)
	r.tools.tools["write_file"] = &fakeTool{
		risk: secdomain.RiskWriteFS,
		runFn: func(_ context.Context, env toolsdomain.Env, _ toolsdomain.Call, _ toolsdomain.Grant) (toolsdomain.Result, error) {
			observedCwd = env.Cwd
			observedWriteRoot = env.WriteRoot
			// Write only inside env.WriteRoot (the isolated worktree).
			if err := os.WriteFile(filepath.Join(env.WriteRoot, "feature.go"), []byte("package main\nfunc Feature() {}\n"), 0o600); err != nil {
				return toolsdomain.Result{}, err
			}
			// Record fake diff summary for the child worktree.
			wts.mu.Lock()
			for id, wt := range wts.byID {
				if wt.Path == env.WriteRoot {
					wts.changedFiles[id] = []string{"feature.go"}
					wts.diffStat[id] = "1 file(s) changed, +2 -0"
				}
			}
			wts.mu.Unlock()
			return toolsdomain.Result{Text: "wrote feature.go", Summary: "wrote feature.go"}, nil
		},
	}

	parent, err := r.rt.Create(t.Context(), domain.CreateParams{
		Cwd:          repoRoot,
		Mode:         secdomain.ModeAutoEdit,
		Model:        "anthropic/claude-opus-4-6",
		BudgetTokens: 10000,
	})
	if err != nil {
		t.Fatalf("Create parent: %v", err)
	}

	res, err := r.rt.DelegateSubagent(t.Context(), toolsports.SubagentRequest{
		ParentThreadID: parent.ID,
		Agent:          "wt-coder",
		Prompt:         "implement Feature in isolated worktree",
	})
	if err != nil {
		t.Fatalf("DelegateSubagent wt-coder: %v", err)
	}

	// Verify worktree metadata returned in SubagentResult.
	if res.WorktreeID == "" || !strings.HasPrefix(res.Branch, "umbral/") {
		t.Fatalf("expected worktree_id and branch in SubagentResult, got %+v", res)
	}
	if len(res.ChangedFiles) != 1 || res.ChangedFiles[0] != "feature.go" || res.DiffStat != "1 file(s) changed, +2 -0" {
		t.Fatalf("expected changed_files and diff_stat, got %+v", res)
	}

	// Verify child tools ran inside the isolated worktree, NOT in repoRoot.
	wt, ok, err := wts.Active(t.Context(), res.ChildThreadID)
	if err != nil || !ok {
		t.Fatalf("expected active worktree for child %s", res.ChildThreadID)
	}
	if observedCwd != wt.Path || observedWriteRoot != wt.Path {
		t.Fatalf("child tool ran in cwd=%q writeRoot=%q, want worktree %q", observedCwd, observedWriteRoot, wt.Path)
	}

	// Verify main working copy was NEVER modified or auto-merged!
	if _, err := os.Stat(filepath.Join(repoRoot, "feature.go")); !os.IsNotExist(err) {
		t.Fatalf("feature.go leaked into parent working copy %s (auto-merge forbidden by REQ-WT-009)", repoRoot)
	}
	if _, err := os.Stat(filepath.Join(wt.Path, "feature.go")); err != nil {
		t.Fatalf("feature.go missing in child worktree %s: %v", wt.Path, err)
	}
	if wts.mergeCalled != 0 {
		t.Fatalf("subagent auto-merged worktree (mergeCalled=%d)", wts.mergeCalled)
	}
}
