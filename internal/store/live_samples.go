// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// The 15 s points of the last hour (ADR-0052 addendum 3). The panel keeps
// them in memory for the 1 h range and writes each one here too, so a
// restart can read the hour back. Each point is one JSON record of
// HostSample or SiteSample.

// PutHostLiveSample stores or replaces the 15 s point h.
func (s *Store) PutHostLiveSample(ctx context.Context, h HostSample) error {
	h.Net = nonNil(h.Net)
	h.Disks = nonNil(h.Disks)

	data, err := json.Marshal(h)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if _, err := s.w.ExecContext(ctx, `INSERT OR REPLACE INTO host_live_samples (at, data) VALUES (?, ?)`,
		h.At.Unix(), string(data)); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// HostLiveSamples returns the 15 s points since t, oldest first.
func (s *Store) HostLiveSamples(ctx context.Context, since time.Time) ([]HostSample, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT at, data FROM host_live_samples WHERE at >= ? ORDER BY at`, since.Unix())
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer rows.Close()

	out := []HostSample{}

	for rows.Next() {
		var (
			at   int64
			data string
			h    HostSample
		)

		if err := rows.Scan(&at, &data); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		if err := json.Unmarshal([]byte(data), &h); err != nil {
			return nil, fmt.Errorf("store: host live sample: %w", err)
		}

		h.At = time.Unix(at, 0).UTC()
		h.Net, h.Disks = nonNil(h.Net), nonNil(h.Disks)
		h.FillPeaks()
		out = append(out, h)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}

// PutSiteLiveSamples stores or replaces the 15 s points in one
// transaction. A point of a site that is not in the store is skipped.
func (s *Store) PutSiteLiveSamples(ctx context.Context, samples []SiteSample) error {
	if len(samples) == 0 {
		return nil
	}

	tx, err := s.w.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	defer tx.Rollback() //nolint:errcheck // no-op after Commit

	for _, p := range samples {
		p.CPU, p.IORead, p.IOWrite = finite(p.CPU), finite(p.IORead), finite(p.IOWrite)
		p.HTTPReq, p.HTTPIn, p.HTTPOut = finite(p.HTTPReq), finite(p.HTTPIn), finite(p.HTTPOut)
		p.CPUMax, p.IOReadMax, p.IOWriteMax = finite(p.CPUMax), finite(p.IOReadMax), finite(p.IOWriteMax)
		p.HTTPInMax, p.HTTPOutMax = finite(p.HTTPInMax), finite(p.HTTPOutMax)
		p.FillPeaks()

		data, err := json.Marshal(p)
		if err != nil {
			return fmt.Errorf("store: %w", err)
		}

		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO site_live_samples (site_id, at, data)
			SELECT id, ?, ? FROM sites WHERE name = ?`, p.At.Unix(), string(data), p.Site); err != nil {
			return fmt.Errorf("store: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// SiteLiveSamples returns the 15 s points of all sites since t, by site
// name, each oldest first.
func (s *Store) SiteLiveSamples(ctx context.Context, since time.Time) (map[string][]SiteSample, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT s.name, p.at, p.data FROM site_live_samples p
		JOIN sites s ON s.id = p.site_id WHERE p.at >= ? ORDER BY s.name, p.at`, since.Unix())
	if err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	defer rows.Close()

	out := map[string][]SiteSample{}

	for rows.Next() {
		var (
			name, data string
			at         int64
			p          SiteSample
		)

		if err := rows.Scan(&name, &at, &data); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}

		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return nil, fmt.Errorf("store: site live sample: %w", err)
		}

		p.Site, p.At = name, time.Unix(at, 0).UTC()
		p.FillPeaks()
		out[name] = append(out[name], p)
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: %w", err)
	}

	return out, nil
}

// PruneLiveSamples drops the 15 s points of the server and all sites
// older than before.
func (s *Store) PruneLiveSamples(ctx context.Context, before time.Time) error {
	if _, err := s.w.ExecContext(ctx, `DELETE FROM host_live_samples WHERE at < ?`, before.Unix()); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	if _, err := s.w.ExecContext(ctx, `DELETE FROM site_live_samples WHERE at < ?`, before.Unix()); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}
