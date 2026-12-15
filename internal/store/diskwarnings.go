// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/maki-it/hostashi/internal/agentapi"
)

// SiteDiskWarningsKey is the setting of the site disk warnings (ADR-0098).
const SiteDiskWarningsKey = "site.diskWarnings"

// SiteDiskWarnings returns the server-wide site disk warnings, the
// defaults when none are set. A stored value that no longer validates
// also gives the defaults, so a bad row cannot hide every warning.
func (s *Store) SiteDiskWarnings(ctx context.Context) (agentapi.SiteDiskWarnings, error) {
	def := agentapi.DefaultSiteDiskWarnings()

	v, ok, err := s.Setting(ctx, SiteDiskWarningsKey)
	if err != nil {
		return def, err
	}

	if !ok {
		return def, nil
	}

	return parseSiteDiskWarnings(v), nil
}

// parseSiteDiskWarnings reads a stored value, the defaults when it does
// not parse or validate.
func parseSiteDiskWarnings(v string) agentapi.SiteDiskWarnings {
	var w agentapi.SiteDiskWarnings
	if json.Unmarshal([]byte(v), &w) != nil || w.Validate() != nil {
		return agentapi.DefaultSiteDiskWarnings()
	}

	return w
}

// SetSiteDiskWarnings stores w after checking it.
func (s *Store) SetSiteDiskWarnings(ctx context.Context, w agentapi.SiteDiskWarnings) error {
	if err := w.Validate(); err != nil {
		return fmt.Errorf("store: %w", err)
	}

	b, err := json.Marshal(w)
	if err != nil {
		return fmt.Errorf("store: %w", err)
	}

	return s.SetSetting(ctx, SiteDiskWarningsKey, string(b))
}
