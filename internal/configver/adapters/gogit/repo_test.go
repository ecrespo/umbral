package gogit_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	git "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"

	"github.com/ecrespo/umbral/internal/configver"
	"github.com/ecrespo/umbral/internal/configver/adapters/gogit"
	"github.com/ecrespo/umbral/internal/configver/domain"
)

// TestConfigVersioningLocalOnlyAllowlistAndZeroSecrets_REQ_CFG_001 verifies:
//   - strictly local pure-Go Git repo initialization (zero remotes, refuses any configured remote);
//   - allowlist-only staging (non-allowlisted files like tokens/db/notes are never committed);
//   - zero-secret gate via Umbral's active redactor (refuses plaintext API keys);
//   - history, unified diff, no-op snapshot on clean state, and atomic rollback with validation.
func TestConfigVersioningLocalOnlyAllowlistAndZeroSecrets_REQ_CFG_001(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	cfgPath := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(cfgPath, []byte("[desktop]\ntheme = \"Umbral Dark\"\n"), 0o600); err != nil {
		t.Fatalf("write config.toml: %v", err)
	}
	// Place non-allowlisted sensitive/stray files in the same directory.
	if err := os.WriteFile(filepath.Join(dir, "token"), []byte("super-secret-runtime-token"), 0o600); err != nil {
		t.Fatalf("write token: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "umbral.db"), []byte("sqlite-bytes"), 0o600); err != nil {
		t.Fatalf("write db: %v", err)
	}

	svc := configver.New(configver.Config{
		Dir:  dir,
		Repo: gogit.New(dir),
	})
	if err := svc.Init(ctx); err != nil {
		t.Fatalf("Init: %v", err)
	}
	hasRemotes, err := svc.HasRemotes(ctx)
	if err != nil || hasRemotes {
		t.Fatalf("HasRemotes = (%v, %v), want (false, nil)", hasRemotes, err)
	}

	// Snapshot 1: commits only allowlisted files (.gitignore, config.toml).
	snap1, err := svc.Snapshot(ctx, "initial config", "umbral")
	if err != nil {
		t.Fatalf("Snapshot 1: %v", err)
	}
	if !snap1.Created || snap1.Revision.Hash == "" {
		t.Fatalf("snap1 = %+v, want created commit", snap1)
	}
	for _, f := range snap1.Revision.Files {
		if f == "token" || f == "umbral.db" {
			t.Fatalf("non-allowlisted file %q was committed!", f)
		}
	}

	// Snapshot again with no changes -> Created == false.
	noop, err := svc.Snapshot(ctx, "no changes", "umbral")
	if err != nil {
		t.Fatalf("noop Snapshot: %v", err)
	}
	if noop.Created {
		t.Fatalf("expected Created=false when no files changed, got %+v", noop)
	}

	// Snapshot 2: modify config.toml and add rules/custom.toml.
	if err := os.MkdirAll(filepath.Join(dir, "rules"), 0o700); err != nil {
		t.Fatalf("mkdir rules: %v", err)
	}
	if err := os.WriteFile(cfgPath, []byte("[desktop]\ntheme = \"Nord\"\n"), 0o600); err != nil {
		t.Fatalf("update config.toml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rules", "custom.toml"), []byte("version = 1\n"), 0o600); err != nil {
		t.Fatalf("write rules/custom.toml: %v", err)
	}
	snap2, err := svc.Snapshot(ctx, "switch theme to Nord", "umbral")
	if err != nil {
		t.Fatalf("Snapshot 2: %v", err)
	}
	if !snap2.Created || snap2.Revision.Hash == snap1.Revision.Hash {
		t.Fatalf("snap2 = %+v, want distinct new commit", snap2)
	}

	// History lists both commits newest-first.
	hist, err := svc.History(ctx, 10)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(hist) != 2 || hist[0].Hash != snap2.Revision.Hash || hist[1].Hash != snap1.Revision.Hash {
		t.Fatalf("History = %+v, want [snap2, snap1]", hist)
	}

	// Diff between snap1 and snap2 shows theme change.
	diff, err := svc.Diff(ctx, snap1.Revision.ShortHash, snap2.Revision.ShortHash)
	if err != nil {
		t.Fatalf("Diff: %v", err)
	}
	if !strings.Contains(diff.Diff, "Umbral Dark") || !strings.Contains(diff.Diff, "Nord") {
		t.Fatalf("unexpected diff:\n%s", diff.Diff)
	}

	// Zero-secret gate: placing a plaintext OpenAI/GitHub secret in models.toml must be refused!
	modelsPath := filepath.Join(dir, "models.toml")
	leaky := "api_key = \"sk-proj-1234567890abcdefghijklmnopqrstuvwxyz1234567890\"\n"
	if err := os.WriteFile(modelsPath, []byte(leaky), 0o600); err != nil {
		t.Fatalf("write leaky models.toml: %v", err)
	}
	if _, err := svc.Snapshot(ctx, "should fail secret gate", "umbral"); !errors.Is(err, domain.ErrSecretDetected) {
		t.Fatalf("expected ErrSecretDetected for plaintext secret, got %v", err)
	}
	_ = os.Remove(modelsPath)

	// Rollback to snap1 restores config.toml and removes rules/custom.toml, creating commit 3.
	rb, err := svc.Rollback(ctx, snap1.Revision.ShortHash, "user")
	if err != nil {
		t.Fatalf("Rollback: %v", err)
	}
	if !rb.Created {
		t.Fatalf("expected rollback commit to be created")
	}
	restored, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read restored config.toml: %v", err)
	}
	if !strings.Contains(string(restored), "Umbral Dark") {
		t.Fatalf("restored config.toml = %q, want Umbral Dark", string(restored))
	}
	if _, err := os.Stat(filepath.Join(dir, "rules", "custom.toml")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rules/custom.toml should have been removed on rollback, stat err = %v", err)
	}

	// Local-only guard: if someone manually adds a git remote to .git/config, Snapshot refuses it.
	rawRepo, err := git.PlainOpen(dir)
	if err != nil {
		t.Fatalf("PlainOpen: %v", err)
	}
	if _, err := rawRepo.CreateRemote(&gitconfig.RemoteConfig{
		Name: "origin",
		URLs: []string{"https://github.com/example/forbidden.git"},
	}); err != nil {
		t.Fatalf("CreateRemote: %v", err)
	}
	if _, err := svc.Snapshot(ctx, "must fail with remote", "umbral"); !errors.Is(err, domain.ErrRemoteForbidden) {
		t.Fatalf("expected ErrRemoteForbidden when remote exists, got %v", err)
	}
}

func TestSnapshotNeverDeletesSymlinkedConfig_REQ_CFG_001(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(cfgPath, []byte("[desktop]\ntheme = \"Umbral Dark\"\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	svc := configver.New(configver.Config{Dir: dir, Repo: gogit.New(dir)})
	if _, err := svc.Snapshot(ctx, "initial", "umbral"); err != nil {
		t.Fatalf("initial snapshot: %v", err)
	}

	// Replace config.toml with a dotfiles symlink and run Snapshot again.
	target := filepath.Join(t.TempDir(), "dotfiles-config.toml")
	if err := os.WriteFile(target, []byte("[desktop]\ntheme = \"Nord\"\n"), 0o600); err != nil {
		t.Fatalf("write target: %v", err)
	}
	if err := os.Remove(cfgPath); err != nil {
		t.Fatalf("remove config: %v", err)
	}
	if err := os.Symlink(target, cfgPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := svc.Snapshot(ctx, "after symlink", "umbral"); err != nil {
		t.Fatalf("snapshot after symlink: %v", err)
	}
	info, err := os.Lstat(cfgPath)
	if err != nil {
		t.Fatalf("symlink was deleted by Snapshot: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("config.toml is no longer a symlink: mode=%v", info.Mode())
	}
}
