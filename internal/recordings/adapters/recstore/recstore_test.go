package recstore

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/ecrespo/umbral/internal/recordings/domain"
	"github.com/ecrespo/umbral/internal/store"
)

func TestRecordingsStoreCRUDAndOrphanFinalization_REQ_REC_005(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, store.Options{Path: filepath.Join(t.TempDir(), "umbral.db")})
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	st, err := New(db)
	if err != nil {
		t.Fatalf("recstore.New: %v", err)
	}

	rec := domain.Recording{
		ID:        store.NewID(store.PrefixRecording),
		Kind:      domain.KindCombined,
		SessionID: "ses_test1",
		ThreadID:  "thr_test1",
		Title:     "demo",
		State:     domain.StateRecording,
		Cols:      120,
		Rows:      40,
		StartedAt: 1000,
	}
	if err := st.Insert(ctx, rec); err != nil {
		t.Fatalf("Insert: %v", err)
	}

	got, err := st.Get(ctx, rec.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.ID != rec.ID || got.Kind != domain.KindCombined || got.CaptureInput {
		t.Fatalf("unexpected record: %+v", got)
	}

	// Simulate daemon restart while recording was active -> FinalizeOrphans stops it cleanly.
	n, err := st.FinalizeOrphans(ctx, 5500)
	if err != nil {
		t.Fatalf("FinalizeOrphans: %v", err)
	}
	if n != 1 {
		t.Fatalf("FinalizeOrphans = %d, want 1", n)
	}
	finalized, err := st.Get(ctx, rec.ID)
	if err != nil {
		t.Fatalf("Get after finalize: %v", err)
	}
	if finalized.State != domain.StateStopped || finalized.EndedAt == nil || *finalized.EndedAt != 5500 || finalized.DurationMS != 4500 {
		t.Fatalf("unexpected finalized record: %+v", finalized)
	}

	list, err := st.List(ctx, domain.ListFilter{SessionID: "ses_test1"})
	if err != nil || len(list) != 1 {
		t.Fatalf("List: len=%d err=%v", len(list), err)
	}

	if err := st.Delete(ctx, rec.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := st.Get(ctx, rec.ID); err == nil {
		t.Fatal("expected ErrNotFound after Delete")
	}
}
