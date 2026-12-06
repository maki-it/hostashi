// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Roles of a server in an instance migration (ADR-0094).
const (
	InstanceSource = "source"
	InstanceTarget = "target"
)

// States of the new server (ADR-0094). Between InstanceImported and
// InstanceClosed the new server holds the old server's sites while DNS
// still points to the old one.
const (
	InstanceImporting = "importing"
	InstanceImported  = "imported"
	// InstanceSitesReady: every site has its account, settings and web
	// state here; files and databases are next.
	InstanceSitesReady = "sites_ready"
	// InstanceCopied: every site's home is here once; the final sync after
	// the freeze copies what changed since.
	InstanceCopied = "copied"
	InstanceClosed = "closed"
)

// InstanceFrozen is the old server's state from Allow migration until
// Cancel or Finish (ADR-0094 Addendum 1): its panel refuses changes, its
// sites keep serving.
const InstanceFrozen = "frozen"

// InstanceFinished is the old server's state after Finish (ADR-0094
// Decision 4, step 5): the new server took over; the old one stays frozen
// and is held like a new server before its close.
const InstanceFinished = "finished"

// InstanceMigration is this server's state of moving an instance, one row
// at most (migration 0087). Actor is a name: the import replaces the
// accounts, and the row survives it.
type InstanceMigration struct {
	Role      string
	State     string
	Peer      string
	Actor     string
	Error     string
	StartedAt time.Time
	UpdatedAt time.Time
}

// InstanceMigrationState returns the row, or ErrNotFound.
func (s *Store) InstanceMigrationState(ctx context.Context) (InstanceMigration, error) {
	var (
		m        InstanceMigration
		from, at int64
	)

	err := s.db.QueryRowContext(ctx, `SELECT role, state, peer, actor, error, started_at, updated_at FROM instance_migration WHERE id = 1`).
		Scan(&m.Role, &m.State, &m.Peer, &m.Actor, &m.Error, &from, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return InstanceMigration{}, ErrNotFound
	}

	if err != nil {
		return InstanceMigration{}, fmt.Errorf("store: %w", err)
	}

	m.StartedAt, m.UpdatedAt = time.Unix(from, 0).UTC(), time.Unix(at, 0).UTC()

	return m, nil
}

// SetInstanceMigrationState writes the row. A row of the same role keeps
// its start time; a row of the other role is replaced.
func (s *Store) SetInstanceMigrationState(ctx context.Context, m InstanceMigration, now time.Time) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO instance_migration (id, role, state, peer, actor, error, started_at, updated_at)
		VALUES (1, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET
			started_at = CASE WHEN role = excluded.role THEN started_at ELSE excluded.started_at END,
			role = excluded.role, state = excluded.state, peer = excluded.peer, actor = excluded.actor,
			error = excluded.error, updated_at = excluded.updated_at`,
		m.Role, m.State, m.Peer, m.Actor, m.Error, now.Unix(), now.Unix())
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// DeleteInstanceMigrationState removes the row; no row is not an error.
func (s *Store) DeleteInstanceMigrationState(ctx context.Context) error {
	if _, err := s.w.ExecContext(ctx, `DELETE FROM instance_migration`); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// InstanceHeld reports whether this server is the new server of an
// instance migration that imported the old panel and is not closed yet
// (ADR-0094). Until then the old server is the live one: the new one
// requests no certificates, runs no cron jobs and sends no operations
// emails. An import that never got applied holds nothing. The old server
// is held once it finished: its sites are served from the new one.
func (s *Store) InstanceHeld(ctx context.Context) (bool, error) {
	m, err := s.InstanceMigrationState(ctx)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	if m.Role == InstanceSource {
		return m.State == InstanceFinished, nil
	}

	return m.Role == InstanceTarget && m.State != InstanceImporting && m.State != InstanceClosed, nil
}

// InstanceIsFrozen reports whether this server is the old server of an
// instance migration whose panel is frozen (ADR-0094 Addendum 1), also
// after Finish.
func (s *Store) InstanceIsFrozen(ctx context.Context) (bool, error) {
	m, err := s.InstanceMigrationState(ctx)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}

	if err != nil {
		return false, err
	}

	return m.Role == InstanceSource && (m.State == InstanceFrozen || m.State == InstanceFinished), nil
}

// ForgetCerts drops the certificates of sites and parked domains whose
// pair did not reach this server in an instance migration (ADR-0094): the
// dates and names go, the source stays, so a Let's Encrypt certificate is
// requested again after the close and an own one waits for an upload.
func (s *Store) ForgetCerts(ctx context.Context, sites []string, parked []int64, now time.Time) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	for _, name := range sites {
		if _, err := tx.ExecContext(ctx, `UPDATE sites SET tls_domains = '', tls_not_after = 0, tls_live = 0, updated_at = ? WHERE name = ?`, now.Unix(), name); err != nil {
			return fmt.Errorf("store: %w", err)
		}
	}

	for _, id := range parked {
		if _, err := tx.ExecContext(ctx, `UPDATE parked_domains SET tls_not_after = 0, tls_live = 0, updated_at = ? WHERE id = ?`, now.Unix(), id); err != nil {
			return fmt.Errorf("store: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}
