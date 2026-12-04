// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Parked is a parked domain (ADR-0027).
type Parked struct {
	ID     int64
	Domain string
	Page   int64 // 0: the built-in parking page
	TLS    bool  // HTTPS wanted
	// TLSLive: the last accepted web state serves the domain over HTTPS.
	TLSLive     bool
	TLSNotAfter time.Time // zero: no certificate
	TLSError    string
	TLSFailedAt time.Time
	// Certificate source and renewal requests as for sites (ADR-0039).
	TLSSource      string
	TLSCertSource  string
	TLSTrusted     bool
	TLSRenewAt     time.Time
	TLSRenewForced bool
	// Owner is the agency the domain belongs to (ADR-0088 addendum 1);
	// 0 is server-wide.
	Owner     int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

const parkedColumns = `id, domain, coalesce(page, 0), tls, tls_live, tls_not_after, tls_error, tls_failed_at,
	tls_source, tls_cert_source, tls_trusted, tls_renew_at, tls_renew_forced, coalesce(owner, 0), created_at, updated_at`

func scanParked(r scanner) (Parked, error) {
	var (
		p                          Parked
		tls, live, trusted, forced int
		notAfter, failed, cre, upd int64
		renewAt                    int64
	)

	if err := r.Scan(&p.ID, &p.Domain, &p.Page, &tls, &live, &notAfter, &p.TLSError, &failed,
		&p.TLSSource, &p.TLSCertSource, &trusted, &renewAt, &forced, &p.Owner, &cre, &upd); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Parked{}, ErrNotFound
		}

		return Parked{}, fmt.Errorf("store: %w", err)
	}

	p.TLS, p.TLSLive = tls == 1, live == 1
	p.TLSNotAfter, p.TLSFailedAt = unixOrZero(notAfter), unixOrZero(failed)
	p.TLSTrusted, p.TLSRenewForced, p.TLSRenewAt = trusted == 1, forced == 1, unixOrZero(renewAt)
	p.CreatedAt, p.UpdatedAt = time.Unix(cre, 0).UTC(), time.Unix(upd, 0).UTC()

	return p, nil
}

// ParkedDomains returns all parked domains sorted by domain.
func (s *Store) ParkedDomains(ctx context.Context) ([]Parked, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+parkedColumns+` FROM parked_domains ORDER BY domain`)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer rows.Close()

	var out []Parked

	for rows.Next() {
		p, err := scanParked(rows)
		if err != nil {
			return nil, err
		}

		out = append(out, p)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}

// ParkedDomainsOf returns the parked domains of one owner sorted by
// domain (ADR-0088 addendum 1).
func (s *Store) ParkedDomainsOf(ctx context.Context, owner int64) ([]Parked, error) {
	all, err := s.ParkedDomains(ctx)
	if err != nil {
		return nil, err
	}

	out := make([]Parked, 0, len(all))

	for _, p := range all {
		if p.Owner == owner {
			out = append(out, p)
		}
	}

	return out, nil
}

// ParkedDomain returns one parked domain or ErrNotFound.
func (s *Store) ParkedDomain(ctx context.Context, domain string) (Parked, error) {
	return scanParked(s.db.QueryRowContext(ctx, `SELECT `+parkedColumns+` FROM parked_domains WHERE domain = ?`, domain))
}

// PutParked parks a domain or changes its page and HTTPS setting. A domain
// of a site is refused with ErrDomainTaken; page 0 is the built-in page.
// A new domain belongs to owner, 0 for server-wide (ADR-0088 addendum 1);
// the owner of a parked domain never changes here, the caller checks it.
// It returns the previous state (ok false: it was not parked).
func (s *Store) PutParked(ctx context.Context, domain string, owner int64, page int64, tls bool, now time.Time) (old Parked, ok bool, err error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return Parked{}, false, fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM site_domains WHERE domain = ?`, domain).Scan(&n); err != nil {
		return Parked{}, false, fmt.Errorf("store: %w", err)
	}

	if n > 0 {
		return Parked{}, false, fmt.Errorf("%w: %s", ErrDomainTaken, domain)
	}

	// A name a pending domain change waits for is reserved (ADR-0068).
	if err := pendingElsewhere(ctx, tx, 0, domain); err != nil {
		return Parked{}, false, err
	}

	old, err = scanParked(tx.QueryRowContext(ctx, `SELECT `+parkedColumns+` FROM parked_domains WHERE domain = ?`, domain))
	switch {
	case err == nil:
		ok = true
	case !errors.Is(err, ErrNotFound):
		return Parked{}, false, err
	}

	var ref any
	if page != 0 {
		ref = page
	}

	v := 0
	if tls {
		v = 1
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO parked_domains (domain, page, tls, owner, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (domain) DO UPDATE SET page = excluded.page, tls = excluded.tls, updated_at = excluded.updated_at`,
		domain, ref, v, ownerRef(owner), now.Unix(), now.Unix()); err != nil {
		if strings.Contains(err.Error(), "FOREIGN KEY") {
			return Parked{}, false, ErrNotFound
		}

		return Parked{}, false, fmt.Errorf("store: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Parked{}, false, fmt.Errorf("store: %w", err)
	}

	return old, ok, nil
}

