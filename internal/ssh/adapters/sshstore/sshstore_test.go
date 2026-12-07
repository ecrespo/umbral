package sshstore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/ecrespo/umbral/internal/ssh/domain"
	"github.com/ecrespo/umbral/internal/store"
)

func TestSSHHostValidationStoreAndConfigDiscovery_REQ_RMT_004(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, err := store.Open(ctx, store.Options{Path: filepath.Join(t.TempDir(), "umbral.db")})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	st := New(db)
	added, err := st.Add(ctx, domain.Host{
		Name:      "prod-api",
		Hostname:  "10.0.1.5",
		Port:      2222,
		Username:  "deploy",
		RemoteCWD: "/srv/api",
		Mode:      domain.ModeDirect,
		CreatedAt: 1700000000000,
	})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if added.ID == "" || added.ID[:4] != "ssh_" {
		t.Fatalf("unexpected ID %q", added.ID)
	}
	if _, err := st.Add(ctx, domain.Host{Name: "prod-api", Hostname: "10.0.1.6", CreatedAt: 1700000000001}); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("duplicate Add err = %v, want ErrConflict", err)
	}

	got, err := st.UpdateFingerprint(ctx, "prod-api", "SHA256:abcdef1234567890abcdef1234567890abcdef12345", 1700000000500)
	if err != nil {
		t.Fatalf("UpdateFingerprint: %v", err)
	}
	if got.KnownHostFingerprint == "" || got.LastConnectedAt != 1700000000500 {
		t.Fatalf("updated host = %+v", got)
	}

	list, err := st.List(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "prod-api" {
		t.Fatalf("List = (%+v, %v)", list, err)
	}

	removed, err := st.Remove(ctx, "prod-api")
	if err != nil || !removed {
		t.Fatalf("Remove = (%v, %v)", removed, err)
	}
	if _, err := st.Get(ctx, "prod-api"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Get after remove = %v, want ErrNotFound", err)
	}
}
