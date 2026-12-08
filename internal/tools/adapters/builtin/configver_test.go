package builtin

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/tools/domain"
	"github.com/ecrespo/umbral/internal/tools/ports"
)

type fakeConfigManager struct {
	dir        string
	revs       []ports.ConfigRevisionInfo
	diff       ports.ConfigDiffInfo
	proposeErr error
	proposed   []string
}

func (f *fakeConfigManager) ConfigDir() string { return f.dir }

func (f *fakeConfigManager) History(_ context.Context, limit int) ([]ports.ConfigRevisionInfo, error) {
	if limit > 0 && limit < len(f.revs) {
		return f.revs[:limit], nil
	}
	return f.revs, nil
}

func (f *fakeConfigManager) Diff(_ context.Context, from, to string) (ports.ConfigDiffInfo, error) {
	return ports.ConfigDiffInfo{From: from, To: to, Diff: f.diff.Diff}, nil
}

func (f *fakeConfigManager) ProposeChange(_ context.Context, file, content, _ string) (ports.ConfigProposeResult, error) {
	if f.proposeErr != nil {
		return ports.ConfigProposeResult{}, f.proposeErr
	}
	f.proposed = append(f.proposed, file+":"+content)
	return ports.ConfigProposeResult{File: file, BeforeRevision: "aaaa1111", AfterRevision: "bbbb2222"}, nil
}

// TestAgentConfigToolsInspectAndProposeWithSnapshots_REQ_CFG_003 verifies:
//   - config_history and config_diff are RiskReadOnly and return local revision info;
//   - config_propose_change is RiskWriteFS targeting Umbral's config dir, forcing VerdictAsk
//     with AllowAlways=false even in auto-edit and full-auto modes;
//   - non-allowlisted paths (e.g. ../secrets) are refused at Action;
//   - Preview renders a unified diff and Run returns before/after snapshot hashes.
func TestAgentConfigToolsInspectAndProposeWithSnapshots_REQ_CFG_003(t *testing.T) {
	cfgDir := t.TempDir()
	workDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte("[desktop]\ntheme = \"Umbral Dark\"\n"), 0o600); err != nil {
		t.Fatalf("seed config.toml: %v", err)
	}
	mgr := &fakeConfigManager{
		dir:  cfgDir,
		revs: []ports.ConfigRevisionInfo{{Hash: "aaaa1111bbbb2222", ShortHash: "aaaa1111", Message: "init", Files: []string{"config.toml"}}},
		diff: ports.ConfigDiffInfo{Diff: "--- a/config.toml\n+++ b/config.toml\n-Umbral Dark\n+Nord\n"},
	}

	env := domain.Env{ThreadID: "thr_1", Cwd: workDir, WriteRoot: workDir, FullAuto: true}

	// 1. config_history is RiskReadOnly.
	histTool := configHistoryTool{mgr: mgr}
	if histTool.Spec().Risk != secdomain.RiskReadOnly {
		t.Fatalf("config_history risk = %s, want read_only", histTool.Spec().Risk)
	}
	hRes, err := histTool.Run(context.Background(), env, json.RawMessage(`{"limit":5}`))
	if err != nil || !strings.Contains(hRes.Text, "aaaa1111") {
		t.Fatalf("config_history Run = (%+v, %v)", hRes, err)
	}

	// 2. config_diff is RiskReadOnly.
	diffTool := configDiffTool{mgr: mgr}
	if diffTool.Spec().Risk != secdomain.RiskReadOnly {
		t.Fatalf("config_diff risk = %s, want read_only", diffTool.Spec().Risk)
	}
	dRes, err := diffTool.Run(context.Background(), env, json.RawMessage(`{"from":"aaaa1111"}`))
	if err != nil || !strings.Contains(dRes.Text, "+Nord") {
		t.Fatalf("config_diff Run = (%+v, %v)", dRes, err)
	}

	// 3. config_propose_change forces VerdictAsk with AllowAlways=false under UmbralConfig floor.
	propTool := configProposeTool{mgr: mgr}
	raw, _ := json.Marshal(configProposeInput{
		File:    "config.toml",
		Content: "[desktop]\ntheme = \"Nord\"\n",
		Message: "switch theme to Nord",
	})
	act, err := propTool.Action(env, raw)
	if err != nil {
		t.Fatalf("Action: %v", err)
	}
	pol := secdomain.Policy{
		Destructive:     secdomain.DefaultDestructivePatterns,
		ProtectedWrites: []string{realPath(cfgDir)},
	}
	for _, mode := range []secdomain.Mode{secdomain.ModeNormal, secdomain.ModeAutoEdit, secdomain.ModeFullAuto} {
		dec := pol.Decide(act, mode, nil, false)
		if dec.Verdict != secdomain.VerdictAsk || dec.AllowAlways {
			t.Fatalf("mode %s: decision = %+v, want VerdictAsk with AllowAlways=false", mode, dec)
		}
	}

	// Non-allowlisted path refused before policy even runs.
	badRaw, _ := json.Marshal(configProposeInput{File: "../escape.toml", Content: "x = 1", Message: "bad"})
	if _, err := propTool.Action(env, badRaw); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for traversal path, got %v", err)
	}

	// Preview produces a unified diff.
	prev, err := propTool.Preview(context.Background(), env, raw)
	if err != nil || !strings.Contains(prev, "Nord") {
		t.Fatalf("Preview = (%q, %v)", prev, err)
	}

	// Run invokes manager and reports before/after local snapshot hashes.
	res, err := propTool.Run(context.Background(), env, raw)
	if err != nil || !strings.Contains(res.Text, "aaaa1111") || !strings.Contains(res.Text, "bbbb2222") {
		t.Fatalf("Run = (%+v, %v)", res, err)
	}

	// Validation failure from manager propagates cleanly.
	mgr.proposeErr = errors.New("invalid TOML")
	if _, err := propTool.Run(context.Background(), env, raw); err == nil {
		t.Fatal("expected error when validation rejects proposed config")
	}
}