// RestoreParked puts back the state PutParked returned, or removes the
// domain when it was not parked before.
func (s *Store) RestoreParked(ctx context.Context, domain string, old Parked, ok bool, now time.Time) error {
	if !ok {
		return s.DeleteParked(ctx, domain)
	}

	_, _, err := s.PutParked(ctx, domain, 0, old.Page, old.TLS, now)

	return err
}

// ownerRef is the owner column of a parked domain: NULL for 0.
func ownerRef(owner int64) any {
	if owner == 0 {
		return nil
	}

	return owner
}

// DeleteParked removes a parked domain. A missing one is ErrNotFound.
func (s *Store) DeleteParked(ctx context.Context, domain string) error {
	res, err := s.w.ExecContext(ctx, `DELETE FROM parked_domains WHERE domain = ?`, domain)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	return nil
}

// SetParkedCert records the live Let's Encrypt certificate of a parked
// domain.
func (s *Store) SetParkedCert(ctx context.Context, id int64, notAfter, now time.Time) error {
	_, err := s.w.ExecContext(ctx, `UPDATE parked_domains SET tls_not_after = ?, tls_error = '', tls_failed_at = 0,
		tls_cert_source = 'letsencrypt', tls_trusted = 1, tls_renew_forced = 0, updated_at = ? WHERE id = ?`,
		notAfter.Unix(), now.Unix(), id)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// SetParkedTLSError records a failed attempt to get a certificate.
func (s *Store) SetParkedTLSError(ctx context.Context, id int64, msg string, at time.Time) error {
	if len(msg) > 1000 {
		msg = strings.ToValidUTF8(msg[:1000], "")
	}

	if _, err := s.w.ExecContext(ctx, `UPDATE parked_domains SET tls_error = ?, tls_failed_at = ?, tls_renew_forced = 0 WHERE id = ?`,
		msg, at.Unix(), id); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// SetParkedTLSLive records which parked domains the agent serves over
// HTTPS now; all others are not.
func (s *Store) SetParkedTLSLive(ctx context.Context, ids []int64) error {
	b, err := json.Marshal(ids)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if _, err := s.w.ExecContext(ctx, `UPDATE parked_domains SET tls_live = (id IN (SELECT value FROM json_each(?)))`, string(b)); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// SetParkedCustomCert records an own certificate that is now live for a
// parked domain: the source becomes custom and HTTPS is wanted.
func (s *Store) SetParkedCustomCert(ctx context.Context, id int64, notAfter time.Time, trusted bool, now time.Time) error {
	t := 0
	if trusted {
		t = 1
	}

	res, err := s.w.ExecContext(ctx,
		`UPDATE parked_domains SET tls = 1, tls_source = 'custom', tls_cert_source = 'custom', tls_not_after = ?, tls_trusted = ?,
			tls_error = '', tls_failed_at = 0, tls_renew_forced = 0, updated_at = ? WHERE id = ?`,
		notAfter.Unix(), t, now.Unix(), id)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}

	return nil
}

// SetParkedTLSSource sets where the certificate of a parked domain should
// come from. The live certificate stays.
func (s *Store) SetParkedTLSSource(ctx context.Context, id int64, source string, now time.Time) error {
	if source != TLSLetsEncrypt && source != TLSCustom {
		return fmt.Errorf("store: unknown certificate source %q", source)
	}

	res, err := s.w.ExecContext(ctx, `UPDATE parked_domains SET tls_source = ?, tls_error = '', tls_failed_at = 0, updated_at = ? WHERE id = ?`,
		source, now.Unix(), id)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}

	return nil
}

// ClearParkedCert forgets the certificate of a parked domain after it was
// deleted; the source goes back to Let's Encrypt.
func (s *Store) ClearParkedCert(ctx context.Context, id int64, now time.Time) error {
	res, err := s.w.ExecContext(ctx,
		`UPDATE parked_domains SET tls_not_after = 0, tls_cert_source = '', tls_trusted = 1, tls_source = 'letsencrypt',
			tls_renew_forced = 0, tls_error = '', tls_failed_at = 0, updated_at = ? WHERE id = ?`, now.Unix(), id)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if n, _ := res.RowsAffected(); n != 1 {
		return ErrNotFound
	}

	return nil
}

// RequestParkedRenew asks for a new certificate of a parked domain, at
// most once per gap (ErrTooSoon).
func (s *Store) RequestParkedRenew(ctx context.Context, id int64, gap time.Duration, now time.Time) error {
	res, err := s.w.ExecContext(ctx,
		`UPDATE parked_domains SET tls_renew_at = ?, tls_renew_forced = 1, tls_error = '', tls_failed_at = 0 WHERE id = ? AND tls_renew_at <= ?`,
		now.Unix(), id, now.Add(-gap).Unix())
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 1 {
		return nil
	}

	var one int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM parked_domains WHERE id = ?`, id).Scan(&one); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}

		return fmt.Errorf("store: %w", err)
	}

	return ErrTooSoon
}

// ReinsertParked puts back parked domains exactly as they were, with their
// ids, so their agent names and certificates fit again (ADR-0048). It is for
// undoing a site change that took the domains over. A domain that belongs
// to a site now is refused with ErrDomainTaken and nothing is stored.
func (s *Store) ReinsertParked(ctx context.Context, rows []Parked) error {
	if len(rows) == 0 {
		return nil
	}

	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	for _, p := range rows {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM site_domains WHERE domain = ?`, p.Domain).Scan(&n); err != nil {
			return fmt.Errorf("store: %w", err)
		}

		if n > 0 {
			return fmt.Errorf("%w: %s", ErrDomainTaken, p.Domain)
		}

		var ref any
		if p.Page != 0 {
			ref = p.Page
		}

		if _, err := tx.ExecContext(ctx, `INSERT INTO parked_domains (id, domain, page, tls, tls_live, tls_not_after, tls_error, tls_failed_at,
			tls_source, tls_cert_source, tls_trusted, tls_renew_at, tls_renew_forced, owner, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.ID, p.Domain, ref, boolInt(p.TLS), boolInt(p.TLSLive), unixOf(p.TLSNotAfter), p.TLSError, unixOf(p.TLSFailedAt),
			p.TLSSource, p.TLSCertSource, boolInt(p.TLSTrusted), unixOf(p.TLSRenewAt), boolInt(p.TLSRenewForced),
			ownerRef(p.Owner), p.CreatedAt.Unix(), p.UpdatedAt.Unix()); err != nil {
			return fmt.Errorf("store: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// ParkSiteDomains puts a site into state deleting and parks the given
// domains of it, in one transaction (ADR-0048). The domains stay in the
// site's list until the site row is deleted; a site in state deleting is
// not served, so the parked domains take over with the next web state.
// The site must exist (ErrNotFound) and own every domain (ErrDomainTaken).
// agency is the owner of the parked domains, 0 for server-wide.
func (s *Store) ParkSiteDomains(ctx context.Context, site string, agency int64, domains []string, page int64, tls bool, now time.Time) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM sites WHERE name = ?`, site).Scan(&id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}

		return fmt.Errorf("store: %w", err)
	}

	var ref any
	if page != 0 {
		ref = page
	}

	for _, d := range domains {
		var owner int64

		err := tx.QueryRowContext(ctx, `SELECT site_id FROM site_domains WHERE domain = ?`, d).Scan(&owner)

		switch {
		case errors.Is(err, sql.ErrNoRows) || (err == nil && owner != id):
			return fmt.Errorf("%w: %s is not a domain of %s", ErrDomainTaken, d, site)
		case err != nil:
			return fmt.Errorf("store: %w", err)
		}

		if _, err := tx.ExecContext(ctx, `INSERT INTO parked_domains (domain, page, tls, owner, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			d, ref, boolInt(tls), ownerRef(agency), now.Unix(), now.Unix()); err != nil {
			if strings.Contains(err.Error(), "FOREIGN KEY") {
				return ErrNotFound
			}

			return fmt.Errorf("store: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE sites SET state = ?, updated_at = ? WHERE id = ?`, SiteDeleting, now.Unix(), id); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// UnparkSiteDomains undoes ParkSiteDomains: the domains are no longer
// parked and the site is active again.
func (s *Store) UnparkSiteDomains(ctx context.Context, site string, domains []string, now time.Time) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	for _, d := range domains {
		if _, err := tx.ExecContext(ctx, `DELETE FROM parked_domains WHERE domain = ?`, d); err != nil {
			return fmt.Errorf("store: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE sites SET state = ?, updated_at = ? WHERE name = ?`, SiteActive, now.Unix(), site); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// ErrNotAgency means an account that should own parked domains is not an
// agency (ADR-0088 addendum 1).
var ErrNotAgency = errors.New("store: the account is not an agency")

// SetParkedOwner hands a parked domain to an agency, or to the server with
// owner 0 (ADR-0088 addendum 1). A missing domain is ErrNotFound, an
// account that is not an agency ErrNotAgency. It returns the domain as it
// was before.
func (s *Store) SetParkedOwner(ctx context.Context, domain string, owner int64, now time.Time) (Parked, error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return Parked{}, fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	old, err := scanParked(tx.QueryRowContext(ctx, `SELECT `+parkedColumns+` FROM parked_domains WHERE domain = ?`, domain))
	if err != nil {
		return Parked{}, err
	}

	if owner != 0 {
		var role string

		err := tx.QueryRowContext(ctx, `SELECT role FROM users WHERE id = ?`, owner).Scan(&role)

		switch {
		case errors.Is(err, sql.ErrNoRows) || err == nil && role != "agency":
			return Parked{}, ErrNotAgency
		case err != nil:
			return Parked{}, fmt.Errorf("store: %w", err)
		}
	}

	if _, err := tx.ExecContext(ctx, `UPDATE parked_domains SET owner = ?, updated_at = ? WHERE id = ?`, ownerRef(owner), now.Unix(), old.ID); err != nil {
		return Parked{}, fmt.Errorf("store: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return Parked{}, fmt.Errorf("store: %w", err)
	}

	return old, nil
}

// ErrUnknownParked means a domain named as a parked domain is not parked.
var ErrUnknownParked = errors.New("store: the domain is not parked")

// MaxParkedPerAgency bounds one request that hands parked domains to an
// agency.
const MaxParkedPerAgency = 1000

// OwnedParked returns the parked domains an account owns, sorted.
func (s *Store) OwnedParked(ctx context.Context, owner int64) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT domain FROM parked_domains WHERE owner = ? ORDER BY domain`, owner)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer rows.Close()

	out := []string{}

	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		out = append(out, d)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}

// SetOwnedParked makes domains the parked domains of an agency (ADR-0088
// addendum 1): each of them moves to it, also from another agency, and
// those it owned before and are not listed go back to the server. It
// returns what it added and removed.
func (s *Store) SetOwnedParked(ctx context.Context, owner int64, domains []string, now time.Time) (added, removed []string, err error) {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	var role string

	err = tx.QueryRowContext(ctx, `SELECT role FROM users WHERE id = ?`, owner).Scan(&role)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil, ErrNotFound
	case err != nil:
		return nil, nil, fmt.Errorf("store: %w", err)
	case role != "agency" && len(domains) > 0:
		return nil, nil, ErrNotAgency
	}

	if added, removed, err = setOwnedParked(ctx, tx, owner, domains, now); err != nil {
		return nil, nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, fmt.Errorf("store: %w", err)
	}

	return added, removed, nil
}

func setOwnedParked(ctx context.Context, tx *sql.Tx, owner int64, domains []string, now time.Time) (added, removed []string, err error) {
	want := make([]string, 0, len(domains))
	for _, d := range domains {
		want = append(want, strings.ToLower(strings.TrimSpace(d)))
	}

	slices.Sort(want)
	want = slices.Compact(want)

	if len(want) > MaxParkedPerAgency {
		return nil, nil, fmt.Errorf("store: at most %d parked domains at once", MaxParkedPerAgency)
	}

	rows, err := tx.QueryContext(ctx, `SELECT domain FROM parked_domains WHERE owner = ?`, owner)
	if err != nil {
		return nil, nil, fmt.Errorf("store: %w", err)
	}

	had := map[string]bool{}

	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			rows.Close()

			return nil, nil, fmt.Errorf("store: %w", err)
		}

		had[d] = true
	}

	rows.Close()

	for _, d := range want {
		res, err := tx.ExecContext(ctx, `UPDATE parked_domains SET owner = ?, updated_at = ? WHERE domain = ? AND owner IS NOT ?`, owner, now.Unix(), d, owner)
		if err != nil {
			return nil, nil, fmt.Errorf("store: %w", err)
		}

		if n, _ := res.RowsAffected(); n == 1 {
			added = append(added, d)

			continue
		}

		if !had[d] {
			return nil, nil, fmt.Errorf("%w: %s", ErrUnknownParked, d)
		}
	}

	for d := range had {
		if slices.Contains(want, d) {
			continue
		}

		if _, err := tx.ExecContext(ctx, `UPDATE parked_domains SET owner = NULL, updated_at = ? WHERE domain = ?`, now.Unix(), d); err != nil {
			return nil, nil, fmt.Errorf("store: %w", err)
		}

		removed = append(removed, d)
	}

	slices.Sort(removed)

	return added, removed, nil
}
