// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// WordPressRewrite is a rewrite of a site's WordPress addresses after a
// domain change (ADR-0080 part 6): From, the old primary domain, becomes
// URL, the site's new address. It is due until it succeeded; a failed one
// keeps its Error and the Dump written before it.
type WordPressRewrite struct {
	Site        string
	From        string
	URL         string
	RequestedBy int64
	RequestedAt time.Time
	Error       string
	Dump        string
	FailedAt    time.Time
}

// SetWordPressRewrite stores the rewrite of a site, replacing the one
// there was; ErrNotFound for an unknown site.
func (s *Store) SetWordPressRewrite(ctx context.Context, name, from, url string, actor int64, now time.Time) error {
	var by any
	if actor > 0 {
		by = actor
	}

	res, err := s.w.ExecContext(ctx, `INSERT INTO site_wordpress_rewrites (site_id, from_domain, to_url, requested_by, requested_at)
		SELECT id, ?, ?, ?, ? FROM sites WHERE name = ?
		ON CONFLICT (site_id) DO UPDATE SET from_domain = excluded.from_domain, to_url = excluded.to_url,
			requested_by = excluded.requested_by, requested_at = excluded.requested_at, error = '', dump = '', failed_at = 0`,
		from, url, by, now.Unix(), name)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return ErrNotFound
	}

	return nil
}

const wpRewriteColumns = `s.name, r.from_domain, r.to_url, coalesce(r.requested_by, 0), r.requested_at, r.error, r.dump, r.failed_at`

func scanWordPressRewrite(r scanner) (WordPressRewrite, error) {
	var (
		w          WordPressRewrite
		at, failed int64
	)

	if err := r.Scan(&w.Site, &w.From, &w.URL, &w.RequestedBy, &at, &w.Error, &w.Dump, &failed); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return WordPressRewrite{}, ErrNotFound
		}

		return WordPressRewrite{}, fmt.Errorf("store: %w", err)
	}

	w.RequestedAt, w.FailedAt = time.Unix(at, 0).UTC(), unixOrZero(failed)

	return w, nil
}

// WordPressRewriteOf returns the rewrite of a site or ErrNotFound.
func (s *Store) WordPressRewriteOf(ctx context.Context, name string) (WordPressRewrite, error) {
	return scanWordPressRewrite(s.db.QueryRowContext(ctx, `SELECT `+wpRewriteColumns+`
		FROM site_wordpress_rewrites r JOIN sites s ON s.id = r.site_id WHERE s.name = ?`, name))
}

// WordPressRewrites returns every rewrite, oldest first.
func (s *Store) WordPressRewrites(ctx context.Context) ([]WordPressRewrite, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+wpRewriteColumns+`
		FROM site_wordpress_rewrites r JOIN sites s ON s.id = r.site_id ORDER BY r.requested_at, s.name`)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer rows.Close()

	out := []WordPressRewrite{}

	for rows.Next() {
		w, err := scanWordPressRewrite(rows)
		if err != nil {
			return nil, err
		}

		out = append(out, w)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}

// FailWordPressRewrite records the failure of w, unless the rewrite was
// replaced meanwhile.
func (s *Store) FailWordPressRewrite(ctx context.Context, w WordPressRewrite, msg, dump string, at time.Time) error {
	if len(msg) > 4096 {
		msg = msg[:4096]
	}

	if len(dump) > 100 {
		dump = ""
	}

	_, err := s.w.ExecContext(ctx, `UPDATE site_wordpress_rewrites SET error = ?, dump = ?, failed_at = ?
		WHERE site_id = (SELECT id FROM sites WHERE name = ?) AND from_domain = ? AND to_url = ? AND requested_at = ?`,
		msg, dump, at.Unix(), w.Site, w.From, w.URL, w.RequestedAt.Unix())
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// DeleteWordPressRewrite removes w, unless the rewrite was replaced
// meanwhile. A zero RequestedAt removes the site's rewrite whatever it
// is; it reports whether there was one.
func (s *Store) DeleteWordPressRewrite(ctx context.Context, w WordPressRewrite) (bool, error) {
	q, args := `DELETE FROM site_wordpress_rewrites WHERE site_id = (SELECT id FROM sites WHERE name = ?)`, []any{w.Site}
	if !w.RequestedAt.IsZero() {
		q, args = q+` AND from_domain = ? AND to_url = ? AND requested_at = ?`, append(args, w.From, w.URL, w.RequestedAt.Unix())
	}

	res, err := s.w.ExecContext(ctx, q, args...)
	if err != nil {
		return false, fmt.Errorf("store: %w", err)
	}

	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: %w", err)
	}

	return n > 0, nil
}
