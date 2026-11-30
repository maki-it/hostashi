// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Phases of a move to another storage pool (ADR-0082 addendum 1).
const (
	// MoveCopying: the first pass copies the live site.
	MoveCopying = "copying"
	// MoveStopping: the site is being stopped for the final pass.
	MoveStopping = "stopping"
	// MoveSyncing: the final pass copies what changed.
	MoveSyncing = "syncing"
	// MoveSwitching: the agent puts the copy in place (commit point).
	MoveSwitching = "switching"
	// MoveStarting: the site runs again from its new home.
	MoveStarting = "starting"
	// MoveRetiring: the old home is put aside.
	MoveRetiring = "retiring"
	// MoveAborting: the copy is deleted before the commit point.
	MoveAborting = "aborting"
	// MoveReverting: the switch is undone after the commit point.
	MoveReverting = "reverting"
	// MoveResuming: the move ends without a switch (aborted or
	// reverted); the site runs again from its old home.
	MoveResuming = "resuming"

	MoveDone     = "done"
	MoveFailed   = "failed"
	MoveCanceled = "canceled"
)

// MaxMoveError bounds the stored error text.
const MaxMoveError = 512

// Errors of moves.
var (
	// ErrMoveBusy: a move runs already (one per server).
	ErrMoveBusy = errors.New("store: a move of the site is running")
	// ErrMovePool: the site is not on the pool the move starts from.
	ErrMovePool = errors.New("store: the site is not on the move's pool")
	// ErrMovePast: the move is past its commit point and cannot be
	// canceled any more.
	ErrMovePast = errors.New("store: the move is past its switch")
)

// SiteMove is the last move of a site.
type SiteMove struct {
	SiteID   int64
	FromPool string
	ToPool   string
	Phase    string
	// Job is the agent's job of the running pass, empty between passes.
	Job string
	// CopyStarted is when the first pass started; the final pass copies
	// what changed since then.
	CopyStarted time.Time
	// SyncStarted is when the final pass started, for its time limit.
	SyncStarted time.Time
	// Tries counts the tries of the phase starting.
	Tries int
	// Cancel: an admin asked to cancel the move.
	Cancel bool
	// OldCopy is the old home's name below .hostashi-moved on FromPool.
	OldCopy    string
	Error      string
	StartedBy  int64 // 0: unknown or deleted user
	StartedAt  time.Time
	FinishedAt time.Time // zero while it runs
}

// Running reports whether the move has not ended.
func (m SiteMove) Running() bool { return !MovePhaseEnded(m.Phase) }

// Stopped reports whether the site is stopped for the move: from the
// final pass until it runs again from its new home, or from its old one
// after a revert or abort.
func (m SiteMove) Stopped() bool {
	return slices.Contains([]string{MoveStopping, MoveSyncing, MoveSwitching, MoveReverting}, m.Phase) ||
		m.Phase == MoveAborting && !m.SyncStarted.IsZero()
}

// Committed reports whether the site lives on ToPool: from the phase
// starting on, until a revert ends.
func (m SiteMove) Committed() bool {
	return m.Phase == MoveStarting || m.Phase == MoveRetiring || m.Phase == MoveDone || m.Phase == MoveReverting
}

// MovePhaseEnded reports whether phase is an end state.
func MovePhaseEnded(phase string) bool {
	return phase == MoveDone || phase == MoveFailed || phase == MoveCanceled
}

const moveCols = `site_id, from_pool, to_pool, phase, job, copy_started, sync_started, tries, cancel, old_copy, error, started_by, started_at, finished_at`

func scanMove(sc interface{ Scan(dest ...any) error }) (SiteMove, error) {
	var (
		m                 SiteMove
		by                sql.NullInt64
		copyNs, syncS     int64
		cancel            int
		started, finished int64
	)

	if err := sc.Scan(&m.SiteID, &m.FromPool, &m.ToPool, &m.Phase, &m.Job, &copyNs, &syncS, &m.Tries, &cancel, &m.OldCopy, &m.Error, &by, &started, &finished); err != nil {
		return SiteMove{}, err
	}

	m.StartedBy, m.Cancel = by.Int64, cancel == 1
	m.StartedAt = time.Unix(started, 0).UTC()

	if copyNs != 0 {
		m.CopyStarted = time.Unix(0, copyNs).UTC()
	}

	if syncS != 0 {
		m.SyncStarted = time.Unix(syncS, 0).UTC()
	}

	if finished != 0 {
		m.FinishedAt = time.Unix(finished, 0).UTC()
	}

	return m, nil
}

