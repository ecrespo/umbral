package agents

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ecrespo/umbral/internal/agents/adapters/threadstore"
	"github.com/ecrespo/umbral/internal/agents/domain"
	"github.com/ecrespo/umbral/internal/agents/ports"
	"github.com/ecrespo/umbral/internal/store"
)

func TestPublishArtifactConfinementPersistenceAndCascade_REQ_AGT_020(t *testing.T) {
	ctx := t.Context()
	tmp := t.TempDir()
	db, err := store.Open(ctx, store.Options{Path: filepath.Join(tmp, "umbral.db")})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ts, err := threadstore.New(db)
	if err != nil {
		t.Fatalf("threadstore.New: %v", err)
	}

	workDir := filepath.Join(tmp, "work")
	outsideDir := filepath.Join(tmp, "outside")
	artBase := filepath.Join(tmp, "artifacts")
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o700); err != nil {
		t.Fatal(err)
	}

	// Create a presentation HTML deliverable inside workDir and a secret outside workDir.
	deckPath := filepath.Join(workDir, "q4-roadmap.html")
	deckBytes := []byte("<!doctype html><html><body><h1>Q4 Roadmap</h1></body></html>")
	if err := os.WriteFile(deckPath, deckBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	outsideSecret := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideSecret, []byte("top-secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	symlinkEscape := filepath.Join(workDir, "escape-link.txt")
	if err := os.Symlink(outsideSecret, symlinkEscape); err != nil {
		t.Fatal(err)
	}

	r := newRigWith(t, func(cfg *Config) {
		cfg.Store = ts
		cfg.NewID = store.NewID
		cfg.ArtifactsDir = artBase
	}, answer("ok"))

	th, err := r.rt.Create(ctx, domain.CreateParams{Cwd: workDir, Title: "Presentation work"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	// 1. Path traversal escape (`../outside/secret.txt`) must be refused with ErrPermissionDenied.
	if _, err := r.rt.PublishArtifact(ctx, ports.PublishArtifactParams{
		ThreadID: th.ID,
		Path:     "../outside/secret.txt",
	}); !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("traversal publish err = %v, want ErrPermissionDenied", err)
	}

	// 2. Out-of-root symlink inside workDir must also be refused with ErrPermissionDenied.
	if _, err := r.rt.PublishArtifact(ctx, ports.PublishArtifactParams{
		ThreadID: th.ID,
		Path:     "escape-link.txt",
	}); !errors.Is(err, domain.ErrPermissionDenied) {
		t.Fatalf("symlink escape publish err = %v, want ErrPermissionDenied", err)
	}

	// 3. Valid presentation deliverable succeeds, copies immutably under artBase/<thread_id>/,
	// computes exact SHA-256, and emits thread.artifact_created.
	art, err := r.rt.PublishArtifact(ctx, ports.PublishArtifactParams{
		ThreadID: th.ID,
		Path:     "q4-roadmap.html",
		Title:    "Q4 Roadmap Deck",
		Kind:     "presentation",
	})
	if err != nil {
		t.Fatalf("PublishArtifact(valid): %v", err)
	}
	if !strings.HasPrefix(art.ID, "art_") {
		t.Fatalf("artifact ID = %q, want art_ ULID prefix", art.ID)
	}
	wantSum := sha256.Sum256(deckBytes)
	if art.SHA256 != hex.EncodeToString(wantSum[:]) || art.Bytes != int64(len(deckBytes)) || art.Kind != domain.ArtifactKindPresentation || art.MimeType != "text/html" {
		t.Fatalf("unexpected artifact metadata: %+v", art)
	}
	if !strings.HasPrefix(art.StoragePath, filepath.Join(artBase, th.ID)) {
		t.Fatalf("storage_path = %q, want under %q", art.StoragePath, filepath.Join(artBase, th.ID))
	}

	// Removing original source file must NOT break the immutable stored artifact copy.
	if err := os.Remove(deckPath); err != nil {
		t.Fatal(err)
	}
	copied, err := os.ReadFile(art.StoragePath)
	if err != nil || string(copied) != string(deckBytes) {
		t.Fatalf("immutable copy read = (%q, %v), want original deck bytes", string(copied), err)
	}

	// ListArtifacts returns the persisted artifact; bus received thread.artifact_created.
	list, err := r.rt.ListArtifacts(ctx, th.ID)
	if err != nil || len(list) != 1 || list[0].ID != art.ID {
		t.Fatalf("ListArtifacts = (%+v, %v), want [%s]", list, err, art.ID)
	}
	var sawEvent bool
	for _, ev := range r.bus.events() {
		if created, ok := ev.(ports.ThreadArtifactCreated); ok && created.Artifact.ID == art.ID {
			sawEvent = true
		}
	}
	if !sawEvent {
		t.Fatal("expected ThreadArtifactCreated event on bus")
	}

	// 4. Deleting the thread cascades DB rows and removes the artifact directory on disk.
	if deleted, err := r.rt.DeleteThread(ctx, th.ID); err != nil || !deleted {
		t.Fatalf("DeleteThread = (%v, %v)", deleted, err)
	}
	if _, err := os.Stat(art.StoragePath); !os.IsNotExist(err) {
		t.Fatalf("expected artifact file %q deleted on thread.delete", art.StoragePath)
	}
}
