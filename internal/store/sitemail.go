// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// SiteMail is the email switch of a site (ADR-0097). A site without a row
// has mail off (DefaultSiteMail).
type SiteMail struct {
	SiteID  int64
	Enabled bool
	// Paused: an admin stopped the site's mail.
	Paused bool
	// Sender is the envelope sender and the From of foreign addresses.
	Sender string
	// PerHour and PerDay limit the recipients.
	PerHour   int
	PerDay    int
	UpdatedBy int64 // 0: none
	UpdatedAt time.Time
}

// The default limits (Kim, 2026-12-09) and the server-wide one per hour.
const (
	DefaultMailPerHour  = 100
	DefaultMailPerDay   = 500
	ServerMailPerHour   = 1000
	MailLogKeep         = 14 * 24 * time.Hour
	maxMailLogRecipient = 2000
)

// DefaultSiteMail is the switch of a site that never touched it: off,
// sender wordpress@<domain> for its main domain (empty for a site
// without one).
func DefaultSiteMail(siteID int64, mainDomain string) SiteMail {
	sender := ""
	if mainDomain != "" {
		sender = "wordpress@" + mainDomain
	}

	return SiteMail{SiteID: siteID, Sender: sender, PerHour: DefaultMailPerHour, PerDay: DefaultMailPerDay}
}

const siteMailCols = `site_id, enabled, paused, sender, per_hour, per_day, coalesce(updated_by, 0), updated_at`

func scanSiteMail(r scanner) (SiteMail, error) {
	var (
		m   SiteMail
		upd int64
	)

	if err := r.Scan(&m.SiteID, &m.Enabled, &m.Paused, &m.Sender, &m.PerHour, &m.PerDay, &m.UpdatedBy, &upd); err != nil {
		return SiteMail{}, err
	}

	m.UpdatedAt = time.Unix(upd, 0).UTC()

	return m, nil
}

// SiteMail returns the switch of a site; ok is false for a site without a
// row.
func (s *Store) SiteMail(ctx context.Context, siteID int64) (m SiteMail, ok bool, err error) {
	m, err = scanSiteMail(s.db.QueryRowContext(ctx, `SELECT `+siteMailCols+` FROM site_mail WHERE site_id = ?`, siteID))
	if errors.Is(err, sql.ErrNoRows) {
		return SiteMail{}, false, nil
	}

	if err != nil {
		return SiteMail{}, false, fmt.Errorf("store: %w", err)
	}

	return m, true, nil
}

// SitesWithMail counts the sites with mail switched on, paused ones
// included: Postfix stays while any site may send again.
func (s *Store) SitesWithMail(ctx context.Context) (int, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM site_mail WHERE enabled = 1`).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}

	return n, nil
}

// SetSiteMail stores the switch of a site.
func (s *Store) SetSiteMail(ctx context.Context, m SiteMail, now time.Time) error {
	var by any
	if m.UpdatedBy != 0 {
		by = m.UpdatedBy
	}

	_, err := s.w.ExecContext(ctx, `INSERT INTO site_mail (site_id, enabled, paused, sender, per_hour, per_day, updated_by, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (site_id) DO UPDATE SET enabled = excluded.enabled, paused = excluded.paused, sender = excluded.sender,
per_hour = excluded.per_hour, per_day = excluded.per_day, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		m.SiteID, m.Enabled, m.Paused, m.Sender, m.PerHour, m.PerDay, by, now.Unix())
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// DKIMKey is the sealed DKIM key of one domain of a site.
type DKIMKey struct {
	SiteID    int64
	Domain    string
	RSA       []byte // sealed PKCS #8
	CreatedAt time.Time
}

// SiteDKIMKeys returns the DKIM keys of a site, by domain.
func (s *Store) SiteDKIMKeys(ctx context.Context, siteID int64) (map[string]DKIMKey, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT site_id, domain, rsa, created_at FROM site_mail_dkim WHERE site_id = ?`, siteID)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer func() { _ = rows.Close() }()

	out := map[string]DKIMKey{}

	for rows.Next() {
		var (
			k  DKIMKey
			at int64
		)

		if err := rows.Scan(&k.SiteID, &k.Domain, &k.RSA, &at); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		k.CreatedAt = time.Unix(at, 0).UTC()
		out[k.Domain] = k
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}

// AddDKIMKey stores a new key pair for a domain of a site. An existing one
// wins (created reports false): two requests that raced keep one key, the
// one the DNS record may already show.
func (s *Store) AddDKIMKey(ctx context.Context, k DKIMKey) (created bool, err error) {
	res, err := s.w.ExecContext(ctx, `INSERT INTO site_mail_dkim (site_id, domain, rsa, created_at) VALUES (?, ?, ?, ?)
ON CONFLICT (site_id, domain) DO NOTHING`, k.SiteID, k.Domain, k.RSA, k.CreatedAt.Unix())
	if err != nil {
		return false, fmt.Errorf("store: %w", err)
	}

	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: %w", err)
	}

	return n == 1, nil
}

// MaxSenderDomains bounds the further sender domains of a site.
const MaxSenderDomains = 10

// SenderDomain is a further sender domain of a site (ADR-0097): usable
// once its DKIM record was found.
type SenderDomain struct {
	Domain     string
	CreatedAt  time.Time
	VerifiedAt time.Time // zero: not verified
}

// SenderDomains returns the further sender domains of a site, by name.
func (s *Store) SenderDomains(ctx context.Context, siteID int64) ([]SenderDomain, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT domain, created_at, coalesce(verified_at, 0) FROM site_mail_domains
WHERE site_id = ? ORDER BY domain`, siteID)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer func() { _ = rows.Close() }()

	var out []SenderDomain

	for rows.Next() {
		var (
			d       SenderDomain
			at, ver int64
		)

		if err := rows.Scan(&d.Domain, &at, &ver); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		d.CreatedAt = time.Unix(at, 0).UTC()
		if ver != 0 {
			d.VerifiedAt = time.Unix(ver, 0).UTC()
		}

		out = append(out, d)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}

// ErrSenderDomainTaken: another site already lists the domain.
var ErrSenderDomainTaken = errors.New("store: the domain is a sender domain of another site")

// ErrTooManySenderDomains: the site has MaxSenderDomains already.
var ErrTooManySenderDomains = errors.New("store: too many sender domains")

// AddSenderDomain adds a further sender domain to a site, not verified.
// Adding one the site has already does nothing.
func (s *Store) AddSenderDomain(ctx context.Context, siteID int64, domain string, now time.Time) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	var other, own int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE site_id <> ?), count(*) FILTER (WHERE site_id = ?)
FROM site_mail_domains WHERE domain = ?`, siteID, siteID, domain).Scan(&other, &own); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	switch {
	case other > 0:
		return ErrSenderDomainTaken
	case own > 0:
		return nil
	}

	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM site_mail_domains WHERE site_id = ?`, siteID).Scan(&n); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if n >= MaxSenderDomains {
		return ErrTooManySenderDomains
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO site_mail_domains (site_id, domain, created_at) VALUES (?, ?, ?)`,
		siteID, domain, now.Unix()); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// VerifySenderDomain marks a sender domain of a site as verified at.
func (s *Store) VerifySenderDomain(ctx context.Context, siteID int64, domain string, at time.Time) error {
	res, err := s.w.ExecContext(ctx, `UPDATE site_mail_domains SET verified_at = ? WHERE site_id = ? AND domain = ?`,
		at.Unix(), siteID, domain)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	return nil
}

// DeleteSenderDomain removes a sender domain of a site and its DKIM key.
func (s *Store) DeleteSenderDomain(ctx context.Context, siteID int64, domain string) error {
	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx, `DELETE FROM site_mail_domains WHERE site_id = ? AND domain = ?`, siteID, domain)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM site_mail_dkim WHERE site_id = ? AND domain = ?`, siteID, domain); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// The results of a message in the mail log.
