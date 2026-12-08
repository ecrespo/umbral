package main

import (
	"context"
	"log/slog"
	"path/filepath"

	"github.com/ecrespo/umbral/internal/bus"
	"github.com/ecrespo/umbral/internal/recordings"
	"github.com/ecrespo/umbral/internal/recordings/adapters/recstore"
	secdomain "github.com/ecrespo/umbral/internal/security/domain"
	"github.com/ecrespo/umbral/internal/store"
)

func newRecordings(
	ctx context.Context,
	db *store.Store,
	b *bus.Bus,
	redact func(string) secdomain.Redaction,
	logger *slog.Logger,
) (*recordings.Service, error) {
	st, err := recstore.New(db)
	if err != nil {
		return nil, err
	}
	svc, err := recordings.New(recordings.Config{
		Store: st,
		Bus:   b,
		Dir:   filepath.Join(filepath.Dir(db.Path()), "recordings"),
		Redact: func(text string) (string, int) {
			if redact == nil {
				r := secdomain.Redact(text)
				total := 0
				for _, n := range r.Counts {
					total += n
				}
				return r.Text, total
			}
			r := redact(text)
			total := 0
			for _, n := range r.Counts {
				total += n
			}
			return r.Text, total
		},
		NewID:  func() string { return store.NewID(store.PrefixRecording) },
		Logger: logger,
	})
	if err != nil {
		return nil, err
	}
	if err := svc.Recover(ctx); err != nil {
		return nil, err
	}
	svc.StartLoop(ctx)
	return svc, nil
}