// SiteMove returns the last move of a site, or ErrNotFound.
func (s *Store) SiteMove(ctx context.Context, siteID int64) (SiteMove, error) {
	m, err := scanMove(s.db.QueryRowContext(ctx, `SELECT `+moveCols+` FROM site_moves WHERE site_id = ?`, siteID))
	if errors.Is(err, sql.ErrNoRows) {
		return SiteMove{}, ErrNotFound
	}

	if err != nil {
		return SiteMove{}, fmt.Errorf("store: %w", err)
	}

	return m, nil
}

// SiteMoves returns the last move of every site.
func (s *Store) SiteMoves(ctx context.Context) ([]SiteMove, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+moveCols+` FROM site_moves ORDER BY site_id`)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer rows.Close()

	var out []SiteMove

	for rows.Next() {
		m, err := scanMove(rows)
		if err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		out = append(out, m)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}

// StartSiteMove records a new move in phase copying, in place of the
// site's last one. It returns ErrMoveBusy while any move runs on the
// server, and ErrMovePool when the site is not on m.FromPool any more.
func (s *Store) StartSiteMove(ctx context.Context, m SiteMove, now time.Time) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	// One move per server at a time: the copy is bound by disk I/O.
	var running int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM site_moves WHERE phase NOT IN (?, ?, ?)`, MoveDone, MoveFailed, MoveCanceled).Scan(&running); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if running > 0 {
		return ErrMoveBusy
	}

	var pool string
	if err := tx.QueryRowContext(ctx, `SELECT pool FROM sites WHERE id = ?`, m.SiteID).Scan(&pool); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if pool != m.FromPool {
		return ErrMovePool
	}

	if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO site_moves (site_id, from_pool, to_pool, phase, started_by, started_at) VALUES (?, ?, ?, ?, ?, ?)`,
		m.SiteID, m.FromPool, m.ToPool, MoveCopying, nullID(m.StartedBy), now.Unix()); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// UpdateSiteMove writes the progress of a move. The site's pool follows
// the phase: it is ToPool from the phase starting on and FromPool again
// once a revert is done, written in the same transaction. finished_at is
// set when the move ends.
func (s *Store) UpdateSiteMove(ctx context.Context, m SiteMove, now time.Time) error {
	if len(m.Error) > MaxMoveError {
		m.Error = m.Error[:MaxMoveError]
	}

	var copyNs, syncS, fini int64
	if !m.CopyStarted.IsZero() {
		copyNs = m.CopyStarted.UnixNano()
	}

	if !m.SyncStarted.IsZero() {
		syncS = m.SyncStarted.Unix()
	}

	if MovePhaseEnded(m.Phase) {
		fini = now.Unix()
	}

	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `UPDATE site_moves SET phase = ?, job = ?, copy_started = ?, sync_started = ?, tries = ?, cancel = ?, old_copy = ?, error = ?, finished_at = ? WHERE site_id = ?`,
		m.Phase, m.Job, copyNs, syncS, m.Tries, boolInt(m.Cancel), m.OldCopy, m.Error, fini, m.SiteID)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	pool := m.FromPool
	if m.Committed() {
		pool = m.ToPool
	}

	if _, err := tx.ExecContext(ctx, `UPDATE sites SET pool = ?, updated_at = ? WHERE id = ? AND pool != ?`, pool, now.Unix(), m.SiteID, pool); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// CancelSiteMove marks a running move to be canceled. It returns
// ErrNotFound without a running move and ErrMovePast once the move is past
// its commit point.
func (s *Store) CancelSiteMove(ctx context.Context, siteID int64) error {
	res, err := s.w.ExecContext(ctx, `UPDATE site_moves SET cancel = 1 WHERE site_id = ? AND phase IN (?, ?, ?)`, siteID, MoveCopying, MoveStopping, MoveSyncing)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 1 {
		return nil
	}

	m, err := s.SiteMove(ctx, siteID)
	if err != nil {
		return err
	}

	if !m.Running() {
		return ErrNotFound
	}

	return ErrMovePast
}
