// Package sshstore persists configured direct SSH hosts in SQLite (`ssh_hosts`, migration 0019).
package sshstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/ecrespo/umbral/internal/ssh/domain"
	"github.com/ecrespo/umbral/internal/ssh/ports"
	"github.com/ecrespo/umbral/internal/store"
)

// Store implements ports.Store over Umbral's SQLite database.
type Store struct {
	db *store.Store
}

var _ ports.Store = (*Store)(nil)

// New returns a SQLite-backed SSH host store.
func New(db *store.Store) *Store {
	return &Store{db: db}
}

// Add inserts a new direct SSH host row.
func (s *Store) Add(ctx context.Context, h domain.Host) (domain.Host, error) {
	if h.ID == "" {
		h.ID = store.NewID(store.PrefixSSHHost)
	}
	if h.Port == 0 {
		h.Port = 22
	}
	if h.Mode == "" {
		h.Mode = domain.ModeDirect
	}
	h.Source = domain.SourceSaved
	_, err := s.db.DB().ExecContext(ctx, `
		INSERT INTO ssh_hosts (
			id, name, hostname, port, username, identity_file, remote_cwd, mode,
			known_host_fingerprint, created_at, last_connected_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
		h.ID, h.Name, h.Hostname, h.Port, h.Username, h.IdentityFile, h.RemoteCWD, h.Mode,
		h.KnownHostFingerprint, h.CreatedAt,
	)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return domain.Host{}, fmt.Errorf("%w: %s", domain.ErrConflict, h.Name)
		}
		return domain.Host{}, fmt.Errorf("sshstore: insert %s: %w", h.Name, err)
	}
	return h, nil
}

// Get loads one direct SSH host by alias.
func (s *Store) Get(ctx context.Context, name string) (domain.Host, error) {
	row := s.db.DB().QueryRowContext(ctx, `
		SELECT id, name, hostname, port, username, identity_file, remote_cwd, mode,
		       known_host_fingerprint, created_at, last_connected_at
		FROM ssh_hosts WHERE name = ?`, name)
	h, err := scanHost(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Host{}, fmt.Errorf("%w: %s", domain.ErrNotFound, name)
	}
	if err != nil {
		return domain.Host{}, fmt.Errorf("sshstore: get %s: %w", name, err)
	}
	return h, nil
}

// List returns all saved direct SSH hosts ordered by name.
func (s *Store) List(ctx context.Context) ([]domain.Host, error) {
	rows, err := s.db.DB().QueryContext(ctx, `
		SELECT id, name, hostname, port, username, identity_file, remote_cwd, mode,
		       known_host_fingerprint, created_at, last_connected_at
		FROM ssh_hosts ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("sshstore: list: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []domain.Host
	for rows.Next() {
		h, err := scanHost(rows)
		if err != nil {
			return nil, fmt.Errorf("sshstore: scan: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("sshstore: iterate: %w", err)
	}
	return out, nil
}

// Remove deletes one direct SSH host by alias.
func (s *Store) Remove(ctx context.Context, name string) (bool, error) {
	res, err := s.db.DB().ExecContext(ctx, `DELETE FROM ssh_hosts WHERE name = ?`, name)
	if err != nil {
		return false, fmt.Errorf("sshstore: delete %s: %w", name, err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// UpdateFingerprint records a verified SHA-256 host key fingerprint for name.
func (s *Store) UpdateFingerprint(ctx context.Context, name, fingerprint string, nowMs int64) (domain.Host, error) {
	res, err := s.db.DB().ExecContext(ctx, `
		UPDATE ssh_hosts
		SET known_host_fingerprint = ?, last_connected_at = COALESCE(last_connected_at, ?)
		WHERE name = ?`, fingerprint, nowMs, name)
	if err != nil {
		return domain.Host{}, fmt.Errorf("sshstore: update fingerprint %s: %w", name, err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return domain.Host{}, fmt.Errorf("%w: %s", domain.ErrNotFound, name)
	}
	return s.Get(ctx, name)
}

// TouchConnected updates last_connected_at for name.
func (s *Store) TouchConnected(ctx context.Context, name string, nowMs int64) error {
	_, err := s.db.DB().ExecContext(ctx, `UPDATE ssh_hosts SET last_connected_at = ? WHERE name = ?`, nowMs, name)
	if err != nil {
		return fmt.Errorf("sshstore: touch connected %s: %w", name, err)
	}
	return nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanHost(sc scanner) (domain.Host, error) {
	var h domain.Host
	var lastConn sql.NullInt64
	if err := sc.Scan(
		&h.ID, &h.Name, &h.Hostname, &h.Port, &h.Username, &h.IdentityFile, &h.RemoteCWD, &h.Mode,
		&h.KnownHostFingerprint, &h.CreatedAt, &lastConn,
	); err != nil {
		return domain.Host{}, err
	}
	if lastConn.Valid {
		h.LastConnectedAt = lastConn.Int64
	}
	h.Source = domain.SourceSaved
	h.State = domain.StateDisconnected
	return h, nil
}
