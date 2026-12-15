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
	if err != nil || !ok {
		return def, err
	}

	var w agentapi.SiteDiskWarnings
	if err := json.Unmarshal([]byte(v), &w); err != nil || w.Validate() != nil {
		return def, nil
	}

	return w, nil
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
