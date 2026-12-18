// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// The kinds of note a site has (ADR-0099).
const (
	// NoteInternal is read and written by admins and managers only.
	NoteInternal = "internal"
	// NoteAgency is also read and written by the agency of the site.
	NoteAgency = "agency"
)

// SiteNote is one note of a site (ADR-0099). An empty Body is no note.
type SiteNote struct {
	Kind string
	Body string
	// UpdatedBy is the account that saved it last, 0 for a deleted one;
	// UpdatedByName its username, "" then.
	UpdatedBy     int64
	UpdatedByName string
	UpdatedAt     time.Time
}

// SiteNoteOf returns one note of a site; a site without that note gets
// the zero value with Kind set, not ErrNotFound.
func (s *Store) SiteNoteOf(ctx context.Context, siteID int64, kind string) (SiteNote, error) {
	var (
		n    = SiteNote{Kind: kind}
		by   sql.NullInt64
		name sql.NullString
		upd  int64
	)

	err := s.db.QueryRowContext(ctx, `SELECT n.body, n.updated_by, u.username, n.updated_at FROM site_notes n
		LEFT JOIN users u ON u.id = n.updated_by WHERE n.site_id = ? AND n.kind = ?`, siteID, kind).Scan(&n.Body, &by, &name, &upd)
	if errors.Is(err, sql.ErrNoRows) {
		return n, nil
	}

	if err != nil {
		return SiteNote{}, fmt.Errorf("store: %w", err)
	}

	n.UpdatedBy, n.UpdatedByName, n.UpdatedAt = by.Int64, name.String, time.Unix(upd, 0).UTC()

	return n, nil
}

// SetSiteNote saves one note of a site and returns the previous body. An
// empty body deletes the note. by 0 is no account.
func (s *Store) SetSiteNote(ctx context.Context, siteID int64, kind, body string, by int64, now time.Time) (string, error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	var old string

	err = tx.QueryRowContext(ctx, `SELECT body FROM site_notes WHERE site_id = ? AND kind = ?`, siteID, kind).Scan(&old)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("store: %w", err)
	}

	var who any
	if by != 0 {
		who = by
	}

	if body == "" {
		_, err = tx.ExecContext(ctx, `DELETE FROM site_notes WHERE site_id = ? AND kind = ?`, siteID, kind)
	} else {
		_, err = tx.ExecContext(ctx, `INSERT INTO site_notes (site_id, kind, body, updated_by, updated_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (site_id, kind) DO UPDATE SET body = excluded.body, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
			siteID, kind, body, who, now.Unix())
	}

	if err != nil {
		return "", fmt.Errorf("store: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("store: %w", err)
	}

	return old, nil
}

// SiteNoteHeads returns the first chars characters of every note, by site
// id and kind, for the marks of the site list.
func (s *Store) SiteNoteHeads(ctx context.Context, chars int) (map[int64]map[string]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT site_id, kind, substr(body, 1, ?) FROM site_notes`, chars)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer rows.Close()

	out := map[int64]map[string]string{}

	for rows.Next() {
		var (
			id         int64
			kind, body string
		)

		if err := rows.Scan(&id, &kind, &body); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		if out[id] == nil {
			out[id] = map[string]string{}
		}

		out[id][kind] = body
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}
