// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrPageInUse means a site still names the page.
var ErrPageInUse = errors.New("store: a site uses this page")

// StatusPage is an uploaded maintenance or parking page (ADR-0027) without
// its file contents.
type StatusPage struct {
	ID        int64
	Name      string
	Kind      string
	Digest    string
	Files     []StatusPageFile // sorted by path
	Sites     []string         // sites that name the page, sorted
	Parked    []string         // parked domains that show the page, sorted
	CreatedAt time.Time
	UpdatedAt time.Time
}

// StatusPageFile is one file of a page.
type StatusPageFile struct {
	Path string
	Size int
}

// CreateStatusPage stores a new page with its files.
func (s *Store) CreateStatusPage(ctx context.Context, name, kind, digest string, files map[string][]byte, now time.Time) (int64, error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `INSERT INTO status_pages (name, kind, digest, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		name, kind, digest, now.Unix(), now.Unix())
	if err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}

	if err := insertPageFiles(ctx, tx, id, files); err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}

	return id, nil
}

func insertPageFiles(ctx context.Context, tx *sql.Tx, id int64, files map[string][]byte) error {
	for p, b := range files {
		if b == nil {
			b = []byte{}
		}

		if _, err := tx.ExecContext(ctx, `INSERT INTO status_page_files (page_id, path, content) VALUES (?, ?, ?)`, id, p, b); err != nil {
			return fmt.Errorf("store: %w", err)
		}
	}

	return nil
}

// UpdateStatusPage renames a page (name != ""), changes its kind
// (kind != "") and replaces its files (files != nil). Sites and parked
// domains rely on the kind, so a new kind needs a page nothing names:
// ErrPageInUse otherwise.
func (s *Store) UpdateStatusPage(ctx context.Context, id int64, name, kind, digest string, files map[string][]byte, now time.Time) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	var cur string
	if err := tx.QueryRowContext(ctx, `SELECT kind FROM status_pages WHERE id = ?`, id).Scan(&cur); errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if kind != "" && kind != cur {
		if n, err := pageUses(ctx, tx, id); err != nil {
			return err
		} else if n > 0 {
			return ErrPageInUse
		}

		if err := clearDefault(ctx, tx, id); err != nil {
			return err
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE status_pages SET name = coalesce(nullif(?, ''), name), kind = coalesce(nullif(?, ''), kind), digest = coalesce(nullif(?, ''), digest), updated_at = ? WHERE id = ?`,
		name, kind, digest, now.Unix(), id); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if files != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM status_page_files WHERE page_id = ?`, id); err != nil {
			return fmt.Errorf("store: %w", err)
		}

		if err := insertPageFiles(ctx, tx, id, files); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// DeleteStatusPage removes a page that no site names.
func (s *Store) DeleteStatusPage(ctx context.Context, id int64) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	n, err := pageUses(ctx, tx, id)
	if err != nil {
		return err
	}

	if n > 0 {
		return ErrPageInUse
	}

	if err := clearDefault(ctx, tx, id); err != nil {
		return err
	}

	res, err := tx.ExecContext(ctx, `DELETE FROM status_pages WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// defaultPageKey is the setting that holds the default page of a kind
// (ADR-0027 addendum 3): the id of a stored page as a JSON number. No
// setting means the built-in page of that kind.
func defaultPageKey(kind string) string { return "status_pages.default." + kind }

