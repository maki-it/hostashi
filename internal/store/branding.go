// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/maki-it/hostashi/internal/branding"
)

// Branding returns the operator's brand (ADR-0104) without the logo's bytes.
func (s *Store) Branding(ctx context.Context) (branding.Brand, error) {
	var b branding.Brand

	err := s.db.QueryRowContext(ctx, `SELECT name, color, support_url, imprint_url, privacy_url, hide_docs, logo_type, logo_sha256 FROM branding WHERE id = 1`).
		Scan(&b.Name, &b.Color, &b.SupportURL, &b.ImprintURL, &b.PrivacyURL, &b.HideDocs, &b.LogoType, &b.LogoSHA256)
	if errors.Is(err, sql.ErrNoRows) {
		return branding.Brand{}, nil
	}

	if err != nil {
		return branding.Brand{}, fmt.Errorf("store: %w", err)
	}

	return b, nil
}

// SetBranding stores the settings; the logo stays.
func (s *Store) SetBranding(ctx context.Context, b branding.Settings) error {
	_, err := s.w.ExecContext(ctx, `INSERT INTO branding (id, name, color, support_url, imprint_url, privacy_url, hide_docs) VALUES (1, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, color = excluded.color, support_url = excluded.support_url,
			imprint_url = excluded.imprint_url, privacy_url = excluded.privacy_url, hide_docs = excluded.hide_docs`,
		b.Name, b.Color, b.SupportURL, b.ImprintURL, b.PrivacyURL, b.HideDocs)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}

// BrandingLogo returns the logo, or ErrNotFound.
func (s *Store) BrandingLogo(ctx context.Context) (branding.Logo, error) {
	var l branding.Logo

	err := s.db.QueryRowContext(ctx, `SELECT logo, logo_type, logo_sha256 FROM branding WHERE id = 1 AND logo IS NOT NULL`).
		Scan(&l.Data, &l.Type, &l.SHA256)
	if errors.Is(err, sql.ErrNoRows) {
		return branding.Logo{}, ErrNotFound
	}

	if err != nil {
		return branding.Logo{}, fmt.Errorf("store: %w", err)
	}

	return l, nil
}

// SetBrandingLogo stores a logo; one without data removes it.
func (s *Store) SetBrandingLogo(ctx context.Context, l branding.Logo) error {
	var data any
	if len(l.Data) > 0 {
		data = l.Data
	} else {
		l = branding.Logo{}
	}

	_, err := s.w.ExecContext(ctx, `INSERT INTO branding (id, logo, logo_type, logo_sha256) VALUES (1, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET logo = excluded.logo, logo_type = excluded.logo_type, logo_sha256 = excluded.logo_sha256`,
		data, l.Type, l.SHA256)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return nil
}
