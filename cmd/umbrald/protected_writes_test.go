package main

import (
	"log/slog"
	"path/filepath"
	"testing"

	secdomain "github.com/ecrespo/umbral/internal/security/domain"
)

func TestProtectedWritesCoverStateRuntimeAndHomeSecrets_REQ_SEC_025(t *testing.T) {
	t.Parallel()

	home := resolvedAbove(t.TempDir())
	settingsPath := filepath.Join(home, ".config", "umbral", "config.toml")
	dbPath := filepath.Join(home, ".local", "share", "umbral", "umbral.db")
	socketPath := filepath.Join(home, ".run", "umbral", "umbral.sock")

	dirs := protectedWriteDirs(settingsPath, dbPath, socketPath, home)
	active := loadRules(slog.New(slog.DiscardHandler), settingsPath, filepath.Dir(socketPath))
	active.AddProtected(protectedDataPaths(dbPath)...)
	active.AddProtected(dirs...)

	p := active.Policy()
	mustAsk := []string{
		filepath.Join(home, ".config", "umbral", "config.toml"),
		filepath.Join(home, ".local", "share", "umbral", "umbral.db"),
		filepath.Join(home, ".local", "share", "umbral", "umbral.db-wal"),
		filepath.Join(home, ".local", "share", "umbral", "skills", "evil", "SKILL.md"),
		filepath.Join(home, ".local", "share", "umbral", "plugins", "evil", "plugin.toml"),
		filepath.Join(home, ".run", "umbral", "token"),
		filepath.Join(home, ".ssh", "id_ed25519"),
		filepath.Join(home, ".gnupg", "pubring.kbx"),
	}
	for _, target := range mustAsk {
		d := p.Decide(secdomain.Action{
			Tool: "write_file", Risk: secdomain.RiskWriteFS,
			Target: target, Cwd: home, WriteRoot: home,
		}, secdomain.ModeAutoEdit, nil, false)
		if d.Verdict != secdomain.VerdictAsk || d.AllowAlways {
			t.Errorf("protected write %s: got %+v, want ask with AllowAlways=false", target, d)
		}
	}

	// Working directory ~/books stays allowed in auto-edit when WriteRoot is home.
	allowed := filepath.Join(home, "books", "catalog.md")
	d := p.Decide(secdomain.Action{
		Tool: "write_file", Risk: secdomain.RiskWriteFS,
		Target: allowed, Cwd: home, WriteRoot: home,
	}, secdomain.ModeAutoEdit, nil, false)
	if d.Verdict != secdomain.VerdictAllow {
		t.Errorf("work file %s: got %+v, want allow", allowed, d)
	}

	// A thread's own worktree under $XDG_DATA_HOME/umbral/worktrees/ stays writable in auto-edit (REQ-WT-002).
	wtRoot := filepath.Join(home, ".local", "share", "umbral", "worktrees", "repo", "thr_1")
	d = p.Decide(secdomain.Action{
		Tool: "write_file", Risk: secdomain.RiskWriteFS,
		Target: "made.txt", Cwd: wtRoot, WriteRoot: wtRoot,
	}, secdomain.ModeAutoEdit, nil, false)
	if d.Verdict != secdomain.VerdictAllow {
		t.Errorf("worktree file made.txt: got %+v, want allow", d)
	}
}
