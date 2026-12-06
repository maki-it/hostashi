// SPDX-License-Identifier: AGPL-3.0-or-later

package hosting

import (
	"context"
)

// instanceHeld reports whether this server is the new server of an
// instance migration that is not closed (ADR-0094). The old server stays
// the live one until then: no certificate is requested here, and cron
// jobs reach the agent paused. When the state cannot be read, it holds:
// two servers renewing the same certificates or running the same jobs is
// worse than a late start.
func (s *Service) instanceHeld(ctx context.Context) bool {
	held, err := s.st.InstanceHeld(ctx)
	if err != nil {
		s.log.ErrorContext(ctx, "read the instance migration state; holding certificates and cron jobs", "err", err)

		return true
	}

	return held
}