const (
	SiteMailSent    = "sent"
	SiteMailRefused = "refused"
	SiteMailLimited = "limited"
	SiteMailFailed  = "failed"
)

// MailLogEntry is one message a site handed to the panel.
type MailLogEntry struct {
	ID         int64
	SiteID     int64
	At         time.Time
	Sender     string
	Recipients string
	Count      int
	Size       int
	MessageID  string
	Result     string
	Reason     string
}

// AddMailLog records one message.
func (s *Store) AddMailLog(ctx context.Context, e MailLogEntry) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO site_mail_log (site_id, at, sender, recipients, count, size, message_id, result, reason)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, e.SiteID, e.At.Unix(), clipText(e.Sender, 254), clipText(e.Recipients, maxMailLogRecipient),
		e.Count, e.Size, clipText(e.MessageID, 256), e.Result, clipText(e.Reason, 400))
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// MailSentSince counts the recipients sent since t: of one site, or of
// every site for siteID 0.
func (s *Store) MailSentSince(ctx context.Context, siteID int64, t time.Time) (int, error) {
	q := `SELECT coalesce(sum(count), 0) FROM site_mail_log WHERE result = 'sent' AND at >= ?`
	args := []any{t.Unix()}

	if siteID != 0 {
		q += ` AND site_id = ?`

		args = append(args, siteID)
	}

	var n int
	if err := s.db.QueryRowContext(ctx, q, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}

	return n, nil
}

// SiteMailLog returns a site's newest entries first, at most limit, older
// than the entry before (0: from the newest).
func (s *Store) SiteMailLog(ctx context.Context, siteID, before int64, limit int) ([]MailLogEntry, error) {
	if before <= 0 {
		before = 1<<63 - 1
	}

	rows, err := s.db.QueryContext(ctx, `SELECT id, site_id, at, sender, recipients, count, size, message_id, result, reason
FROM site_mail_log WHERE site_id = ? AND id < ? ORDER BY id DESC LIMIT ?`, siteID, before, limit)
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer func() { _ = rows.Close() }()

	out := []MailLogEntry{}

	for rows.Next() {
		var (
			e  MailLogEntry
			at int64
		)

		if err := rows.Scan(&e.ID, &e.SiteID, &at, &e.Sender, &e.Recipients, &e.Count, &e.Size, &e.MessageID, &e.Result, &e.Reason); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		e.At = time.Unix(at, 0).UTC()
		out = append(out, e)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}

// PruneMailLog deletes entries older than MailLogKeep.
func (s *Store) PruneMailLog(ctx context.Context, now time.Time) (int64, error) {
	res, err := s.w.ExecContext(ctx, `DELETE FROM site_mail_log WHERE at < ?`, now.Add(-MailLogKeep).Unix())
	if err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}

	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("store: %w", err)
	}

	return n, nil
}
