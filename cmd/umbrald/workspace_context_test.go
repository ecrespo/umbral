package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/api"
	"github.com/ecrespo/umbral/internal/store"
)

func TestDaemonWorkspaceContextProtectedAndImageValidation_REQ_WS_010(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "data", "umbral.db")
	settingsPath := filepath.Join(tmp, "config", "config.toml")
	socketPath := filepath.Join(tmp, "run", "umbral.sock")
	sshDir := filepath.Join(tmp, "home", ".ssh")
	for _, d := range []string{filepath.Dir(dbPath), filepath.Dir(settingsPath), filepath.Dir(socketPath), sshDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	db, err := store.Open(t.Context(), store.Options{Path: dbPath})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	if _, err := db.DB().ExecContext(t.Context(),
		`INSERT INTO workspaces(id, label, cwd, order_index, created_at) VALUES ('w1', 'main', ?, 0, 1757592000000)`, tmp); err != nil {
		t.Fatalf("insert workspace: %v", err)
	}

	svc := &workspaceContextAPI{
		db:            db,
		protectedDirs: protectedWriteDirs(settingsPath, dbPath, socketPath, filepath.Join(tmp, "home")),
	}

	// Valid repo folder attaches with write_approved=false by default.
	repoDir := filepath.Join(tmp, "repo-alpha")
	if err := os.MkdirAll(repoDir, 0o750); err != nil {
		t.Fatalf("mkdir repoDir: %v", err)
	}
	added, err := svc.Add(t.Context(), api.WorkspaceContextAddParams{
		WorkspaceID: "w1",
		Kind:        store.WorkspaceContextKindFolder,
		Path:        repoDir,
	})
	if err != nil {
		t.Fatalf("Add valid folder: %v", err)
	}
	if added.WriteApproved {
		t.Fatalf("new folder WriteApproved = true, want false")
	}

	// Protected directories, root, and missing paths are rejected.
	for _, tc := range []struct {
		path string
		want string
	}{
		{string(filepath.Separator), "filesystem root"},
		{filepath.Dir(settingsPath), "protected"},
		{sshDir, "protected"},
		{filepath.Join(tmp, "missing-dir"), "does not exist"},
	} {
		_, err := svc.Add(t.Context(), api.WorkspaceContextAddParams{
			WorkspaceID: "w1",
			Kind:        store.WorkspaceContextKindFolder,
			Path:        tc.path,
		})
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("Add(%q) err = %v, want substring %q", tc.path, err, tc.want)
		}
	}

	// SVG image is rejected, PNG image is accepted.
	svgPath := filepath.Join(tmp, "icon.svg")
	if err := os.WriteFile(svgPath, []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), 0o600); err != nil {
		t.Fatalf("write svg: %v", err)
	}
	if _, err := svc.Add(t.Context(), api.WorkspaceContextAddParams{
		WorkspaceID: "w1",
		Kind:        store.WorkspaceContextKindImage,
		Path:        svgPath,
	}); err == nil || !strings.Contains(err.Error(), "SVG") {
		t.Fatalf("Add(svg) err = %v, want SVG rejection", err)
	}

	pngPath := filepath.Join(tmp, "shot.png")
	// Valid minimal PNG signature + IHDR chunk header bytes for magic-byte sniffing.
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0, 0, 0, 13, 'I', 'H', 'D', 'R'}
	if err := os.WriteFile(pngPath, pngBytes, 0o600); err != nil {
		t.Fatalf("write png: %v", err)
	}
	imgItem, err := svc.Add(t.Context(), api.WorkspaceContextAddParams{
		WorkspaceID: "w1",
		Kind:        store.WorkspaceContextKindImage,
		Path:        pngPath,
	})
	if err != nil {
		t.Fatalf("Add(png): %v", err)
	}
	if imgItem.MimeType != "image/png" {
		t.Fatalf("imgItem.MimeType = %q, want image/png", imgItem.MimeType)
	}
}