// clearDefault drops page id as the default of any kind, so its kind falls
// back to the built-in page.
func clearDefault(ctx context.Context, tx *sql.Tx, id int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key IN (?, ?) AND value = ?`,
		defaultPageKey("maintenance"), defaultPageKey("parking"), strconv.FormatInt(id, 10)); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// DefaultStatusPage returns the stored page that is the default of kind,
// or 0 for the built-in page.
func (s *Store) DefaultStatusPage(ctx context.Context, kind string) (int64, error) {
	var id int64

	err := s.db.QueryRowContext(ctx, `SELECT p.id FROM settings s JOIN status_pages p ON p.id = CAST(s.value AS INTEGER) AND p.kind = ? WHERE s.key = ?`,
		kind, defaultPageKey(kind)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}

	if err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}

	return id, nil
}

// SetDefaultStatusPage makes page id the default of kind; id 0 makes it
// the built-in page again. A page that does not exist or has another kind
// is ErrNotFound.
func (s *Store) SetDefaultStatusPage(ctx context.Context, kind string, id int64) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	if id == 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, defaultPageKey(kind)); err != nil {
			return fmt.Errorf("store: %w", err)
		}
	} else {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM status_pages WHERE id = ? AND kind = ?`, id, kind).Scan(&n); err != nil {
			return fmt.Errorf("store: %w", err)
		}

		if n == 0 {
			return ErrNotFound
		}

		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
			defaultPageKey(kind), strconv.FormatInt(id, 10)); err != nil {
			return fmt.Errorf("store: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// pageUses counts the sites and parked domains that name page id.
func pageUses(ctx context.Context, tx *sql.Tx, id int64) (int, error) {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM sites WHERE maintenance_page = ? OR disabled_page = ?) + (SELECT count(*) FROM parked_domains WHERE page = ?)`, id, id, id).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}

	return n, nil
}

// StatusPages returns all uploaded pages sorted by name.
func (s *Store) StatusPages(ctx context.Context) ([]StatusPage, error) {
	return s.statusPages(ctx, `SELECT id, name, kind, digest, created_at, updated_at FROM status_pages ORDER BY name, id`)
}

// StatusPageByID returns one page or ErrNotFound.
func (s *Store) StatusPageByID(ctx context.Context, id int64) (StatusPage, error) {
	out, err := s.statusPages(ctx, `SELECT id, name, kind, digest, created_at, updated_at FROM status_pages WHERE id = ?`, id)
	if err != nil {
		return StatusPage{}, err
	}

	if len(out) == 0 {
		return StatusPage{}, ErrNotFound
	}

	return out[0], nil
}

func (s *Store) statusPages(ctx context.Context, query string, args ...any) ([]StatusPage, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	var out []StatusPage

	for rows.Next() {
		var (
			p        StatusPage
			cre, upd int64
		)

		if err := rows.Scan(&p.ID, &p.Name, &p.Kind, &p.Digest, &cre, &upd); err != nil {
			_ = rows.Close()

			return nil, fmt.Errorf("store: %w", err)
		}

		p.CreatedAt, p.UpdatedAt = time.Unix(cre, 0).UTC(), time.Unix(upd, 0).UTC()
		out = append(out, p)
	}

	if err := rows.Err(); err != nil {
		_ = rows.Close()

		return nil, fmt.Errorf("store: %w", err)
	}

	_ = rows.Close()

	for i := range out {
		if err := s.pageDetails(ctx, &out[i]); err != nil {
			return nil, err
		}
	}

	return out, nil
}

func (s *Store) pageDetails(ctx context.Context, p *StatusPage) error {
	rows, err := s.db.QueryContext(ctx, `SELECT path, length(content) FROM status_page_files WHERE page_id = ? ORDER BY path`, p.ID)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	p.Files = []StatusPageFile{}

	for rows.Next() {
		var f StatusPageFile
		if err := rows.Scan(&f.Path, &f.Size); err != nil {
			_ = rows.Close()

			return fmt.Errorf("store: %w", err)
		}

		p.Files = append(p.Files, f)
	}

	if err := rows.Err(); err != nil {
		_ = rows.Close()

		return fmt.Errorf("store: %w", err)
	}

	_ = rows.Close()

	if p.Sites, err = s.names(ctx, `SELECT name FROM sites WHERE maintenance_page = ? OR disabled_page = ? ORDER BY name`, p.ID, p.ID); err != nil {
		return err
	}

	p.Parked, err = s.names(ctx, `SELECT domain FROM parked_domains WHERE page = ? ORDER BY domain`, p.ID)

	return err
}

func (s *Store) names(ctx context.Context, query string, args ...any) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer rows.Close()

	out := []string{}

	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		out = append(out, n)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}

// StatusPageFile returns the content of one file of a page in the version
// digest, or ErrNotFound if the page, that version or the file is missing.
func (s *Store) StatusPageFile(ctx context.Context, id int64, digest, path string) ([]byte, error) {
	var b []byte

	err := s.db.QueryRowContext(ctx, `SELECT f.content FROM status_page_files f JOIN status_pages p ON p.id = f.page_id WHERE p.id = ? AND p.digest = ? AND f.path = ?`,
		id, digest, path).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}

	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	if b == nil {
		b = []byte{}
	}

	return b, nil
}

// StatusPageFiles returns the files of a page with their contents.
func (s *Store) StatusPageFiles(ctx context.Context, id int64) (map[string][]byte, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT path, content FROM status_page_files WHERE page_id = ?`, id)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer rows.Close()

	out := map[string][]byte{}

	for rows.Next() {
		var (
			p string
			b []byte
		)

		if err := rows.Scan(&p, &b); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		out[p] = b
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}

// SetSiteDisabledPage stores the page a disabled site shows (ADR-0047);
// page 0 is the built-in maintenance page.
func (s *Store) SetSiteDisabledPage(ctx context.Context, name string, page int64, now time.Time) error {
	var ref any
	if page != 0 {
		ref = page
	}

	res, err := s.w.ExecContext(ctx, `UPDATE sites SET disabled_page = ?, updated_at = ? WHERE name = ?`, ref, now.Unix(), name)
	if err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return ErrNotFound
		}

		return fmt.Errorf("store: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	return nil
}

// SetSiteMaintenance stores the maintenance settings of a site. page 0 is
// the built-in page; allow must be canonical already.
func (s *Store) SetSiteMaintenance(ctx context.Context, name string, on bool, page int64, allow []string, now time.Time) error {
	v := 0
	if on {
		v = 1
	}

	var ref any
	if page != 0 {
		ref = page
	}

	allow = slices.Clone(allow)

	res, err := s.w.ExecContext(ctx, `UPDATE sites SET maintenance = ?, maintenance_page = ?, maintenance_allow = ?, updated_at = ? WHERE name = ?`,
		v, ref, strings.Join(allow, " "), now.Unix(), name)
	if err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return ErrNotFound
		}

		return fmt.Errorf("store: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	return nil
}
